package contract_test

import (
	"bytes"
	"io"
	"os/exec"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCurrentSP05PodMetricsMinimalReadPermission(t *testing.T) {
	cmd := exec.Command("helm", "template", "metrics-check", "../../deploy/charts/ops-platform", "--namespace", "ops-test", "--set", "sp04.enabled=true", "--set", "sp04.allowedWorkerCIDRs[0]=10.0.0.0/24", "--set", "sp04.archiveBackendLogicalID=archive-test", "--set", "sp04.kubernetesAPI.localCollector=true", "--set", "sp05.enabled=true", "--set", "sp04.clusters[0].SourceRevision=1", "--set", "sp04.clusters[0].BackendLogicalID=metrics-shape", "--set", "sp04.clusters[0].Namespaces={ops-test,apps}", "--set", "sp04.leaseNames={graph}")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v %s", err, raw)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	foundNode, foundPods := false, map[string]bool{}
	for {
		var object struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Namespace string `yaml:"namespace"`
			} `yaml:"metadata"`
			Rules []struct {
				Groups    []string `yaml:"apiGroups"`
				Resources []string `yaml:"resources"`
				Verbs     []string `yaml:"verbs"`
			} `yaml:"rules"`
		}
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if object.Kind != "ClusterRole" && object.Kind != "Role" {
			continue
		}
		for _, rule := range object.Rules {
			if len(rule.Groups) != 1 || rule.Groups[0] != "metrics.k8s.io" {
				continue
			}
			if len(rule.Verbs) != 1 || rule.Verbs[0] != "get" || len(rule.Resources) != 1 {
				t.Fatalf("metric read permission expanded: %+v", rule)
			}
			if object.Kind == "ClusterRole" {
				if rule.Resources[0] != "nodes" {
					t.Fatal("Pod metrics escaped declared namespaces")
				}
				foundNode = true
			} else {
				if rule.Resources[0] != "pods" || (object.Metadata.Namespace != "ops-test" && object.Metadata.Namespace != "apps") {
					t.Fatal("Pod metrics scope changed")
				}
				foundPods[object.Metadata.Namespace] = true
			}
		}
	}
	if !foundNode || len(foundPods) != 2 {
		t.Fatal("metrics read rule absent")
	}
}
