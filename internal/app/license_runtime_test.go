package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/license"
	"ops-platform/internal/licensegate"
	"testing"
)

type unavailableLicenseIdentity struct{}

func (unavailableLicenseIdentity) ConfirmIdentity(context.Context) (string, error) {
	return "11111111-1111-4111-8111-111111111111", nil
}
func TestLicenseManagementModeBlocksBusinessAndRetainsAuthentication(t *testing.T) {
	trust, err := license.BuiltinTrust()
	if err != nil {
		t.Fatal(err)
	}
	g := licensegate.NewGate(trust, func() string { return "" }, unavailableLicenseIdentity{})
	g.Refresh(t.Context())
	handler := licensedHandler(g, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		path   string
		status int
	}{{"/api/v1/resources", 403}, {"/api/v1/assistant", 403}, {"/api/v1/admin/source-registrations", 403}, {"/api/v1/admin/users", 204}, {"/api/v1/admin/role-bindings", 204}, {"/api/v1/audit-records", 204}, {"/api/v1/auth/session", 204}, {"/api/v1/auth/login", 204}, {"/api/v1/license/status", 200}, {"/healthz", 204}} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
		if w.Code == http.StatusForbidden {
			var body map[string]any
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || body["message"] == "" || body["requestId"] == "" || body["retryable"] != false || body["details"] == nil {
				t.Fatal("license rejection must preserve the public error envelope")
			}
		}
	}
	if runtimeLicenseAllowed(t.Context()) {
		t.Fatal("missing license context granted business access")
	}
}
