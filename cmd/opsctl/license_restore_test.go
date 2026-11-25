package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestLicenseRestoreEnforcesOwnershipAndOptimisticWrite(t *testing.T) {
	for _, scenario := range []string{"missing", "existing", "foreign", "changed namespace", "unreadable"} {
		t.Run(scenario, func(t *testing.T) {
			reads, writes := 0, 0
			previous := ""
			if scenario == "existing" {
				previous = "license-uid"
			}
			run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				if strings.Contains(line, "get namespace") {
					reads++
					uid := "ns"
					if scenario == "changed namespace" && reads > 1 {
						uid = "other"
					}
					return []byte(`{"metadata":{"uid":"` + uid + `","labels":{"ops.platform.io/managed-by":"opsctl-bootstrap","ops.platform.io/installation-id":"install"}}}`), nil
				}
				if strings.Contains(line, "get configmap") {
					if scenario == "unreadable" {
						return nil, os.ErrPermission
					}
					if scenario == "existing" || scenario == "foreign" {
						return []byte(`{"metadata":{"uid":"license-uid","resourceVersion":"42","labels":{"ops.platform.io/managed-by":"opsctl-bootstrap","ops.platform.io/installation-id":"install"}}}`), nil
					}
					return nil, nil
				}
				writes++
				for i, arg := range args {
					if arg == "-f" {
						raw, err := os.ReadFile(args[i+1])
						if err != nil {
							t.Fatal(err)
						}
						var doc map[string]any
						if json.Unmarshal(raw, &doc) != nil {
							t.Fatal("bad write")
						}
						if scenario == "existing" {
							m := doc["metadata"].(map[string]any)
							if m["uid"] != "license-uid" || m["resourceVersion"] != "42" {
								t.Fatal("missing optimistic conditions")
							}
						}
					}
				}
				return []byte("license-uid"), nil
			}
			_, err := restoreLicense(t.Context(), run, "test", "ops", "ns", "install", previous, "verified-token")
			want := scenario == "missing" || scenario == "existing"
			if (err == nil) != want || (writes == 1) != want {
				t.Fatalf("err=%v writes=%d", err, writes)
			}
		})
	}
}
