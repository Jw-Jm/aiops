package app

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ops-platform/internal/bootstrap"
)

// A real Victoria single-node with native Basic auth over TLS. The drill
// proves the exact material bootstrap stamps into source credentials
// authenticates against the real backend, and stale material is rejected
// by the server itself. Orchestration (container, TLS, rotation) is external.
func TestSourceCredentialMaterialAgainstRealVictoria(t *testing.T) {
	endpoint := os.Getenv("OPS_VICTORIA_REAL_ENDPOINT")
	caPath := os.Getenv("OPS_VICTORIA_REAL_CA")
	username := os.Getenv("OPS_VICTORIA_REAL_USERNAME")
	password := os.Getenv("OPS_VICTORIA_REAL_PASSWORD")
	stalePassword := os.Getenv("OPS_VICTORIA_REAL_STALE_PASSWORD")
	if endpoint == "" || caPath == "" || username == "" || password == "" || stalePassword == "" {
		t.Skip("explicit real Victoria drill opt-in required")
	}
	if _, err := url.Parse(endpoint); err != nil || username == password || password == stalePassword {
		t.Fatal("drill inputs invalid")
	}
	raw, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		t.Fatal("drill CA invalid")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}, Timeout: 8 * time.Second}
	trust := bootstrap.VictoriaTrust{Username: username, Password: password}
	stale := bootstrap.VictoriaTrust{Username: username, Password: stalePassword}
	directory := t.TempDir()
	envelope := func(value bootstrap.VictoriaTrust, name string) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(value.ClientCredential("openbao://drill/sources/victoriametrics", 1)), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	request := func(file string) int {
		request, _ := http.NewRequest(http.MethodGet, endpoint+"/api/v1/query?query=up", nil)
		response, err := httpSourceTransport{client.Transport, file}.RoundTrip(request)
		if err != nil {
			t.Fatalf("real Victoria request failed: %v", err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	current := envelope(trust, "current-credential")
	if binding, err := readCredentialBinding(current); err != nil || binding.AuthRef != "openbao://drill/sources/victoriametrics" || binding.Revision != 1 {
		t.Fatalf("bootstrap envelope lost its binding: %+v %v", binding, err)
	}
	if status := request(current); status != 200 {
		t.Fatalf("current material rejected by real Victoria: %d", status)
	}
	if status := request(envelope(stale, "stale-credential")); status != 401 {
		t.Fatalf("stale material accepted by real Victoria: %d", status)
	}
	t.Log("real Victoria drill: v2 envelope material authenticated; stale material rejected by the real backend")
}
