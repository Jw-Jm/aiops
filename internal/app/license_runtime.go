package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"ops-platform/internal/auth"
	"ops-platform/internal/license"
	"ops-platform/internal/licensegate"
)

type runtimeLicenseKey struct{}

// WithRuntimeLicenseGate shares the verified gate with embedded API/Worker
// runtimes. It grants no access until the gate confirms a signed cluster license;
// deployment bootstrap still creates its gate from the built-in issuer trust.
func WithRuntimeLicenseGate(ctx context.Context, gate *licensegate.Gate) context.Context {
	return context.WithValue(ctx, runtimeLicenseKey{}, gate)
}

func startRuntimeLicense(ctx context.Context) (context.Context, *licensegate.Gate, context.CancelFunc) {
	trust, _ := license.BuiltinTrust()
	ca, _ := os.ReadFile("/var/run/secrets/ops-platform/license/ca.pem")
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
	host := os.Getenv("KUBERNETES_SERVICE_HOST")
	port := os.Getenv("KUBERNETES_SERVICE_PORT_HTTPS")
	if port == "" {
		port = "443"
	}
	source := licensegate.KubernetesIdentity{Client: client, Endpoint: "https://" + net.JoinHostPort(host, port), TokenFile: "/var/run/secrets/ops-platform/license/token"}
	token := func() string {
		raw, err := os.ReadFile("/etc/ops-license/license")
		if err != nil || len(raw) > license.MaxTokenBytes {
			return ""
		}
		return strings.TrimSpace(string(raw))
	}
	gate := licensegate.NewGate(trust, token, source)
	child, cancel := context.WithCancel(ctx)
	gate.Refresh(child)
	child = WithRuntimeLicenseGate(child, gate)
	go gate.Run(child, licensegate.RefreshInterval)
	return child, gate, cancel
}
func runtimeLicenseAllowed(ctx context.Context) bool {
	g, ok := ctx.Value(runtimeLicenseKey{}).(*licensegate.Gate)
	return ok && g != nil && g.Snapshot().Status == license.StatusActive
}
func licensedHandler(g *licensegate.Gate, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := g.Snapshot()
		if r.URL.Path == "/api/v1/license/status" && r.Method == http.MethodGet {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"schemaVersion": "cluster-license-status/v1", "status": s.Status, "active": s.Status == license.StatusActive}})
			return
		}
		securityAdministration := r.URL.Path == "/api/v1/admin/users" || strings.HasPrefix(r.URL.Path, "/api/v1/admin/users/") || r.URL.Path == "/api/v1/admin/role-bindings" || strings.HasPrefix(r.URL.Path, "/api/v1/admin/role-bindings/")
		auditRead := r.Method == http.MethodGet && (r.URL.Path == "/api/v1/audit-records" || strings.HasPrefix(r.URL.Path, "/api/v1/audit-records/"))
		management := strings.HasPrefix(r.URL.Path, "/api/v1/auth/") || securityAdministration || auditRead || r.URL.Path == "/health" || r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/evidence/")
		if strings.HasPrefix(r.URL.Path, "/api/") && !management && s.Status != license.StatusActive {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "LICENSE_REQUIRED", "message": "集群授权尚未生效，请恢复许可证后重试", "requestId": auth.RequestIDFromHeader(r.Header.Get("X-Request-ID")), "retryable": false, "details": map[string]any{"licenseStatus": s.Status}})
			return
		}
		next.ServeHTTP(w, r)
	})
}
