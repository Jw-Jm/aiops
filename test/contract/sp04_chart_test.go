package contract_test

import (
	"bytes"
	"encoding/json"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSP04ChartUsesExistingWorkerAndSeparateCredentials(t *testing.T) {
	values := map[string]any{"workloadsEnabled": true, "runtime": map[string]any{"oidcIssuerURL": "https://keycloak.example.invalid", "profile": "core"}, "components": map[string]any{}}
	values["global"] = map[string]any{"imagePullPolicy": "Never"}
	for _, name := range []string{"api", "worker", "web"} {
		values["components"].(map[string]any)[name] = map[string]any{"image": "registry.example.invalid/platform/" + name + "@sha256:0000000000000000000000000000000000000000000000000000000000000000"}
	}
	values["sp04"] = map[string]any{"enabled": true, "allowedWorkerCIDRs": []string{"10.0.0.0/24"}, "archiveBackendLogicalID": "archive-qualified", "kubernetesAPI": map[string]any{"localCollector": true, "cidrs": []string{"10.96.0.1/32"}}, "leaseNames": []string{"sp04-graph"}, "clusters": []any{map[string]any{"Tenant": "tenant-a", "ClusterUID": "cluster-a", "SourceID": "source-a", "SourceRevision": 1, "BackendLogicalID": "cluster-a", "Endpoint": "https://10.96.0.1:443", "TokenFile": "/var/run/secrets/ops-platform/kubernetes/token", "CAFile": "/var/run/secrets/ops-platform/kubernetes/ca.pem", "LeaseNamespace": "ops-system", "LeaseName": "sp04-graph", "Namespaces": []string{"ops-system"}}}}
	path := filepath.Join(t.TempDir(), "values.yaml")
	raw, _ := yaml.Marshal(values)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("helm", "template", "sp04", "../../deploy/charts/ops-platform", "--namespace", "ops-system", "-f", path)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("render: %s %v", output, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(output))
	deployments := 0
	foundRuntime := false
	foundIngress := false
	foundCollectorIdentity := false
	for {
		var obj map[string]any
		err := decoder.Decode(&obj)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if obj == nil {
			continue
		}
		kind, _ := obj["kind"].(string)
		meta, _ := obj["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		if kind == "ConfigMap" && name == "ops-sp04-runtime" {
			data := obj["data"].(map[string]any)
			for _, process := range []string{"api", "worker"} {
				var cfg map[string]any
				if json.Unmarshal([]byte(data[process+".json"].(string)), &cfg) != nil {
					t.Fatal("runtime JSON malformed")
				}
				if process == "worker" {
					clusters := cfg["Clusters"].([]any)
					if clusters[0].(map[string]any)["DedicatedCollector"] != true {
						t.Fatal("local collection still uses Worker credential directly")
					}
				}

				if process == "api" {
					if _, exists := cfg["Sources"]; exists {
						t.Fatal("API received source credentials/config")
					}
				}
			}
			foundRuntime = true
		}
		if kind == "ServiceAccount" && name == "ops-collector" {
			if obj["automountServiceAccountToken"] != false {
				t.Fatal("collector mounted a persistent/default token")
			}
			foundCollectorIdentity = true
		}
		if kind == "Deployment" {
			deployments++
			pod := obj["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
			for _, c := range pod["containers"].([]any) {
				if c.(map[string]any)["imagePullPolicy"] != "Never" {
					t.Fatal("offline Chart permits image pulls")
				}
			}
			if name == "ops-worker" {
				spec := obj["spec"].(map[string]any)
				if spec["replicas"] != 2 {
					t.Fatal("QPS requires two Workers")
				}
				encoded, _ := json.Marshal(spec)
				if !bytes.Contains(encoded, []byte("SP04_OWNER_ENDPOINT")) || !bytes.Contains(encoded, []byte("graph-mtls")) {
					t.Fatal("Worker route/listener not wired")
				}
			}
		}
		if kind == "ClusterRole" {
			rules, _ := json.Marshal(obj["rules"])
			for _, forbidden := range []string{"kubevirt", "datavolumes", "secrets", "create", "delete"} {
				if bytes.Contains(rules, []byte(forbidden)) {
					t.Fatal("collector exceeded readonly nonvirtual scope")
				}
			}
		}
		if kind == "RoleBinding" || kind == "ClusterRoleBinding" {
			role, ok := obj["roleRef"].(map[string]any)
			if !ok || len(role) != 3 || role["apiGroup"] != "rbac.authorization.k8s.io" || role["kind"] == nil || role["name"] == nil {
				t.Fatalf("%s/%s has an invalid Kubernetes RoleRef: %v", kind, name, role)
			}
			labels, _ := meta["labels"].(map[string]any)
			if labels["ops.platform.io/release"] != "sp04" {
				t.Fatalf("%s/%s lacks release ownership", kind, name)
			}
		}
		if kind == "NetworkPolicy" && name == "ops-sp04-worker-graph-ingress" {
			encoded, _ := json.Marshal(obj["spec"])
			if !bytes.Contains(encoded, []byte("api")) || !bytes.Contains(encoded, []byte("8082")) {
				t.Fatal("internal graph ingress missing")
			}
			foundIngress = true
		}
	}
	if !foundCollectorIdentity {
		t.Fatal("separate collector identity missing")
	}
	if deployments != 3 || !foundRuntime || !foundIngress {
		t.Fatalf("third service or incomplete wiring: deployments=%d runtime=%v ingress=%v", deployments, foundRuntime, foundIngress)
	}

	// Pod log access is opt-in and stays namespace-scoped, get-only.
	if bytes.Contains(output, []byte("pods/log")) {
		t.Fatal("native log permission granted by default")
	}
	command.Args = append(command.Args, "--set", "sp04.clusters[0].PodLogs=true")
	command = exec.Command("helm", command.Args[1:]...)
	logs, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("native log chart: %s %v", logs, err)
	}
	documents := yaml.NewDecoder(bytes.NewReader(logs))
	foundLogs := false
	for {
		var object map[string]any
		err := documents.Decode(&object)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if object == nil {
			continue
		}
		rules, _ := object["rules"].([]any)
		for _, raw := range rules {
			rule := raw.(map[string]any)
			encoded, _ := json.Marshal(rule["resources"])
			if !bytes.Contains(encoded, []byte("pods/log")) {
				continue
			}
			if object["kind"] != "Role" || object["metadata"].(map[string]any)["namespace"] != "ops-system" {
				t.Fatal("log permission escaped configured namespace")
			}
			verbs, _ := json.Marshal(rule["verbs"])
			if string(verbs) != `["get"]` {
				t.Fatal("log permission gained write/stream verbs")
			}
			foundLogs = true
		}
	}
	if !foundLogs {
		t.Fatal("explicit native log permission missing")
	}
	command.Args = append(command.Args, "--set", "sp04.workerReplicas=3")
	command = exec.Command("helm", command.Args[1:]...)
	if _, err := command.CombinedOutput(); err == nil {
		t.Fatal("unbudgeted third Worker accepted")
	}
}
