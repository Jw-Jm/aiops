package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestLicenseAuditInputRejectsAmbiguityAndPublicCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		mode      os.FileMode
		valid     bool
	}{
		{"valid", `{"schemaVersion":"license-audit-input/v1","databaseUrl":"postgresql://private","tenantId":"11111111-1111-4111-8111-111111111111"}`, 0600, true},
		{"duplicate", `{"schemaVersion":"license-audit-input/v1","databaseUrl":"first","databaseUrl":"second","tenantId":"11111111-1111-4111-8111-111111111111"}`, 0600, false},
		{"public", `{"schemaVersion":"license-audit-input/v1","databaseUrl":"postgresql://private","tenantId":"11111111-1111-4111-8111-111111111111"}`, 0644, false},
		{"unknown", `{"schemaVersion":"license-audit-input/v1","databaseUrl":"postgresql://private","tenantId":"11111111-1111-4111-8111-111111111111","sql":"untrusted"}`, 0600, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "audit.json")
			if err := os.WriteFile(p, []byte(tc.raw), tc.mode); err != nil {
				t.Fatal(err)
			}
			_, err := readLicenseRestoreAuditInput(p)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}

func TestLicenseAuditTenantMustMatchInstalledAPI(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s' '{"metadata":{"uid":"deployment","annotations":{"meta.helm.sh/release-namespace":"ops"}},"spec":{"template":{"spec":{"containers":[{"name":"api","env":[{"name":"NATIVE_AUTH_TENANT_ID","value":"11111111-1111-4111-8111-111111111111"}]}]}}}}'
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := validateLicenseAuditTarget(t.Context(), "test", "ops", uuid.MustParse("11111111-1111-4111-8111-111111111111")); err != nil {
		t.Fatal(err)
	}
	if err := validateLicenseAuditTarget(t.Context(), "test", "ops", uuid.MustParse("22222222-2222-4222-8222-222222222222")); err == nil {
		t.Fatal("foreign tenant accepted")
	}
	if err := validateLicenseAuditTarget(t.Context(), "test", "other", uuid.MustParse("11111111-1111-4111-8111-111111111111")); err == nil {
		t.Fatal("foreign installation accepted")
	}
}
