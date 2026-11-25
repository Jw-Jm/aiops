package licensegate

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestKubernetesIdentityNativeUIDAndTokenRotation(t *testing.T) {
	const uid = "11111111-1111-4111-8111-111111111111"
	token := "first"
	status := 200
	namespace := "kube-system"
	id := uid
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/kube-system" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected identity request")
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"metadata":{"name":%q,"uid":%q}}`, namespace, id)
	}))
	defer server.Close()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	s := KubernetesIdentity{Client: server.Client(), Endpoint: server.URL, TokenFile: p}
	got, err := s.ConfirmIdentity(t.Context())
	if err != nil || got != uid {
		t.Fatalf("%q %v", got, err)
	}
	token = "rotated"
	if err := os.WriteFile(p, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmIdentity(t.Context()); err != nil {
		t.Fatal(err)
	}
	namespace = "other"
	if _, err = s.ConfirmIdentity(t.Context()); err == nil {
		t.Fatal("foreign namespace accepted")
	}
	namespace = "kube-system"
	id = ""
	if _, err = s.ConfirmIdentity(t.Context()); err == nil {
		t.Fatal("empty UID accepted")
	}
	id = uid
	status = 403
	if _, err = s.ConfirmIdentity(t.Context()); err == nil {
		t.Fatal("denial accepted")
	}
}
