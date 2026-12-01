package app

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/source"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCredential(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCredentialEnvelopeVersionsDeclareBindingOnlyInV2(t *testing.T) {
	password := "binding-fixture-password-0123456789"
	for _, tc := range []struct {
		name    string
		content string
		bound   bool
		authRef string
		invalid bool
	}{
		{"v1 legacy", `{"schemaVersion":"ops-source-http-credentials/v1","mode":"basic","username":"u","password":"` + password + `"}`, false, "", false},
		{"v2 bound", `{"schemaVersion":"ops-source-http-credentials/v2","mode":"basic","username":"u","password":"` + password + `","authRef":"openbao://kv/sources/vm","credentialRevision":3}`, true, "openbao://kv/sources/vm", false},
		{"v2 missing reference", `{"schemaVersion":"ops-source-http-credentials/v2","mode":"basic","username":"u","password":"` + password + `","credentialRevision":3}`, false, "", true},
		{"v2 zero revision", `{"schemaVersion":"ops-source-http-credentials/v2","mode":"basic","username":"u","password":"` + password + `","authRef":"openbao://kv/sources/vm","credentialRevision":0}`, false, "", true},
		{"v2 foreign reference scheme", `{"schemaVersion":"ops-source-http-credentials/v2","mode":"basic","username":"u","password":"` + password + `","authRef":"https://kv/sources/vm","credentialRevision":3}`, false, "", true},
		{"unknown version", `{"schemaVersion":"ops-source-http-credentials/v3","mode":"basic","username":"u","password":"` + password + `"}`, false, "", true},
		{"bearer", password, false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binding, err := readCredentialBinding(writeCredential(t, tc.content))
			if tc.invalid {
				if err == nil {
					t.Fatal("invalid credential envelope accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if binding.Digest == "" || !strings.HasPrefix(binding.Digest, "sha256:") {
				t.Fatal("binding digest missing")
			}
			if tc.bound != (binding.AuthRef != "" && binding.Revision > 0) {
				t.Fatalf("unexpected binding declaration: %+v", binding)
			}
			if tc.bound && (binding.AuthRef != tc.authRef || binding.SchemaVersion != "ops-source-http-credentials/v2") {
				t.Fatalf("binding mismatch: %+v", binding)
			}
		})
	}
}

func TestCredentialBindingReportsUnreadableFileWithStableDigest(t *testing.T) {
	binding, err := readCredentialBinding(filepath.Join(t.TempDir(), "absent"))
	if err == nil {
		t.Fatal("absent credential reported as readable")
	}
	if binding.Digest != "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("unreadable credential digest must stay the empty digest, got %s", binding.Digest)
	}
}

func TestHTTPSourceTransportAuthenticatesBothEnvelopeVersions(t *testing.T) {
	password := "binding-fixture-password-0123456789"
	for _, version := range []string{"v1", "v2"} {
		content := `{"schemaVersion":"ops-source-http-credentials/` + version + `","mode":"basic","username":"vm-user","password":"` + password + `"`
		if version == "v2" {
			content += `,"authRef":"openbao://kv/sources/vm","credentialRevision":2`
		}
		content += `}`
		var authorized string
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authorized = r.Header.Get("Authorization")
			w.WriteHeader(200)
		}))
		defer server.Close()
		request, _ := http.NewRequest(http.MethodGet, server.URL, nil)
		response, err := httpSourceTransport{server.Client().Transport, writeCredential(t, content)}.RoundTrip(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if !strings.HasPrefix(authorized, "Basic ") {
			t.Fatalf("%s envelope did not authenticate: %q", version, authorized)
		}
	}
}

func TestManagedCredentialDigestContainsPrivateRandomBinding(t *testing.T) {
	first := ""
	for i := 0; i < 2; i++ {
		nonce := make([]byte, 32)
		if _, err := rand.Read(nonce); err != nil {
			t.Fatal(err)
		}
		value := source.ConnectionMaterial{BindingNonce: base64.RawStdEncoding.EncodeToString(nonce), Input: source.ConnectionInput{Mode: "basic", Username: "reader", Password: "x"}}
		raw, err := managedHTTPMaterial(source.SourceRegistration{AuthRef: "openbao://source/weak-external", CredentialRevision: 2}, value)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := decodeSourceCredential(raw)
		if err != nil || decoded.BindingNonce != value.BindingNonce {
			t.Fatal("managed serializer omitted private nonce", err)
		}
		binding, err := readCredentialBinding(writeCredential(t, string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = binding.Digest
		} else if binding.Digest == first || binding.Digest[:15] == first[:15] {
			t.Fatal("identical weak credentials exposed predictable public fingerprint")
		}
	}
	if _, err := decodeSourceCredential([]byte(`{"schemaVersion":"ops-source-http-credentials/v2","authRef":"openbao://x","credentialRevision":1,"bindingNonce":"invalid"}`)); err == nil {
		t.Fatal("invalid private nonce accepted")
	}
}
