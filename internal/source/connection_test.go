package source

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/egress"
	"testing"
)

func TestConnectionInputRejectsUnsupportedOrAmbiguousCredentials(t *testing.T) {
	valid := ConnectionInput{ExpectedRevision: 1, Endpoint: "https://source.example", Mode: "basic", Username: "reader", Password: "external-password"}
	if err := valid.Validate("victoriametrics"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*ConnectionInput){func(v *ConnectionInput) { v.Endpoint = "http://source.example" }, func(v *ConnectionInput) { v.Endpoint = "https://user:password@source.example" }, func(v *ConnectionInput) { v.Endpoint = "https://source.example?password=x" }, func(v *ConnectionInput) { v.Mode = "unknown" }, func(v *ConnectionInput) { v.Token = "unexpected" }, func(v *ConnectionInput) { v.LeaseName = "unrelated" }, func(v *ConnectionInput) { v.CAPEM = "invalid" }, func(v *ConnectionInput) { v.ExpectedRevision = 0 }} {
		input := valid
		change(&input)
		if err := input.Validate("victoriametrics"); err == nil {
			t.Fatal("invalid connection accepted")
		}
	}
	if err := valid.Validate("smart"); err == nil {
		t.Fatal("unimplemented dynamic collector accepted")
	}
	if err := valid.Validate("kubernetes"); err == nil {
		t.Fatal("Kubernetes accepted Basic instead of scoped JWT")
	}
}

func TestConnectionProbeDoesNotFollowRedirectOrBypassEgress(t *testing.T) {
	calls := 0
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/redirect/api/v1/query":
			w.Header().Set("Location", "/unapproved")
			w.WriteHeader(302)
		case "/denied/api/v1/query":
			w.WriteHeader(403)
		case "/missing/api/v1/query":
			w.WriteHeader(404)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"metadata":{"uid":"actual-cluster"}}`))
		}
	}))
	defer backend.Close()
	allowed, _ := egress.AllowedCIDRs("127.0.0.1/32")
	service := ConnectionService{Allowed: allowed}
	in := ConnectionInput{Endpoint: backend.URL, Mode: "bearer", Token: "fixture-token", CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw}))}
	registration := SourceRegistration{SourceType: "kubernetes", ClusterUID: "actual-cluster"}
	if err := service.Probe(context.Background(), in, registration); err != nil {
		t.Fatal(err)
	}
	registration.ClusterUID = "another-cluster"
	if err := service.Probe(context.Background(), in, registration); !errors.Is(err, ErrClusterMismatch) {
		t.Fatal("cluster mismatch accepted", err)
	}
	registration.SourceType = "victoriametrics"
	in.Endpoint = backend.URL + "/redirect"
	before := calls
	if err := service.Probe(context.Background(), in, registration); err == nil || calls != before+1 {
		t.Fatal("redirect followed or accepted", err)
	}
	in.Endpoint = backend.URL + "/denied"
	if err := service.Probe(context.Background(), in, registration); !errors.Is(err, ErrConnectionDenied) {
		t.Fatal("denial classification", err)
	}
	in.Endpoint = backend.URL + "/missing"
	if err := service.Probe(context.Background(), in, registration); !errors.Is(err, ErrEndpointMissing) {
		t.Fatal("404 classification", err)
	}
	before = calls
	service.AllowedPort = func(string) bool { return false }
	if err := service.Probe(context.Background(), in, registration); !errors.Is(err, egress.ErrDenied) || calls != before {
		t.Fatal("egress port bypass", err)
	}
	service.AllowedPort = nil
	service.Allowed = func(string) bool { return false }
	if err := service.Probe(context.Background(), in, registration); !errors.Is(err, egress.ErrDenied) || calls != before {
		t.Fatal("egress IP bypass", err)
	}
}
