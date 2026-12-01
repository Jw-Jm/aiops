package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ops-platform/internal/action"
)

func collectorTestToken(subject string) string {
	payload, _ := json.Marshal(map[string]any{"sub": subject, "exp": time.Now().Add(600 * time.Second).Unix()})
	return "eyJhbGciOiJFZERTQSJ9." + base64.RawURLEncoding.EncodeToString(payload) + ".fixture-signature-with-at-least-32-bytes"
}

func TestDedicatedCollectorCachesAndRenewsOnlyItsOwnShortLivedToken(t *testing.T) {
	worker := projectedTestToken(t, time.Now(), time.Now().Add(time.Hour))
	low := collectorTestToken("system:serviceaccount:ops:ops-collector")
	var calls atomic.Int64
	var reject atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/ops/serviceaccounts/ops-collector/token" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+worker {
			t.Error("issuer exceeded its fixed identity/route")
			w.WriteHeader(403)
			return
		}
		calls.Add(1)
		if reject.Load() {
			w.WriteHeader(503)
			return
		}
		var request struct {
			Spec struct {
				Seconds int `json:"expirationSeconds"`
			} `json:"spec"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Spec.Seconds != 600 {
			t.Error("token TTL changed")
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"token": low, "expirationTimestamp": time.Now().Add(600 * time.Second)}})
	}))
	defer server.Close()
	issuer := &action.KubernetesREST{Endpoint: server.URL, TokenFile: writeCredentialFile(t, worker), Client: server.Client()}
	credentials := newCollectorCredential(issuer, "ops")
	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			got, err := credentials.Token(context.Background())
			if err != nil || got != low {
				t.Error("collector token unavailable")
			}
		}()
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("parallel requests minted %d tokens", calls.Load())
	}
	clock := time.Now().Add(410 * time.Second)
	credentials.now = func() time.Time { return clock }
	if _, err := credentials.Token(context.Background()); err != nil || calls.Load() != 2 {
		t.Fatalf("automatic refresh failed: calls=%d error=%v", calls.Load(), err)
	}
	reject.Store(true)
	clock = clock.Add(300 * time.Second)
	if token, err := credentials.Token(context.Background()); err == nil || token != "" || strings.Contains(err.Error(), worker) || strings.Contains(err.Error(), low) {
		t.Fatal("failed renewal reused or disclosed a credential")
	}
}

func TestDedicatedCollectorNeverUsesWorkerCredentialForCollection(t *testing.T) {
	worker := projectedTestToken(t, time.Now(), time.Now().Add(time.Hour))
	low := collectorTestToken("system:serviceaccount:ops:ops-collector")
	var minted atomic.Int64
	var collections atomic.Int64
	var wrongSubject atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			if r.URL.Path != "/api/v1/namespaces/ops/serviceaccounts/ops-collector/token" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+worker {
				t.Error("unexpected issuer identity")
				w.WriteHeader(403)
				return
			}
			token := low
			if wrongSubject.Load() {
				token = worker
			}
			minted.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"token": token, "expirationTimestamp": time.Now().Add(600 * time.Second)}})
			return
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+low {
			t.Error("privileged Worker credential reached collection")
			w.WriteHeader(403)
			return
		}
		collections.Add(1)
		w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	config := SP04Cluster{ClusterUID: "owned-low-credential-" + t.Name(), Endpoint: server.URL, CAFile: ca, TokenFile: writeCredentialFile(t, worker), LeaseNamespace: "ops", DedicatedCollector: true}
	client, err := clusterClient(config)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	for range 2 {
		res, err := client.Do(context.Background(), "GET", "/api/v1/namespaces/ops/pods", nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	if minted.Load() != 1 || collections.Load() != 2 {
		t.Fatalf("issuance=%d collection=%d", minted.Load(), collections.Load())
	}
	wrongSubject.Store(true)
	another, err := clusterClient(config)
	if err != nil {
		t.Fatal(err)
	}
	defer another.CloseIdleConnections()
	if res, err := another.Do(context.Background(), "GET", "/api/v1/namespaces/ops/pods", nil); err == nil || res != nil || collections.Load() != 2 {
		t.Fatal("wrong-subject token was accepted or used as a fallback")
	}
}

func TestProjectedTokenRejectsStructurallyValidOversizeJWT(t *testing.T) {
	path := writeCredentialFile(t, "header.payload."+strings.Repeat("s", 33<<10))
	if _, err := readProjectedToken(path); err == nil {
		t.Fatal("oversize JWT accepted after the bounded file read")
	}
}

func TestCollectorRejectsPlaintextBeforeCredentialAccess(t *testing.T) {
	if _, err := clusterClient(SP04Cluster{Endpoint: "http://127.0.0.1", TokenFile: "must-not-read"}); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal("plaintext credential transport accepted")
	}
}

func TestCollectorRejectsJWTExpiryThatExceedsTokenRequestReceipt(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{"sub": "system:serviceaccount:ops:ops-collector", "exp": time.Now().Add(time.Hour).Unix()})
	long := "eyJhbGciOiJFZERTQSJ9." + base64.RawURLEncoding.EncodeToString(payload) + ".fixture-signature-with-at-least-32-bytes"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"token": long, "expirationTimestamp": time.Now().Add(600 * time.Second)}})
	}))
	defer server.Close()
	issuer := &action.KubernetesREST{Endpoint: server.URL, TokenFile: writeCredentialFile(t, "fixture-parent-token"), Client: server.Client()}
	credentials := newCollectorCredential(issuer, "ops")
	if token, err := credentials.Token(context.Background()); err == nil || token != "" {
		t.Fatal("JWT lifetime exceeded the bounded receipt")
	}
}
