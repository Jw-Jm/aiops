package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ops-platform/internal/bootstrap"
)

func TestEnvironmentCheckCLI(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$4" = namespace ]; then
  if [ "$OPS_CHECK_CASE" = residual ]; then printf '%s' '{"metadata":{"name":"ops-test","uid":"existing"}}'; fi
elif [ "$OPS_CHECK_CASE" = unknown ]; then
  printf '%s' 'SECRET-CANARY' >&2
  exit 1
else
  printf '%s' '{"items":[]}'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, tc := range []struct {
		mode, state string
		fail        bool
	}{{"clean", "CLEAN", false}, {"residual", "RESIDUAL", true}, {"unknown", "UNKNOWN", true}} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("OPS_CHECK_CASE", tc.mode)
			var out, stderr bytes.Buffer
			err := run(t.Context(), []string{"environment", "check", "--context", "test-context", "--namespace", "ops-test"}, &out, &stderr)
			var report bootstrap.EnvironmentCheck
			if json.Unmarshal(out.Bytes(), &report) != nil || report.State != tc.state || (err != nil) != tc.fail {
				t.Fatalf("out=%s err=%v", out.String(), err)
			}
			if bytes.Contains(out.Bytes(), []byte("SECRET-CANARY")) || (err != nil && err.Error() == "SECRET-CANARY") {
				t.Fatal("command stderr leaked")
			}
		})
	}
}
