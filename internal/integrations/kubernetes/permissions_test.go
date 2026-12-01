package kubernetes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialProofExpiryAndUnavailableCredentialFailClosed(t *testing.T) {
	claims, _ := json.Marshal(map[string]int64{"exp": time.Now().Add(time.Hour).Unix()})
	token := "header." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture"
	client, _ := NewClient("https://fixture.invalid", http.DefaultClient, 20, 25)
	var unavailable bool
	client.SetBearerCredential(func(context.Context) (string, error) {
		if unavailable {
			return "", errors.New("fixture unavailable")
		}
		return token, nil
	})
	checks := 0
	client.RequireCredentialCheck(func(_ context.Context, _ *Client, id CredentialIdentity) (time.Time, error) {
		checks++
		if unavailable {
			if !id.ExpiresAt.IsZero() {
				t.Fatal("failed credential inherited expiry")
			}
			return time.Time{}, ErrReadOnlyQualification
		}
		if checks > 1 {
			return time.Time{}, ErrReadOnlyQualification
		}
		return time.Now().Add(20 * time.Millisecond), nil
	})
	if err := client.CheckCredential(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := client.CheckCredential(context.Background()); err != nil || checks != 1 {
		t.Fatal("valid proof was not cached")
	}
	time.Sleep(25 * time.Millisecond)
	if err := client.CheckCredential(context.Background()); err == nil || checks != 2 {
		t.Fatal("expired proof authorized collection")
	}
	unavailable = true
	if err := client.CheckCredential(context.Background()); err == nil || checks != 3 {
		t.Fatal("unavailable credential did not record a failed check")
	}
}

func permissionFixtureRules() []permissionRule {
	rules := []permissionRule{}
	for _, gvr := range CoreRequiredGVRs() {
		if gvr.Namespaced() {
			rules = append(rules, permissionRule{Groups: []string{gvr.Group}, Resources: []string{gvr.Resource}, Verbs: []string{"get", "list", "watch"}})
		}
	}
	return append(rules, permissionRule{Groups: []string{"coordination.k8s.io"}, Resources: []string{"leases"}, Names: []string{"owned-graph"}, Verbs: []string{"get", "update", "patch"}}, permissionRule{Groups: []string{"authorization.k8s.io"}, Resources: []string{"selfsubjectaccessreviews", "selfsubjectrulesreviews"}, Verbs: []string{"create"}})
}
func TestReadOnlyPermissionChecksSeparateDeniedIncompleteAndExcess(t *testing.T) {
	for _, tc := range []struct {
		name, want, reason        string
		modify                    func(*[]permissionRule)
		incomplete, clusterDenied bool
		status                    int
	}{
		{name: "complete", want: "passed", reason: "readonly_scope_verified"},
		{name: "write privilege", want: "failed", reason: "excess_permission", modify: func(r *[]permissionRule) {
			*r = append(*r, permissionRule{Groups: []string{"batch"}, Resources: []string{"jobs"}, Verbs: []string{"create"}})
		}},
		{name: "Secret read", want: "failed", reason: "excess_permission", modify: func(r *[]permissionRule) {
			*r = append(*r, permissionRule{Groups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get"}})
		}},
		{name: "wildcard read", want: "failed", reason: "excess_permission", modify: func(r *[]permissionRule) {
			*r = append(*r, permissionRule{Groups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"get"}})
		}},
		{name: "unknown lease", want: "failed", reason: "excess_permission", modify: func(r *[]permissionRule) { (*r)[len(*r)-2].Names = []string{"another-controller"} }},
		{name: "missing read", want: "failed", reason: "read_permission_missing", modify: func(r *[]permissionRule) { (*r)[0].Verbs = []string{"get"} }},
		{name: "incomplete", want: "unknown", reason: "review_incomplete", incomplete: true},
		{name: "unauthenticated", want: "unknown", reason: "authentication_failed", status: 401},
		{name: "review forbidden", want: "unknown", reason: "review_denied", status: 403},
		{name: "cluster read denied", want: "failed", reason: "read_permission_missing", clusterDenied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules := permissionFixtureRules()
			if tc.modify != nil {
				tc.modify(&rules)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" {
					t.Error("permission proof attempted business operation")
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
					return
				}
				var request struct {
					Kind string `json:"kind"`
				}
				json.NewDecoder(r.Body).Decode(&request)
				if request.Kind == "SelfSubjectRulesReview" {
					json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"resourceRules": rules, "incomplete": tc.incomplete}})
				} else {
					json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"allowed": !tc.clusterDenied}})
				}
			}))
			defer server.Close()
			client, _ := NewClient(server.URL, server.Client(), 20, 25)
			got := client.CheckReadOnly(context.Background(), PermissionScope{Namespaces: []string{"apps"}, LeaseNamespace: "apps", LeaseNames: []string{"owned-graph"}})
			if got.State != tc.want || got.Reason != tc.reason {
				t.Fatalf("proof=%+v", got)
			}
			if (got.ValidUntil != nil) != (tc.want == "passed") {
				t.Fatal("failed check obtained a validity window")
			}
		})
	}
}

func guardTestJWT(label string) string {
	body, _ := json.Marshal(map[string]any{"sub": label, "exp": time.Now().Add(time.Hour).Unix()})
	return "header." + base64.RawURLEncoding.EncodeToString(body) + ".signature"
}
func TestCredentialProofPinsRequestsAndRejectsNewUnqualifiedToken(t *testing.T) {
	first, second := guardTestJWT("first"), guardTestJWT("second")
	var current atomic.Value
	current.Store(first)
	seen := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		io.WriteString(w, "{}")
	}))
	defer server.Close()
	client, _ := NewClient(server.URL, server.Client(), 20, 25)
	client.SetBearerCredential(func(context.Context) (string, error) { return current.Load().(string), nil })
	checks := 0
	client.RequireCredentialCheck(func(ctx context.Context, pinned *Client, identity CredentialIdentity) (time.Time, error) {
		checks++
		if checks == 2 {
			return time.Time{}, ErrReadOnlyQualification
		}
		for i := 0; i < 2; i++ {
			res, err := pinned.Do(ctx, "GET", "/proof", nil)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			current.Store(second)
		}
		return time.Now().Add(time.Minute), nil
	})
	res, err := client.Do(context.Background(), "GET", "/collection", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(seen) != 3 {
		t.Fatal("proof/collection missing")
	}
	for _, header := range seen {
		if header != "Bearer "+first {
			t.Fatal("credential changed inside one proof")
		}
	}
	if res, err = client.Do(context.Background(), "GET", "/collection", nil); err == nil || res != nil {
		t.Fatal("unqualified rotated token was used")
	}
	if res, err = client.Do(context.Background(), "GET", "/collection", nil); err == nil || res != nil || checks != 2 {
		t.Fatal("failed credential retried without the bounded cooldown")
	}
}
