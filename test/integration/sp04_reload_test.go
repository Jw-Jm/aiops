package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"ops-platform/internal/app"
	"ops-platform/internal/evidence"
	"ops-platform/internal/observability"
)

// Actual Worker listener and file watcher; no source is configured in this
// mechanism test, so this cannot claim live Kubernetes collection acceptance.
func TestSP04RuntimeConfigurationReload(t *testing.T) {
	fixtureCtx, db, pool, _ := sp05Database(t)
	defer pool.Close()
	var evidenceRows int
	if err := db.QueryRowContext(fixtureCtx, `SELECT count(*) FROM platform.evidence_metadata`).Scan(&evidenceRows); err != nil || evidenceRows != 0 {
		t.Fatalf("reload fixture requires empty evidence: %d %v", evidenceRows, err)
	}
	ctx, cancel := context.WithTimeout(fixtureCtx, 45*time.Second)
	defer cancel()
	runtime, err := observability.NewRuntime(ctx, "owned-sp04-reload")
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close(context.Background())
	worker, api := sp04RuntimeTLS(t, "owned-reload")
	path := sp04ConfigFile(t, worker)
	t.Setenv("SP04_RUNTIME_FILE", path)
	stop, err := app.StartSP04Worker(ctx, pool, &evidence.ArchiveService{Pool: pool}, runtime)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	roots := x509.NewCertPool()
	ca, err := os.ReadFile(api.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	roots.AppendCertsFromPEM(ca)
	cert, err := tls.LoadX509KeyPair(api.CertificateFile, api.PrivateKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: api.ServerName, Certificates: []tls.Certificate{cert}}, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	available := func() bool {
		response, err := client.Get(worker.OwnerEndpoint + "/internal/v1/audit:verify")
		if err != nil {
			return false
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		return response.StatusCode == http.StatusForbidden // Audit route still enforces its signed POST contract.
	}
	await := func(wantDegraded bool) {
		t.Helper()
		for {
			if available() && runtime.Metrics.BusinessDegraded() == wantDegraded {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("listener availability/degraded want=%t", wantDegraded)
			case <-time.After(40 * time.Millisecond):
			}
		}
	}
	publish := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(path+".next", raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".next", path); err != nil {
			t.Fatal(err)
		}
	}
	await(false)
	// Later env changes belong to other in-process API/Worker fixtures; this
	// instance keeps observing only the path captured at its own startup.
	t.Setenv("SP04_RUNTIME_FILE", sp04ConfigFile(t, api))
	publish([]byte(`{"Namespace":`))
	await(true)
	if !runtime.Metrics.BusinessDegraded() {
		t.Fatal("rejected runtime not degraded")
	}
	// A source edit may not redirect the service listener to a different socket.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	other := listener.Addr().String()
	listener.Close()
	changed := worker
	changed.ListenAddress = other
	changed.OwnerEndpoint = "https://" + other
	raw, _ := json.Marshal(changed)
	publish(raw)
	time.Sleep(5500 * time.Millisecond) // Observe one actual fixed-period reload, not a mocked timer.
	if !available() || !runtime.Metrics.BusinessDegraded() {
		t.Fatal("source-free control routes unavailable or rejected boundary cleared failure")
	}
	raw, _ = json.Marshal(worker)
	publish(raw)
	await(false)
	if runtime.Metrics.BusinessDegraded() {
		t.Fatal("valid repaired runtime stayed degraded")
	}
	stop()
	stop() // Joined, idempotent shutdown closes the recovered listener.
	if available() {
		t.Fatal("listener remained after stop")
	}
	t.Log("actual mTLS runtime: running -> invalid file disabled source work with control routes retained -> boundary change rejected -> repaired file restored -> joined shutdown")
}
