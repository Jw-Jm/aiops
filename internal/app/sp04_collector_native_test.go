package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/integrations/kubernetes"
)

// Real Kubernetes RBAC/TokenRequest with owned identities and explicit core
// read grants. No application installation, Pod or business mutation.
func TestDedicatedCollectorActualKubernetesRBAC(t *testing.T) {
	if os.Getenv("OPS_COLLECTOR_NATIVE_RBAC") != "1" {
		t.Skip("explicit owned native RBAC opt-in required")
	}
	target, expected := os.Getenv("OPS_COLLECTOR_NATIVE_CONTEXT"), os.Getenv("OPS_COLLECTOR_NATIVE_CLUSTER_UID")
	output := os.Getenv("OPS_COLLECTOR_NATIVE_EVIDENCE")
	if target == "" || expected == "" || output == "" {
		t.Fatal("native target identity/evidence path required")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("a fresh native evidence path is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := func(input []byte, args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "kubectl", append([]string{"--context", target}, args...)...)
		c.Stdin = bytes.NewReader(input)
		return c.Output()
	}
	clusterUID, err := command(nil, "get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}")
	if err != nil || string(clusterUID) != expected {
		t.Fatal("native cluster identity changed; no mutation authorized")
	}
	mainBefore, err := command(nil, "get", "namespace", "ops-system", "-o", "jsonpath={.metadata.uid}")
	if err != nil {
		t.Fatal("main namespace identity unavailable")
	}
	endpoint, err := command(nil, "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")
	if err != nil {
		t.Fatal("Kubernetes endpoint unavailable")
	}
	caData, err := command(nil, "config", "view", "--minify", "--raw", "-o", "jsonpath={.clusters[0].cluster.certificate-authority-data}")
	if err != nil {
		t.Fatal("Kubernetes public CA unavailable")
	}
	caRaw, err := base64.StdEncoding.DecodeString(string(caData))
	if err != nil || len(caRaw) == 0 {
		t.Fatal("embedded public CA required for owned gate")
	}
	owner := uuid.NewString()
	namespace := "ops-collector-check-" + owner[:8]
	prior, err := command(nil, "get", "namespace", namespace, "--ignore-not-found", "-o", "name")
	if err != nil || len(prior) != 0 {
		t.Fatal("owned namespace is not absent")
	}
	labels := map[string]string{"ops.platform.io/test-owner": owner}
	manifest, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": namespace, "labels": labels}})
	raw, err := command(manifest, "create", "-f", "-", "-o", "json")
	if err != nil {
		t.Fatal("owned namespace creation failed")
	}
	var created struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
	}
	if json.Unmarshal(raw, &created) != nil || created.Metadata.UID == "" {
		t.Fatal("owned namespace identity missing")
	}
	report := map[string]any{"kind": "actual-kubernetes-collector-rbac", "status": "failed", "clusterUID": expected, "namespace": namespace, "namespaceUID": created.Metadata.UID, "owner": owner, "applicationDeployment": false, "podsCreated": false, "persistentTokenSecret": false, "privateCredentialsPrinted": false}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 60*time.Second)
		defer done()
		run := func(args ...string) ([]byte, error) {
			return exec.CommandContext(cleanupCtx, "kubectl", append([]string{"--context", target}, args...)...).Output()
		}
		current, e := run("get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}")
		if e != nil || string(current) != expected {
			report["cleanup"] = "blocked_cluster_identity_changed"
			t.Error("cleanup cluster identity changed")
		} else {
			data, e := run("get", "namespace", namespace, "-o", "json")
			var live struct {
				Metadata struct {
					UID    string            `json:"uid"`
					Labels map[string]string `json:"labels"`
				} `json:"metadata"`
			}
			if e != nil || json.Unmarshal(data, &live) != nil || live.Metadata.UID != created.Metadata.UID || live.Metadata.Labels["ops.platform.io/test-owner"] != owner {
				report["cleanup"] = "blocked_owner_identity_changed"
				t.Error("cleanup ownership proof changed")
			} else {
				_, e = run("delete", "namespace", namespace, "--wait=true", "--timeout=45s")
				absent, queryErr := run("get", "namespace", namespace, "--ignore-not-found", "-o", "name")
				if e != nil || queryErr != nil || len(absent) != 0 {
					report["cleanup"] = "failed"
					t.Error("owned namespace cleanup failed")
				} else {
					report["cleanup"] = "verified_absent"
				}
			}
		}
		mainAfter, e := run("get", "namespace", "ops-system", "-o", "jsonpath={.metadata.uid}")
		report["mainNamespaceIdentityUnchanged"] = e == nil && string(mainAfter) == string(mainBefore)
		if e != nil || string(mainAfter) != string(mainBefore) {
			t.Error("main namespace identity changed")
		}
		if t.Failed() {
			report["status"] = "failed"
		}
		encoded, _ := json.MarshalIndent(report, "", "  ")
		if e := os.WriteFile(output, append(encoded, '\n'), 0600); e != nil {
			t.Error("public evidence write failed")
		}
	})
	objects := []any{}
	meta := func(name string) map[string]any {
		return map[string]any{"name": name, "namespace": namespace, "labels": labels}
	}
	for _, name := range []string{"ops-worker", "ops-collector"} {
		objects = append(objects, map[string]any{"apiVersion": "v1", "kind": "ServiceAccount", "metadata": meta(name), "automountServiceAccountToken": false})
	}
	roles := map[string][]any{
		"collector": {map[string]any{"apiGroups": []string{""}, "resources": []string{"pods"}, "verbs": []string{"get", "list", "watch"}}},
		"worker":    {map[string]any{"apiGroups": []string{""}, "resources": []string{"serviceaccounts/token"}, "resourceNames": []string{"ops-collector"}, "verbs": []string{"create"}}, map[string]any{"apiGroups": []string{"batch"}, "resources": []string{"jobs"}, "verbs": []string{"create", "get", "delete"}}},
	}
	for name, rules := range roles {
		objects = append(objects, map[string]any{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "Role", "metadata": meta(name), "rules": rules}, map[string]any{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "RoleBinding", "metadata": meta(name), "roleRef": map[string]string{"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": name}, "subjects": []any{map[string]string{"kind": "ServiceAccount", "name": "ops-" + name, "namespace": namespace}}})
	}
	payload, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "items": objects})
	if _, err = command(payload, "create", "-f", "-"); err != nil {
		t.Fatal("owned RBAC creation failed")
	}
	parent, err := command(nil, "-n", namespace, "create", "token", "ops-worker", "--duration=10m")
	if err != nil {
		t.Fatal("owned Worker fixture token issuance failed")
	}
	defer clear(parent)
	directory := t.TempDir()
	ca, token := filepath.Join(directory, "ca.pem"), filepath.Join(directory, "worker.token")
	if err = os.WriteFile(ca, caRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(token, bytes.TrimSpace(parent), 0600); err != nil {
		t.Fatal(err)
	}
	if block, _ := pem.Decode(caRaw); block == nil {
		t.Fatal("native CA is not PEM")
	}
	config := SP04Cluster{ClusterUID: expected, Endpoint: string(endpoint), CAFile: ca, TokenFile: token, LeaseNamespace: namespace, DedicatedCollector: true}
	low, err := clusterClient(config)
	if err != nil {
		t.Fatal(err)
	}
	defer low.CloseIdleConnections()
	highConfig := config
	highConfig.DedicatedCollector = false
	high, err := clusterClient(highConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer high.CloseIdleConnections()
	scope := kubernetes.PermissionScope{Namespaces: []string{namespace}}
	for _, check := range []struct {
		client       *kubernetes.Client
		name, reason string
	}{{high, "worker", "excess_permission"}, {low, "pods-only-collector", "read_permission_missing"}} {
		proof := check.client.CheckReadOnly(ctx, scope)
		report[check.name+"ReadOnlyAdmission"] = proof
		if proof.State != "failed" || proof.Reason != check.reason || proof.ValidUntil != nil {
			t.Fatalf("native %s admission did not reject scope: %+v", check.name, proof)
		}
	}
	pods := "/api/v1/namespaces/" + namespace + "/pods"
	res, err := high.Do(ctx, "GET", pods, nil)
	if err != nil {
		t.Fatal("native Worker request unavailable")
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("Worker directly read collection data: %d", res.StatusCode)
	}
	// RBAC propagation is asynchronous; only a short, bounded retry of the
	// expected collection GET is permitted. No alternate identity fallback.
	for {
		res, err = low.Do(ctx, "GET", pods, nil)
		if err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if res.StatusCode == 200 {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("collector RBAC did not become usable")
		case <-time.After(100 * time.Millisecond):
		}
	}
	review := func(client interface {
		Do(context.Context, string, string, io.Reader) (*http.Response, error)
	}, group, resource, verb, subresource, name string) bool {
		body, _ := json.Marshal(map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview", "spec": map[string]any{"resourceAttributes": map[string]string{"namespace": namespace, "group": group, "resource": resource, "verb": verb, "subresource": subresource, "name": name}}})
		response, err := client.Do(ctx, "POST", "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", bytes.NewReader(body))
		if err != nil {
			t.Fatal("native permission review unavailable")
		}
		defer response.Body.Close()
		var out struct {
			Status struct {
				Allowed bool `json:"allowed"`
			} `json:"status"`
		}
		if response.StatusCode != 201 || json.NewDecoder(response.Body).Decode(&out) != nil {
			t.Fatal("native permission review rejected")
		}
		return out.Status.Allowed
	}
	if !review(high, "batch", "jobs", "create", "", "") {
		t.Fatal("Worker control permission fixture missing")
	}
	for _, target := range [][3]string{{"batch", "jobs", "create"}, {"", "pods", "delete"}, {"", "secrets", "get"}, {"rbac.authorization.k8s.io", "roles", "create"}} {
		if review(low, target[0], target[1], target[2], "", "") {
			t.Fatal("collector has business write or secret permission")
		}
	}
	if !review(high, "", "serviceaccounts", "create", "token", "ops-collector") || review(high, "", "serviceaccounts", "create", "token", "ops-worker") || review(low, "", "serviceaccounts", "create", "token", "ops-worker") {
		t.Fatal("token minting identity boundary is not fixed to the collector")
	}
	for _, kind := range []string{"pods", "secrets"} {
		objects, err := command(nil, "-n", namespace, "get", kind, "-o", "name")
		if err != nil || len(objects) != 0 {
			t.Fatalf("unexpected %s in owned credential-only namespace", kind)
		}
	}
	// The earlier pods-only identity must fail admission. Qualify all core kinds
	// with explicit owned read grants, then revoke the namespace grant.
	namespacedRules, clusterRules := []any{}, []any{}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		rule := map[string]any{"apiGroups": []string{gvr.Group}, "resources": []string{gvr.Resource}, "verbs": []string{"get", "list", "watch"}}
		if gvr.Namespaced() {
			namespacedRules = append(namespacedRules, rule)
		} else {
			clusterRules = append(clusterRules, rule)
		}
	}
	globalName := namespace + "-core"
	ownedGlobals := map[string]string{}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		run := func(args ...string) ([]byte, error) {
			return exec.CommandContext(cleanupCtx, "kubectl", append([]string{"--context", target}, args...)...).Output()
		}
		uid, err := run("get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}")
		if err != nil || string(uid) != expected {
			t.Error("global RBAC cleanup cluster changed")
			return
		}
		for _, kind := range []string{"clusterrolebinding", "clusterrole"} {
			data, err := run("get", kind, globalName, "--ignore-not-found", "-o", "json")
			if err == nil && len(data) == 0 {
				continue
			}
			var live struct {
				Metadata struct {
					UID    string            `json:"uid"`
					Labels map[string]string `json:"labels"`
				} `json:"metadata"`
			}
			if err != nil || json.Unmarshal(data, &live) != nil || live.Metadata.Labels["ops.platform.io/test-owner"] != owner || (ownedGlobals[kind] != "" && live.Metadata.UID != ownedGlobals[kind]) {
				t.Error("global RBAC cleanup owner changed")
				continue
			}
			if _, err = run("delete", kind, globalName, "--wait=true", "--timeout=15s"); err != nil {
				t.Error("global RBAC cleanup failed")
				continue
			}
			absent, err := run("get", kind, globalName, "--ignore-not-found", "-o", "name")
			if err != nil || len(absent) != 0 {
				t.Error("global RBAC not absent")
				continue
			}
			report[kind+"Cleanup"] = "verified_absent"
		}
	})
	for _, item := range []struct {
		kind, resource string
		object         map[string]any
	}{
		{"ClusterRole", "clusterrole", map[string]any{"rules": clusterRules}},
		{"ClusterRoleBinding", "clusterrolebinding", map[string]any{"roleRef": map[string]string{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": globalName}, "subjects": []any{map[string]string{"kind": "ServiceAccount", "name": "ops-collector", "namespace": namespace}}}},
	} {
		prior, err := command(nil, "get", item.resource, globalName, "--ignore-not-found", "-o", "name")
		if err != nil || len(prior) != 0 {
			t.Fatal("global RBAC name is not absent")
		}
		item.object["apiVersion"] = "rbac.authorization.k8s.io/v1"
		item.object["kind"] = item.kind
		item.object["metadata"] = map[string]any{"name": globalName, "labels": labels}
		body, _ := json.Marshal(item.object)
		data, err := command(body, "create", "-f", "-", "-o", "json")
		var live struct {
			Metadata struct {
				UID string `json:"uid"`
			} `json:"metadata"`
		}
		if err != nil || json.Unmarshal(data, &live) != nil || live.Metadata.UID == "" {
			t.Fatal("owned core global read grant creation failed")
		}
		ownedGlobals[item.resource] = live.Metadata.UID
	}
	coreObjects := []any{
		map[string]any{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "Role", "metadata": meta("collector-core"), "rules": namespacedRules},
		map[string]any{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "RoleBinding", "metadata": meta("collector-core"), "roleRef": map[string]string{"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": "collector-core"}, "subjects": []any{map[string]string{"kind": "ServiceAccount", "name": "ops-collector", "namespace": namespace}}},
	}
	body, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "items": coreObjects})
	if _, err = command(body, "create", "-f", "-"); err != nil {
		t.Fatal("owned namespace core reads creation failed")
	}
	awaitPermission := func(want, reason string) kubernetes.PermissionReport {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			proof := low.CheckReadOnly(ctx, scope)
			if proof.State == want && proof.Reason == reason {
				return proof
			}
			if time.Now().After(deadline) || ctx.Err() != nil {
				t.Fatalf("native core admission want %s/%s got %+v", want, reason, proof)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	report["fullCoreReadOnlyAdmission"] = awaitPermission("passed", "readonly_scope_verified")
	if _, err = command(nil, "-n", namespace, "delete", "rolebinding", "collector-core", "--wait=true"); err != nil {
		t.Fatal("owned namespace read grant revocation failed")
	}
	report["revokedCoreReadOnlyAdmission"] = awaitPermission("failed", "read_permission_missing")
	report["globalReadOnlyRolesCreated"] = true
	guarded, err := clusterClient(config)
	if err != nil {
		t.Fatal(err)
	}
	defer guarded.CloseIdleConnections()
	if err = guarded.RequireCredentialCheck(func(checkCtx context.Context, pinned *kubernetes.Client, _ kubernetes.CredentialIdentity) (time.Time, error) {
		proof := pinned.CheckReadOnly(checkCtx, scope)
		if proof.State != "passed" || proof.ValidUntil == nil {
			return time.Time{}, kubernetes.ErrReadOnlyQualification
		}
		return *proof.ValidUntil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if response, err := guarded.Do(ctx, "GET", pods, nil); err == nil {
		response.Body.Close()
		t.Fatal("revoked core grant still allowed collection through admission gate")
	}
	report["revokedGateDeniedCollection"] = true
	report["checks"] = []string{"Worker has job-control permission but cannot read collection pods", "collector successfully lists pods through the actual Kubernetes API", "collector cannot create jobs, delete pods, read secrets or create roles in the owned namespace", "lower token issued by fixed-name TokenRequest using Worker credential", "no Pod or persistent token Secret created (verified empty namespace inventories)", "Worker can mint only the fixed collector identity; collector cannot mint Worker tokens"}
	report["status"] = "passed"
	t.Log("real Kubernetes TokenRequest/RBAC: separate collector reads data; privileged Worker credential excluded; business writes and Secret reads denied")
}
