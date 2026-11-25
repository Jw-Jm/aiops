package main

import (
	"context"
	"encoding/json"
	"io"
	"ops-platform/internal/profile"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoUnsealProvisionRetryAndReadFailures(t *testing.T) {
	for _, scenario := range []string{"retry", "unreadable", "existing storage"} {
		t.Run(scenario, func(t *testing.T) {
			ns := `{"metadata":{"uid":"namespace","labels":{"ops.platform.io/managed-by":"opsctl-bootstrap","ops.platform.io/installation-id":"11111111-1111-4111-8111-111111111111"}}}`
			secret := []byte{}
			writes := 0
			run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				if strings.Contains(line, "get namespace") {
					return []byte(ns), nil
				}
				if strings.Contains(line, "get secret") {
					if scenario == "unreadable" {
						return nil, os.ErrPermission
					}
					return secret, nil
				}
				if strings.Contains(line, "get pvc") {
					if scenario == "existing storage" {
						return []byte(`{"items":[{}]}`), nil
					}
					return []byte(`{"items":[]}`), nil
				}
				if strings.Contains(line, "create -f") {
					writes++
					raw, e := os.ReadFile(args[len(args)-1])
					if e != nil {
						return nil, e
					}
					var doc map[string]any
					if json.Unmarshal(raw, &doc) != nil {
						t.Fatal("invalid Secret")
					}
					secret = raw
					return []byte("created"), nil
				}
				t.Fatalf("unexpected command: %s", line)
				return nil, nil
			}
			p := profile.ResolvedProfile{}
			p.Kubernetes.Context = "test"
			p.Kubernetes.ClusterUID = "22222222-2222-4222-8222-222222222222"
			backup := filepath.Join(t.TempDir(), "seal.json")
			err := provisionAutoUnseal(t.Context(), p, "ops-test", run, backup, io.Discard)
			if scenario != "retry" {
				if err == nil || writes != 0 {
					t.Fatal("unsafe provisioning")
				}
				if _, e := os.Stat(backup); !os.IsNotExist(e) {
					t.Fatal("unexpected backup")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			original := string(secret)
			before, e := os.ReadFile(backup)
			if e != nil {
				t.Fatal(e)
			}
			if err = provisionAutoUnseal(t.Context(), p, "ops-test", run, backup, io.Discard); err != nil {
				t.Fatal(err)
			}
			after, e := os.ReadFile(backup)
			if e != nil {
				t.Fatal(e)
			}
			if writes != 1 || string(secret) != original || string(before) != string(after) {
				t.Fatal("retry replaced key or backup")
			}
		})
	}
}
