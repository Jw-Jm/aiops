package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Only metadata catalog responses are fixtures. Ownership, identity, authorization,
// mutation, idempotency and incident reads use the actual Foundation and test PG.
func runBusinessServiceBrowser(t *testing.T, foundation http.Handler, session mfaSession, config map[string]any, output string, driver ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", foundation)
	mux.HandleFunc("/runtime-config.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"auth":{"mode":"native"}}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Join(root, "web", "dist", filepath.Clean("/"+r.URL.Path))
		if stat, e := os.Stat(name); e == nil && !stat.IsDir() {
			http.ServeFile(w, r, name)
			return
		}
		http.ServeFile(w, r, filepath.Join(root, "web", "dist", "index.html"))
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	config["origin"] = server.URL
	config["cookieName"] = session.cookie.Name
	config["cookieValue"] = session.cookie.Value
	config["output"] = output
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "browser.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	script := "business-service-browser.mjs"
	if len(driver) > 0 {
		script = driver[0]
	}
	cmd := exec.Command("node", filepath.Join(root, "web", "tests", "v12", script), path)
	cmd.Dir = root
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("ownership browser: %v %s", e, out)
	}
}
