package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestInspectEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, resource, response, state string
		failure                         bool
		findings                        int
	}{
		{"clean", "", "", "CLEAN", false, 0},
		{"existing namespace", "namespace", `{"metadata":{"name":"ops-test","uid":"ns-uid"},"data":{"password":"SECRET-CANARY"}}`, "RESIDUAL", false, 1},
		{"deleted namespace retained PV", "persistentvolumes", `{"items":[{"metadata":{"name":"old-data"},"spec":{"claimRef":{"namespace":"ops-test"}},"status":{"phase":"Released"}}]}`, "RESIDUAL", false, 1},
		{"cross namespace binding", "rolebindings", `{"items":[{"metadata":{"name":"collector","namespace":"apps"},"subjects":[{"namespace":"ops-test"}]}]}`, "RESIDUAL", false, 1},
		{"cluster binding", "clusterrolebindings", `{"items":[{"metadata":{"name":"old-binding"},"subjects":[{"namespace":"ops-test"}]}]}`, "RESIDUAL", false, 1},
		{"orphan release role", "clusterroles", `{"items":[{"metadata":{"name":"old-role","annotations":{"meta.helm.sh/release-namespace":"ops-test"}}}]}`, "RESIDUAL", false, 1},
		{"orphan cross namespace role", "roles", `{"items":[{"metadata":{"name":"old-collector-role","namespace":"apps","annotations":{"meta.helm.sh/release-namespace":"ops-test"}}}]}`, "RESIDUAL", false, 1},
		{"unrelated volume", "persistentvolumes", `{"items":[{"metadata":{"name":"foreign"},"spec":{"claimRef":{"namespace":"other"}}}]}`, "CLEAN", false, 0},
		{"unrelated binding", "rolebindings", `{"items":[{"metadata":{"name":"foreign","namespace":"other"},"subjects":[{"namespace":"other"}]}]}`, "CLEAN", false, 0},
		{"access denied", "persistentvolumes", "", "UNKNOWN", true, 0},
		{"namespace denied", "namespace", "", "UNKNOWN", true, 0},
		{"malformed list", "rolebindings", `{}`, "UNKNOWN", false, 0},
		{"malformed namespace", "namespace", `{}`, "UNKNOWN", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(_ context.Context, command string, args ...string) ([]byte, error) {
				if command != "kubectl" || len(args) < 4 || args[0] != "--context" || args[1] != "test-context" || args[2] != "get" {
					t.Fatalf("non-read-only or unscoped command: %s %v", command, args)
				}
				if args[3] == tc.resource {
					if tc.failure {
						return nil, errors.New("SECRET-CANARY")
					}
					return []byte(tc.response), nil
				}
				if args[3] == "namespace" {
					return nil, nil
				}
				return []byte(`{"items":[]}`), nil
			}
			report, err := InspectEnvironment(t.Context(), "test-context", "ops-test", run)
			if report.State != tc.state || len(report.Findings) != tc.findings || (err != nil) != (tc.state == "UNKNOWN") {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			raw, _ := json.Marshal(report)
			if strings.Contains(string(raw), "SECRET-CANARY") || (err != nil && strings.Contains(err.Error(), "SECRET-CANARY")) {
				t.Fatal("resource data or command error leaked")
			}
		})
	}
}

func TestInspectEnvironmentRejectsUnboundedTargets(t *testing.T) {
	for _, ns := range []string{"", "default", "kube-system", "bad/name"} {
		_, err := InspectEnvironment(t.Context(), "test-context", ns, func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("invalid target queried cluster")
			return nil, nil
		})
		if err == nil {
			t.Fatalf("accepted namespace %q", ns)
		}
	}
}
