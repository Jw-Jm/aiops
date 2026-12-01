package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

var ErrReadOnlyQualification = errors.New("Kubernetes readonly qualification unavailable")

type PermissionScope struct {
	Namespaces     []string `json:"namespaces"`
	LeaseNamespace string   `json:"leaseNamespace"`
	LeaseNames     []string `json:"leaseNames"`
	ClusterWatch   bool     `json:"clusterWatch"`
}
type PermissionReport struct {
	State             string     `json:"state"`
	Reason            string     `json:"reason"`
	CheckedAt         time.Time  `json:"checkedAt"`
	ValidUntil        *time.Time `json:"validUntil"`
	NamespacesChecked int        `json:"namespacesChecked"`
	ResourceChecks    int        `json:"resourceChecks"`
}
type permissionRule struct {
	Groups    []string `json:"apiGroups"`
	Resources []string `json:"resources"`
	Names     []string `json:"resourceNames"`
	Verbs     []string `json:"verbs"`
}

// Reviews inspect effective server authorization without attempting a business
// mutation. Empty/incomplete/denied review replies never prove a readonly scope.
func (c *Client) CheckReadOnly(ctx context.Context, scope PermissionScope) PermissionReport {
	report := PermissionReport{State: "unknown", Reason: "review_unavailable", CheckedAt: time.Now().UTC()}
	reject := func(state, reason string) PermissionReport {
		report.State, report.Reason = state, reason
		return report
	}
	if len(scope.Namespaces) == 0 || len(scope.Namespaces) > 128 || len(scope.LeaseNames) > 128 {
		return reject("unknown", "invalid_scope")
	}
	seen := map[string]bool{}
	for _, ns := range scope.Namespaces {
		if len(validation.IsDNS1123Label(ns)) != 0 || seen[ns] {
			return reject("unknown", "invalid_scope")
		}
		seen[ns] = true
	}
	for _, name := range scope.LeaseNames {
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			return reject("unknown", "invalid_scope")
		}
	}
	if len(scope.LeaseNames) > 0 && len(validation.IsDNS1123Label(scope.LeaseNamespace)) != 0 {
		return reject("unknown", "invalid_scope")
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	namespaces := append([]string(nil), scope.Namespaces...)
	if len(scope.LeaseNames) > 0 && !seen[scope.LeaseNamespace] {
		namespaces = append(namespaces, scope.LeaseNamespace)
	}
	for _, ns := range namespaces {
		input := map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectRulesReview", "spec": map[string]string{"namespace": ns}}
		var out struct {
			Status *struct {
				Incomplete  bool             `json:"incomplete"`
				Error       string           `json:"evaluationError"`
				Rules       []permissionRule `json:"resourceRules"`
				NonResource []struct {
					Verbs []string `json:"verbs"`
				} `json:"nonResourceRules"`
			} `json:"status"`
		}
		reason := c.permissionReview(bounded, "selfsubjectrulesreviews", input, &out)
		if reason != "" {
			return reject("unknown", reason)
		}
		if out.Status == nil {
			return reject("unknown", "invalid_review")
		}
		if out.Status.Incomplete || out.Status.Error != "" {
			return reject("unknown", "review_incomplete")
		}
		for _, rule := range out.Status.Rules {
			if dangerousPermission(rule, ns, scope) {
				return reject("failed", "excess_permission")
			}
		}
		for _, rule := range out.Status.NonResource {
			for _, verb := range rule.Verbs {
				if verb != "get" && verb != "head" {
					return reject("failed", "excess_permission")
				}
			}
		}
		for _, gvr := range CoreRequiredGVRs() {
			if !seen[ns] || !gvr.Namespaced() {
				continue
			}
			for _, verb := range []string{"get", "list", "watch"} {
				allowed := false
				for _, rule := range out.Status.Rules {
					if matches(rule.Groups, gvr.Group) && matches(rule.Resources, gvr.Resource) && matches(rule.Verbs, verb) && len(rule.Names) == 0 {
						allowed = true
						break
					}
				}
				report.ResourceChecks++
				if !allowed {
					return reject("failed", "read_permission_missing")
				}
			}
		}
		report.NamespacesChecked++
	}
	// A namespaced rules review cannot distinguish a Role from a ClusterRole.
	// Check actual cluster-scoped reads separately, including cluster-watch mode.
	for _, gvr := range CoreRequiredGVRs() {
		verbs := []string{"get", "list", "watch"}
		if gvr.Namespaced() {
			if !scope.ClusterWatch {
				continue
			}
			verbs = []string{"list", "watch"}
		}
		for _, verb := range verbs {
			input := map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview", "spec": map[string]any{"resourceAttributes": map[string]string{"group": gvr.Group, "version": gvr.Version, "resource": gvr.Resource, "verb": verb}}}
			var out struct {
				Status *struct {
					Allowed bool   `json:"allowed"`
					Error   string `json:"evaluationError"`
				} `json:"status"`
			}
			reason := c.permissionReview(bounded, "selfsubjectaccessreviews", input, &out)
			if reason != "" {
				return reject("unknown", reason)
			}
			if out.Status == nil {
				return reject("unknown", "invalid_review")
			}
			if out.Status.Error != "" {
				return reject("unknown", "review_incomplete")
			}
			report.ResourceChecks++
			if !out.Status.Allowed {
				return reject("failed", "read_permission_missing")
			}
		}
	}
	report.State, report.Reason = "passed", "readonly_scope_verified"
	until := time.Now().UTC().Add(5 * time.Minute)
	report.ValidUntil = &until
	return report
}
func matches(values []string, want string) bool {
	return slices.Contains(values, want) || slices.Contains(values, "*")
}
func dangerousPermission(rule permissionRule, namespace string, scope PermissionScope) bool {
	if matches(rule.Groups, "") && (matches(rule.Resources, "secrets") || slices.Contains(rule.Resources, "secrets/*")) {
		return true
	}
	for _, verb := range rule.Verbs {
		if verb == "get" || verb == "list" || verb == "watch" {
			continue
		}
		review := verb == "create" && len(rule.Groups) == 1 && len(rule.Resources) > 0
		for _, resource := range rule.Resources {
			review = review && ((rule.Groups[0] == "authorization.k8s.io" && (resource == "selfsubjectaccessreviews" || resource == "selfsubjectrulesreviews")) || (rule.Groups[0] == "authentication.k8s.io" && resource == "selfsubjectreviews"))
		}
		if review {
			continue
		}
		lease := (verb == "update" || verb == "patch") && namespace == scope.LeaseNamespace && len(rule.Groups) == 1 && rule.Groups[0] == "coordination.k8s.io" && len(rule.Resources) == 1 && rule.Resources[0] == "leases" && len(rule.Names) > 0
		for _, name := range rule.Names {
			lease = lease && slices.Contains(scope.LeaseNames, name)
		}
		if !lease {
			return true
		}
	}
	return false
}
func (c *Client) permissionReview(ctx context.Context, kind string, input, output any) string {
	raw, err := json.Marshal(input)
	if err != nil {
		return "invalid_scope"
	}
	response, err := c.Do(ctx, "POST", "/apis/authorization.k8s.io/v1/"+kind, bytes.NewReader(raw))
	if err != nil {
		return "review_unavailable"
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return "authentication_failed"
	}
	if response.StatusCode == http.StatusForbidden {
		return "review_denied"
	}
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		return "review_unavailable"
	}
	raw, err = io.ReadAll(io.LimitReader(response.Body, (256<<10)+1))
	if err != nil || len(raw) > 256<<10 || json.Unmarshal(raw, output) != nil {
		return "invalid_review"
	}
	return ""
}
