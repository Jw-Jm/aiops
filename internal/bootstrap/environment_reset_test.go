package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestFreshResetOwnershipAndDeletion(t *testing.T) {
	for _, tc := range []struct {
		name                                    string
		foreign, wrongUID, external, unreadable bool
		standard, wrongProvisioner, outsidePath bool
	}{
		{name: "owned"}, {name: "foreign resource", foreign: true}, {name: "replaced namespace", wrongUID: true}, {name: "external store", external: true}, {name: "unreadable kind", unreadable: true},
		{name: "standard local-path class", standard: true}, {name: "wrong provisioner", wrongProvisioner: true}, {name: "outside local root", outsidePath: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			namespaceDeleted := false
			volumeDeleted := false
			meta := func(name, uid string) map[string]any {
				return map[string]any{"name": name, "uid": uid, "namespace": "ops-test", "annotations": map[string]string{"meta.helm.sh/release-namespace": "ops-test", "meta.helm.sh/release-name": "ops-dependencies"}}
			}
			run := func(_ context.Context, command string, args ...string) ([]byte, error) {
				joined := strings.Join(args, " ")
				encode := func(v any) ([]byte, error) { return json.Marshal(v) }
				if command != "kubectl" {
					t.Fatal(command)
				}
				if strings.Contains(joined, "api-resources") {
					return []byte("configmaps\nstatefulsets.apps\npersistentvolumeclaims\n"), nil
				}
				if strings.Contains(joined, "get storageclass ") {
					provisioner := "rancher.io/local-path"
					if tc.wrongProvisioner {
						provisioner = "external.example/shared"
					}
					return encode(map[string]string{"provisioner": provisioner})
				}
				if strings.Contains(joined, "delete --raw=") {
					writes++
					body, err := os.ReadFile(args[len(args)-1])
					if err != nil {
						t.Fatal(err)
					}
					var options map[string]any
					_ = json.Unmarshal(body, &options)
					if options["preconditions"].(map[string]any)["uid"] != "ns-uid" {
						t.Fatal("missing UID precondition")
					}
					namespaceDeleted = true
					return nil, nil
				}
				if strings.Contains(joined, "patch pv") {
					writes++
					if !namespaceDeleted || !strings.Contains(joined, `"op":"test","path":"/metadata/uid","value":"pv-uid"`) {
						t.Fatal("unscoped volume mutation")
					}
					volumeDeleted = true
					return nil, nil
				}
				if strings.Contains(joined, "wait --for=delete") {
					return nil, nil
				}
				if strings.Contains(joined, "get namespace ") {
					if namespaceDeleted {
						return nil, nil
					}
					uid := "ns-uid"
					if tc.wrongUID {
						uid = "other"
					}
					return encode(map[string]any{"metadata": map[string]any{"name": "ops-test", "uid": uid, "labels": map[string]string{"ops.platform.io/installation-id": "install", "ops.platform.io/managed-by": "opsctl-bootstrap"}}})
				}
				pv := map[string]any{"metadata": map[string]string{"name": "pv", "uid": "pv-uid"}, "spec": map[string]any{"storageClassName": "local-path", "persistentVolumeReclaimPolicy": "Retain", "hostPath": map[string]string{"path": "/var/lib/rancher/k3s/storage/pvc-claim-uid_ops-test_data-db-0"}, "claimRef": map[string]string{"namespace": "ops-test", "name": "data-db-0", "uid": "claim-uid"}}}
				if tc.external {
					pv["spec"].(map[string]any)["csi"] = map[string]string{"driver": "external"}
				}
				if tc.standard {
					pv["spec"].(map[string]any)["storageClassName"] = "standard"
					pv["spec"].(map[string]any)["hostPath"] = map[string]string{"path": "/var/local-path-provisioner/pvc-claim-uid_ops-test_data-db-0"}
				}
				if tc.outsidePath {
					pv["spec"].(map[string]any)["hostPath"] = map[string]string{"path": "/foreign/pvc-claim-uid_ops-test_data-db-0"}
				}
				if strings.Contains(joined, "get persistentvolumes") {
					items := []any{}
					if !volumeDeleted {
						items = append(items, pv)
					}
					return encode(map[string]any{"items": items})
				}
				if strings.Contains(joined, "get PersistentVolume pv") {
					return encode(pv)
				}
				if strings.Contains(joined, "get statefulsets.apps db") {
					return encode(map[string]any{"spec": map[string]any{"volumeClaimTemplates": []any{map[string]any{"metadata": map[string]string{"name": "data"}}}}})
				}
				if strings.Contains(joined, "jsonpath=") {
					if strings.Contains(joined, "get configmaps") {
						if tc.unreadable {
							return nil, errors.New("SECRET-CANARY")
						}
						m := meta("config", "config-uid")
						if tc.foreign {
							delete(m, "annotations")
						}
						return encode(m)
					}
					if strings.Contains(joined, "get statefulsets.apps") {
						return encode(meta("db", "sts-uid"))
					}
					if strings.Contains(joined, "get persistentvolumeclaims") {
						m := meta("data-db-0", "claim-uid")
						delete(m, "annotations")
						return encode(m)
					}
				}
				return encode(map[string]any{"items": []any{}})
			}
			plan, err := ResetEnvironment(t.Context(), "test", "ops-test", "ns-uid", "install", run)
			if tc.name == "owned" || tc.standard {
				if err != nil || !plan.Applied || plan.After == nil || plan.After.State != "CLEAN" || writes != 2 {
					t.Fatalf("plan=%+v err=%v writes=%d", plan, err, writes)
				}
			} else if err == nil || writes != 0 || strings.Contains(err.Error(), "SECRET-CANARY") {
				t.Fatalf("err=%v writes=%d", err, writes)
			}
		})
	}
}
