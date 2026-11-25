package bundle

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ops-platform/internal/profile"
)

func TestCollectionChartAdmission(t *testing.T) {
	catalog, err := loadEmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chart := Material{Name: "ops-collection-chart", Kind: "chart", Version: "0.1.0", Architecture: "linux/arm64"}
	if err := validateCatalogAdmissionWithCatalog([]Material{chart}, catalog); err != nil {
		t.Fatal(err)
	}
	chart.Name = "unreviewed-collection-chart"
	if validateCatalogAdmissionWithCatalog([]Material{chart}, catalog) == nil {
		t.Fatal("unreviewed chart admitted")
	}
}

func TestCollectionScopeTrustAndOfflineChart(t *testing.T) {
	identity, _, _ := metricsTestIdentity(t)
	d := validBusinessDocument()
	d["collection"] = map[string]any{"enabled": true, "nodeName": "node", "nodeAddress": "192.168.1.2", "kubeletCA": identity.ServingCA, "containerRuntime": "docker"}
	c := object(d, "sp04")["clusters"].([]any)[0].(map[string]any)
	c["Namespaces"] = []string{"ops-system"}
	raw, _ := json.Marshal(d)
	var normalized map[string]any
	_ = json.Unmarshal(raw, &normalized)
	b := BusinessValues{values: normalized}
	if err := validateCollection(b); err != nil {
		t.Fatal(err)
	}
	images := map[string]string{"platform-worker": "worker@sha256:" + strings.Repeat("c", 64), "vlagent": "logs@sha256:" + strings.Repeat("a", 64), "kube-state-metrics": "state@sha256:" + strings.Repeat("b", 64)}
	values, err := collectionChartValues(b, profile.ResolvedProfile{}, images)
	if err != nil {
		t.Fatal(err)
	}
	chart := filepath.Join("..", "..", "deploy", "charts", "ops-collection")
	file := filepath.Join(t.TempDir(), "values.json")
	data, _ := json.Marshal(values)
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("helm", "template", "ops-collection", chart, "--namespace", "ops-system", "--values", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, needle := range []string{"kind: StatefulSet", "expirationSeconds: 600", "--namespaces=ops-system", "nodes/stats", "imagePullPolicy: Never", "readOnly: true", "NOT kubernetes.pod_namespace:"} {
		if !strings.Contains(string(out), needle) {
			t.Fatalf("missing %s", needle)
		}
	}
	if strings.Contains(string(out), "resources: [secrets]") || strings.Contains(string(out), "insecureSkipVerify") {
		t.Fatal("unbounded credentials or insecure TLS")
	}
	vm, err := victoriaChartValues("victoria-metrics", profile.ResolvedComponent{Image: "docker.io/victoriametrics/victoria-metrics@sha256:b10c78f4bd9b52554b7f863ff416e480d931b1811f591049d166eea1fb247638", Version: "v1.116.0"}, profile.ResolvedProfile{})
	if err != nil {
		t.Fatal(err)
	}
	collectionScrapeValues(b, vm)
	vmFile := filepath.Join(t.TempDir(), "metrics-values.json")
	vmRaw, _ := json.Marshal(vm)
	if err = os.WriteFile(vmFile, vmRaw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, namespace := range []string{"ops-system", "ops-license-second"} {
		rendered, err := exec.Command("helm", "template", "victoria-metrics", "../../deploy/addons/victoria/charts/victoria-metrics-single-0.18.0.tgz", "--namespace", namespace, "--values", vmFile).CombinedOutput()
		if err != nil {
			t.Fatalf("metrics chart: %v %s", err, rendered)
		}
		if strings.Contains(string(rendered), "kind: ClusterRole") {
			t.Fatal("fixed native scrape must not create colliding cluster-wide discovery roles")
		}
	}
	encoded, _ := json.Marshal(vm)
	for _, needle := range []string{"container_cpu_usage_seconds_total", "kube_pod_container_status_restarts_total", "uid", "ops-system", "native-uid-stats"} {
		if !strings.Contains(string(encoded), needle) {
			t.Fatalf("missing scrape control %s", needle)
		}
	}
	for _, change := range []func(map[string]any){func(c map[string]any) { c["nodeAddress"] = "1.1.1.1" }, func(c map[string]any) { c["kubeletCA"] = "not a certificate" }, func(c map[string]any) { c["nodeName"] = "../other" }} {
		copy := map[string]any{}
		_ = json.Unmarshal(raw, &copy)
		change(object(copy, "collection"))
		if validateCollection(BusinessValues{values: copy}) == nil {
			t.Fatal("invalid collection accepted")
		}
	}
}

// Opt-in value preparation for the native acceptance; this performs no writes to Kubernetes.
func TestPrepareNativeCollectionValues(t *testing.T) {
	root := os.Getenv("OPS_COLLECTION_ACCEPTANCE")
	if root == "" {
		t.Skip("native acceptance inputs absent")
	}
	raw, err := os.ReadFile(filepath.Join(root, "business-values.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ReadBusinessValues(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.ReadResolvedProfileFile(filepath.Join(root, "resolved-profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(root, "images.json"))
	if err != nil {
		t.Fatal(err)
	}
	var images map[string]string
	if err = json.Unmarshal(raw, &images); err != nil {
		t.Fatal(err)
	}
	values, err := collectionChartValues(b, p, images)
	if err != nil {
		t.Fatal(err)
	}
	vm, err := victoriaChartValues("victoria-metrics", p.Components["victoriaMetrics"], p)
	if err != nil {
		t.Fatal(err)
	}
	collectionScrapeValues(b, vm)
	for name, value := range map[string]any{"collection-values.json": values, "victoria-metrics-values.json": vm} {
		raw, err = json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollectionProfileCouplesCollectorsAndExistingStores(t *testing.T) {
	b := BusinessValues{values: map[string]any{"collection": map[string]any{"enabled": true}}}
	p := profile.ResolvedProfile{Components: map[string]profile.ResolvedComponent{}}
	if validateCollectionProfile(b, p) == nil {
		t.Fatal("missing bundled images accepted")
	}
	for _, name := range []string{"vlagent", "kube-state-metrics", "victoriaMetrics", "victoriaLogs"} {
		p.Components[name] = profile.ResolvedComponent{Mode: "bundled"}
	}
	if err := validateCollectionProfile(b, p); err != nil {
		t.Fatal(err)
	}
	b.values["collection"].(map[string]any)["enabled"] = false
	if validateCollectionProfile(b, p) == nil {
		t.Fatal("unused bundled collectors would enter the dependency checkpoint")
	}
	b.values["collection"].(map[string]any)["enabled"] = true
	p.Components["victoriaLogs"] = profile.ResolvedComponent{Mode: "external"}
	if validateCollectionProfile(b, p) == nil {
		t.Fatal("unsupported external collection target accepted")
	}
}
