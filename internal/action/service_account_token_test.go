package action

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServiceAccountTokenValidationAndPrivateResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.token")
	if err := os.WriteFile(path, []byte("fixture-parent-token"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		expiry  time.Time
		allowed bool
	}{{"bounded", time.Now().Add(600 * time.Second), true}, {"expired", time.Now().Add(-time.Second), false}, {"long lived", time.Now().Add(time.Hour), false}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"token": "fixture-low-token", "expirationTimestamp": tc.expiry}})
			}))
			defer srv.Close()
			client := &KubernetesREST{Endpoint: srv.URL, Client: srv.Client(), TokenFile: path}
			token, err := client.ServiceAccountToken(context.Background(), "ops", "ops-collector", 600)
			if (err == nil) != tc.allowed {
				t.Fatalf("expiry accepted=%v error=%v", tc.allowed, err)
			}
			raw, _ := json.Marshal(token)
			if strings.Contains(string(raw), "fixture-low-token") {
				t.Fatal("issued token serialized as a public receipt")
			}
		})
	}
	for _, bad := range []struct {
		ns, name string
		seconds  int
	}{{"../other", "ops-collector", 600}, {"ops", "../admin", 600}, {"ops", "ops-collector", 599}, {"ops", "ops-collector", 901}} {
		if _, err := (&KubernetesREST{}).ServiceAccountToken(context.Background(), bad.ns, bad.name, bad.seconds); err == nil {
			t.Fatal("invalid token request accepted")
		}
	}
}
