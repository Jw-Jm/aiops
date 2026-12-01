package integration

import (
	"encoding/json"
	"net/http"
	"ops-platform/internal/integrations/kubernetes"
)

// An explicit authorization protocol fixture, not real Kubernetes RBAC proof.
func sp04PermissionProtocolReply(w http.ResponseWriter, r *http.Request, leaseNamespace, lease string) bool {
	if r.URL.Path != "/apis/authorization.k8s.io/v1/selfsubjectrulesreviews" && r.URL.Path != "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
		return false
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return true
	}
	if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
		json.NewEncoder(w).Encode(map[string]any{"status": map[string]bool{"allowed": true}})
		return true
	}
	var input struct {
		Spec struct {
			Namespace string `json:"namespace"`
		} `json:"spec"`
	}
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		w.WriteHeader(400)
		return true
	}
	rules := []any{}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		rules = append(rules, map[string]any{"apiGroups": []string{gvr.Group}, "resources": []string{gvr.Resource}, "verbs": []string{"get", "list", "watch"}})
	}
	if input.Spec.Namespace == leaseNamespace {
		rules = append(rules, map[string]any{"apiGroups": []string{"coordination.k8s.io"}, "resources": []string{"leases"}, "resourceNames": []string{lease}, "verbs": []string{"get", "update", "patch"}})
	}
	json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"resourceRules": rules, "incomplete": false}})
	return true
}
