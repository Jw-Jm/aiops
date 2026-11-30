package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

type ResetRunner func(context.Context, string, ...string) ([]byte, error)

func resetDelete(ctx context.Context, run ResetRunner, contextName, endpoint string, options []byte) error {
	file, err := os.CreateTemp("", "ops-environment-delete-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(options); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	_, err = resetRun(ctx, run, contextName, "delete", "--raw="+endpoint, "-f", file.Name())
	return err
}

type ResetResource struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	UID       string `json:"uid"`
}
type ResetVolume struct {
	ResetResource
	ClaimUID      string `json:"claimUid"`
	LocalPath     string `json:"localPath"`
	ReclaimPolicy string `json:"reclaimPolicy"`
}
type EnvironmentReset struct {
	NamespaceUID   string            `json:"namespaceUid"`
	InstallationID string            `json:"installationId"`
	Namespace      string            `json:"namespace"`
	Context        string            `json:"context"`
	Resources      []ResetResource   `json:"resources"`
	Volumes        []ResetVolume     `json:"volumes"`
	Applied        bool              `json:"applied"`
	After          *EnvironmentCheck `json:"after,omitempty"`
}
type resetMetadata struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace"`
	UID             string            `json:"uid"`
	ResourceVersion string            `json:"resourceVersion"`
	Labels          map[string]string `json:"labels"`
	Annotations     map[string]string `json:"annotations"`
	Owners          []struct {
		UID string `json:"uid"`
	} `json:"ownerReferences"`
}

var resetReleases = map[string]bool{"ops-platform": true, "ops-dependencies": true, "victoria-metrics": true, "victoria-logs": true, "vmalert": true, "ops-collection": true}

func resetRun(ctx context.Context, run ResetRunner, contextName string, args ...string) ([]byte, error) {
	out, err := run(ctx, "kubectl", append([]string{"--context", contextName}, args...)...)
	if err != nil {
		return nil, errors.New("environment reset command failed; no command output disclosed")
	}
	return out, nil
}
func resetOwned(m resetMetadata, namespace, installation string) bool {
	if value := m.Labels["ops.platform.io/installation-id"]; value != "" {
		return value == installation
	}
	return m.Annotations["meta.helm.sh/release-namespace"] == namespace && resetReleases[m.Annotations["meta.helm.sh/release-name"]]
}

