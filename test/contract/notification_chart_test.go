package contract_test

import (
	"bytes"
	"gopkg.in/yaml.v3"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestNotificationChartUsesDedicatedKeyOnAPIAndWorker(t *testing.T) {
	args := []string{"template", "notification-check", "../../deploy/charts/ops-platform", "--namespace", "ops-test", "--set", "notifications.transitKey=notify-private"}
	args = append(args, "--set", "workloadsEnabled=true", "--set", "runtime.oidcIssuerURL=https://issuer.invalid", "--set", "runtime.profile=core")
	for _, component := range []string{"api", "worker", "web"} {
		args = append(args, "--set", "components."+component+".image=registry.invalid/"+component+"@sha256:"+strings.Repeat("0", 64))
	}
	raw, err := exec.Command("helm", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v %s", err, raw)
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
				if e.Name == "OPENBAO_NOTIFICATION_TRANSIT_KEY" {
					if e.Value != "notify-private" {
						t.Fatal("wrong notification key")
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
		if _, err := exec.Command("helm", append(args, "--set", "notifications.transitKey="+key)...).CombinedOutput(); err == nil {
			t.Fatalf("shared key %s accepted", key)
		}
	}
}
