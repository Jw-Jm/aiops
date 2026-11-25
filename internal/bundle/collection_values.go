package bundle

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"

	"k8s.io/apimachinery/pkg/util/validation"
	"ops-platform/internal/profile"
)

func (b BusinessValues) collectionEnabled() bool {
	return object(b.values, "collection")["enabled"] == true
}

func validateCollection(b BusinessValues) error {
	if !b.collectionEnabled() {
		return nil
	}
	c := object(b.values, "collection")
	ip := net.ParseIP(textValue(c, "nodeAddress"))
	if textValue(c, "containerRuntime") != "docker" && textValue(c, "containerRuntime") != "containerd" {
		return errors.New("collection requires the explicit native container runtime")
	}
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() || len(validation.IsDNS1123Subdomain(textValue(c, "nodeName"))) != 0 {
		return errors.New("collection requires an explicit private IPv4 node and native node name")
	}
	block, rest := pem.Decode([]byte(textValue(c, "kubeletCA")))
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return errors.New("collection requires a single explicit kubelet CA certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !cert.IsCA {
		return errors.New("collection kubelet CA is invalid")
	}
	clusters, _ := object(b.values, "sp04")["clusters"].([]any)
	if len(clusters) != 1 || object(b.values, "sp04")["enabled"] != true {
		return errors.New("collection requires one explicit native Kubernetes cluster")
	}
	cluster := clusters[0].(map[string]any)
	found := false
	for ns := range stringSet(cluster["Namespaces"]) {
		if ns == b.Namespace() {
			found = true
		}
	}
	if !found {
		return errors.New("collection namespace must be in the native collection scope")
	}
	return nil
}

func validateCollectionProfile(b BusinessValues, p profile.ResolvedProfile) error {
	for _, name := range []string{"vlagent", "kube-state-metrics"} {
		bundled := p.Components[name].Mode == "bundled"
		if bundled != b.collectionEnabled() {
			return errors.New("collection and its two bundled collector profile components must agree")
		}
	}
	if b.collectionEnabled() && (p.Components["victoriaMetrics"].Mode != "bundled" || p.Components["victoriaLogs"].Mode != "bundled") {
		return errors.New("native collection currently requires the two bundled Victoria stores")
	}
	return nil
}

func collectionChartValues(b BusinessValues, p profile.ResolvedProfile, images map[string]string) (map[string]any, error) {
	if err := validateCollection(b); err != nil {
		return nil, err
	}
	if images["vlagent"] == "" || images["kube-state-metrics"] == "" || images["platform-worker"] == "" {
		return nil, errors.New("collection requires both qualified collector images")
	}
	cluster := object(b.values, "sp04")["clusters"].([]any)[0].(map[string]any)
	c := object(b.values, "collection")
	api := object(object(b.values, "sp04"), "kubernetesAPI")
	return map[string]any{"containerRuntime": c["containerRuntime"], "nodeName": c["nodeName"], "nodeAddress": c["nodeAddress"], "kubeletCA": c["kubeletCA"], "tenant": cluster["Tenant"], "cluster": cluster["ClusterUID"], "storageClass": p.Kubernetes.StorageClass, "apiCIDRs": api["cidrs"], "apiPort": api["port"], "images": map[string]any{"logs": images["vlagent"], "kubeState": images["kube-state-metrics"], "nativeStats": images["platform-worker"]}}, nil
}

// Fixed upstream metrics and native UID labels; no user-supplied query or relabel program.
func collectionScrapeValues(b BusinessValues, values map[string]any) {
	cluster := object(b.values, "sp04")["clusters"].([]any)[0].(map[string]any)
	common := []any{map[string]any{"source_labels": []string{"namespace"}, "regex": b.Namespace(), "action": "keep"}}
	for key, value := range map[string]string{"tenant": textValue(cluster, "Tenant"), "cluster": textValue(cluster, "ClusterUID"), "collector": "victoriametrics-kubernetes/v1"} {
		common = append(common, map[string]any{"target_label": key, "replacement": value})
	}
	uid := "[0-9a-f]{8}[-_][0-9a-f]{4}[-_][0-9a-f]{4}[-_][0-9a-f]{4}[-_][0-9a-f]{12}"
	stats := []any{map[string]any{"source_labels": []string{"__name__"}, "regex": "container_cpu_usage_seconds_total|container_memory_working_set_bytes", "action": "keep"}}
	stats = append(stats, common...)
	stats = append(stats, map[string]any{"source_labels": []string{"uid"}, "regex": uid, "action": "keep"})
	ksm := []any{map[string]any{"source_labels": []string{"__name__"}, "regex": "kube_pod_container_status_restarts_total|kube_pod_status_phase", "action": "keep"}}
	ksm = append(ksm, common...)
	ksm = append(ksm, map[string]any{"source_labels": []string{"uid"}, "regex": uid, "action": "keep"})
	config := map[string]any{"global": map[string]any{"scrape_interval": "15s", "scrape_timeout": "10s"}, "scrape_configs": []any{
		map[string]any{"job_name": "native-uid-stats", "honor_timestamps": true, "static_configs": []any{map[string]any{"targets": []string{"ops-kube-state-metrics." + b.Namespace() + ".svc.cluster.local:8082"}}}, "metric_relabel_configs": stats},
		map[string]any{"job_name": "native-pod-state", "static_configs": []any{map[string]any{"targets": []string{"ops-kube-state-metrics." + b.Namespace() + ".svc.cluster.local:8080"}}}, "metric_relabel_configs": ksm}}}
	server := object(values, "server")
	server["scrape"] = map[string]any{"enabled": true, "config": config}
	// Fixed targets need no Kubernetes discovery or shared cluster-wide role.
	values["rbac"] = map[string]any{"create": false}
	values["serviceAccount"] = map[string]any{"create": false, "name": "default", "automountToken": false}

}