// Planning reads metadata only inside the namespace. Any unrecognized resource
// blocks destruction of the entire dedicated namespace, before the first write.
func PlanEnvironmentReset(ctx context.Context, contextName, namespace, namespaceUID, installation string, run ResetRunner) (EnvironmentReset, error) {
	p := EnvironmentReset{Context: contextName, Namespace: namespace, NamespaceUID: namespaceUID, InstallationID: installation, Resources: []ResetResource{}, Volumes: []ResetVolume{}}
	if namespaceUID == "" || installation == "" {
		return p, errors.New("reset requires exact previous namespace UID and installation ID")
	}
	check, err := InspectEnvironment(ctx, contextName, namespace, run)
	if err != nil {
		return p, err
	}
	if check.State != "RESIDUAL" {
		return p, errors.New("reset requires an existing owned installation; clean environments need no reset")
	}
	raw, err := resetRun(ctx, run, contextName, "get", "namespace", namespace, "-o", "json")
	if err != nil {
		return p, err
	}
	var ns struct {
		Metadata resetMetadata `json:"metadata"`
	}
	if json.Unmarshal(raw, &ns) != nil || ns.Metadata.UID != namespaceUID || ns.Metadata.Labels["ops.platform.io/installation-id"] != installation || ns.Metadata.Labels["ops.platform.io/managed-by"] != "opsctl-bootstrap" {
		return p, errors.New("reset namespace identity/ownership differs")
	}
	raw, err = resetRun(ctx, run, contextName, "api-resources", "--verbs=list", "--namespaced=true", "-o", "name")
	if err != nil {
		return p, err
	}
	type item struct {
		kind string
		meta resetMetadata
	}
	var inventory []item
	known := map[string]bool{}
	for _, kind := range strings.Fields(string(raw)) {
		// JSONPath emits metadata objects, never Secret data or ConfigMap values.
		data, e := resetRun(ctx, run, contextName, "-n", namespace, "get", kind, "-o", `jsonpath={range .items[*]}{.metadata}{"\n"}{end}`)
		if e != nil {
			return p, e
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		for {
			var m resetMetadata
			e = decoder.Decode(&m)
			if e == io.EOF {
				break
			}
			if e != nil || m.UID == "" || m.Name == "" || m.Namespace != namespace {
				return p, errors.New("invalid resource metadata in reset inventory")
			}
			inventory = append(inventory, item{kind, m})
			if resetOwned(m, namespace, installation) {
				known[m.UID] = true
			}
		}
	}
	// StatefulSet-generated PVCs deliberately have no ownerReference when their
	// retention policy is Retain. Match the owned controller's exact templates.
	for _, v := range inventory {
		if v.kind == "endpoints" {
			for _, service := range inventory {
				if service.kind == "services" && service.meta.Name == v.meta.Name && known[service.meta.UID] {
					known[v.meta.UID] = true
				}
			}
		}
		if v.kind != "statefulsets.apps" || !known[v.meta.UID] {
			continue
		}
		raw, e := resetRun(ctx, run, contextName, "-n", namespace, "get", v.kind, v.meta.Name, "-o", "json")
		if e != nil {
			return p, e
		}
		var sts struct {
			Spec struct {
				Claims []struct {
					Metadata resetMetadata `json:"metadata"`
				} `json:"volumeClaimTemplates"`
			} `json:"spec"`
		}
		if json.Unmarshal(raw, &sts) != nil {
			return p, errors.New("invalid owned StatefulSet templates")
		}
		for _, claim := range sts.Spec.Claims {
			prefix := claim.Metadata.Name + "-" + v.meta.Name + "-"
			for _, candidate := range inventory {
				if candidate.kind != "persistentvolumeclaims" || !strings.HasPrefix(candidate.meta.Name, prefix) {
					continue
				}
				ordinal, e := strconv.Atoi(strings.TrimPrefix(candidate.meta.Name, prefix))
				if e != nil || ordinal < 0 {
					continue
				}
				matches := true
				for k, value := range claim.Metadata.Labels {
					if candidate.meta.Labels[k] != value {
						matches = false
					}
				}
				if id := candidate.meta.Labels["ops.platform.io/installation-id"]; id != "" && id != installation {
					matches = false
				}
				if matches {
					known[candidate.meta.UID] = true
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, v := range inventory {
			if known[v.meta.UID] {
				continue
			}
			for _, owner := range v.meta.Owners {
				if known[owner.UID] {
					known[v.meta.UID] = true
					changed = true
					break
				}
			}
		}
	}
	for _, v := range inventory {
		m := v.meta
		generated := v.kind == "events" || v.kind == "events.events.k8s.io" || (v.kind == "configmaps" && m.Name == "kube-root-ca.crt") || (v.kind == "serviceaccounts" && m.Name == "default")
		helmRecord := v.kind == "secrets" && strings.HasPrefix(m.Name, "sh.helm.release.v1.") && m.Labels["owner"] == "helm" && resetReleases[m.Labels["name"]]
		if !known[m.UID] && !generated && !helmRecord {
			return p, fmt.Errorf("reset refuses unowned resource %s/%s", v.kind, m.Name)
		}
		p.Resources = append(p.Resources, ResetResource{Kind: v.kind, Name: m.Name, Namespace: namespace, UID: m.UID})
	}
	localClasses := map[string]bool{}
	for _, finding := range check.Findings {
		if finding.Kind == "Namespace" {
			continue
		}
		args := []string{"get", finding.Kind, finding.Name, "-o", "json"}
		if finding.Namespace != "" {
			args = append(args, "-n", finding.Namespace)
		}
		raw, e := resetRun(ctx, run, contextName, args...)
		if e != nil {
			return p, e
		}
		var obj struct {
			Metadata resetMetadata `json:"metadata"`
			Spec     struct {
				StorageClass string `json:"storageClassName"`
				Policy       string `json:"persistentVolumeReclaimPolicy"`
				CSI          any    `json:"csi"`
				HostPath     struct {
					Path string `json:"path"`
				} `json:"hostPath"`
				Local struct {
					Path string `json:"path"`
				} `json:"local"`
				Claim struct {
					Name      string `json:"name"`
					Namespace string `json:"namespace"`
					UID       string `json:"uid"`
				} `json:"claimRef"`
			} `json:"spec"`
		}
		if json.Unmarshal(raw, &obj) != nil || obj.Metadata.UID == "" {
			return p, errors.New("reset associated resource unreadable")
		}
		resource := ResetResource{Kind: finding.Kind, Name: finding.Name, Namespace: finding.Namespace, UID: obj.Metadata.UID}
		if finding.Kind != "PersistentVolume" {
			if !resetOwned(obj.Metadata, namespace, installation) {
				return p, errors.New("reset refuses foreign associated permission")
			}
			p.Resources = append(p.Resources, resource)
			continue
		}
		s := obj.Spec
		if !localClasses[s.StorageClass] {
			raw, err := resetRun(ctx, run, contextName, "get", "storageclass", s.StorageClass, "-o", "json")
			var class struct{ Provisioner string }
			if err != nil || json.Unmarshal(raw, &class) != nil || class.Provisioner != "rancher.io/local-path" {
				return p, errors.New("reset refuses unavailable or non-local-path storage provisioner")
			}
			localClasses[s.StorageClass] = true
		}
		localPath := s.HostPath.Path
		if localPath == "" {
			localPath = s.Local.Path
		}
		claimOwned := false
		for _, v := range inventory {
			if v.kind == "persistentvolumeclaims" && v.meta.Name == s.Claim.Name && v.meta.UID == s.Claim.UID && known[v.meta.UID] {
				claimOwned = true
			}
		}
		base := path.Dir(localPath)
		if !claimOwned || s.Claim.Namespace != namespace || s.StorageClass == "" || s.CSI != nil || (base != "/var/lib/rancher/k3s/storage" && base != "/var/local-path-provisioner") || !strings.HasPrefix(path.Base(localPath), "pvc-"+s.Claim.UID+"_"+namespace+"_") || (s.Policy != "Retain" && s.Policy != "Delete") {
			return p, errors.New("reset refuses external/shared/unbound or unowned storage")
		}
		p.Volumes = append(p.Volumes, ResetVolume{ResetResource: resource, ClaimUID: s.Claim.UID, LocalPath: localPath, ReclaimPolicy: s.Policy})
	}
	return p, nil
}

// Only local-path storage is supported for destructive fresh reset. External
// stores require their own ownership and deletion contract before enabling reset.
func ResetEnvironment(ctx context.Context, contextName, namespace, namespaceUID, installation string, run ResetRunner) (EnvironmentReset, error) {
	p, err := PlanEnvironmentReset(ctx, contextName, namespace, namespaceUID, installation, run)
	if err != nil {
		return p, err
	}
	remove := func(resource ResetResource) error {
		kind := strings.ToLower(resource.Kind)
		var endpoint string
		switch kind {
		case "namespace":
			endpoint = "/api/v1/namespaces/" + resource.Name
		case "rolebinding", "role":
			endpoint = "/apis/rbac.authorization.k8s.io/v1/namespaces/" + resource.Namespace + "/" + kind + "s/" + resource.Name
		case "clusterrolebinding", "clusterrole":
			endpoint = "/apis/rbac.authorization.k8s.io/v1/" + kind + "s/" + resource.Name
		default:
			return errors.New("unsupported reset deletion kind")
		}
		options, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": resource.UID}})
		// kubectl accepts raw DELETE bodies from a private temporary file.
		return resetDelete(ctx, run, contextName, endpoint, options)
	}
	if err = remove(ResetResource{Kind: "Namespace", Name: namespace, UID: namespaceUID}); err != nil {
		return p, err
	}
	p.Applied = true
	if _, err = resetRun(ctx, run, contextName, "wait", "--for=delete", "namespace/"+namespace, "--timeout=180s"); err != nil {
		return p, err
	}
	for _, v := range p.Volumes {
		if v.ReclaimPolicy == "Retain" {
			patch, _ := json.Marshal([]map[string]any{{"op": "test", "path": "/metadata/uid", "value": v.UID}, {"op": "test", "path": "/spec/claimRef/uid", "value": v.ClaimUID}, {"op": "replace", "path": "/spec/persistentVolumeReclaimPolicy", "value": "Delete"}})
			if _, err = resetRun(ctx, run, contextName, "patch", "pv", v.Name, "--type=json", "-p", string(patch)); err != nil {
				return p, err
			}
		}
		if _, err = resetRun(ctx, run, contextName, "wait", "--for=delete", "pv/"+v.Name, "--timeout=180s"); err != nil {
			return p, err
		}
	}
	for _, v := range p.Resources {
		if v.Namespace == namespace {
			continue
		}
		if err = remove(v); err != nil {
			return p, err
		}
	}
	after, err := InspectEnvironment(ctx, contextName, namespace, run)
	p.After = &after
	if err != nil {
		return p, err
	}
	if after.State != "CLEAN" {
		return p, errors.New("reset incomplete; target is not CLEAN")
	}
	return p, nil
}
