package contract_test

import (
	"bytes"
	"gopkg.in/yaml.v3"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestManagedSourceChartUsesDedicatedKeyAndMemoryMaterial(t *testing.T) {
	args := []string{"template", "source-check", "../../deploy/charts/ops-platform", "--namespace", "ops-test", "--set", "managedSources.transitKey=sources-private", "--set", "managedSources.allowedCIDRs[0]=192.168.139.0/24"}
	args = append(args, "--set", "workloadsEnabled=true", "--set", "runtime.oidcIssuerURL=https://issuer.invalid", "--set", "runtime.profile=core")
	for _, component := range []string{"api", "worker", "web"} {
		args = append(args, "--set", "components."+component+".image=registry.invalid/"+component+"@sha256:"+strings.Repeat("0", 64))
	}
	raw, err := exec.Command("helm", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v %s", err, raw)
	}
	if !bytes.Contains(raw, []byte("ops-managed-source-egress")) || !bytes.Contains(raw, []byte("medium: Memory")) || !bytes.Contains(raw, []byte("SOURCE_MATERIAL_DIRECTORY")) {
		t.Fatal("managed egress or memory-only materials missing")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	seen := map[string]bool{}
	for {
		var object struct {
			Kind     string
			Metadata struct{ Name string }
			Spec     struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Env []struct{ Name, Value string }
						}
					}
				}
			}
		}
		err := decoder.Decode(&object)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if object.Kind != "Deployment" {
			continue
		}
		for _, c := range object.Spec.Template.Spec.Containers {
			for _, e := range c.Env {
				if e.Name == "OPENBAO_SOURCE_TRANSIT_KEY" {
					if e.Value != "sources-private" {
						t.Fatal("wrong source key")
					}
					seen[object.Metadata.Name] = true
				}
			}
		}
	}
	if !seen["ops-api"] || !seen["ops-worker"] {
		t.Fatalf("missing dedicated key on API/Worker: %v", seen)
	}
	for _, key := range []string{"evidence-archive", "audit-signing", "investigation-signing"} {
		if _, err := exec.Command("helm", append(args, "--set", "managedSources.transitKey="+key)...).CombinedOutput(); err == nil {
			t.Fatalf("shared key %s accepted", key)
		}
	}
}
