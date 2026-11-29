package graph

import (
	"errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"ops-platform/internal/resource"
	"slices"
	"strings"
	"unicode/utf8"
)

func QueryDigest(q Query) string {
	q.ExpectedOwnerEpoch = 0
	q.CursorRevision = nil
	q.AfterCanonicalID = ""
	return ScopeDigest(q)
}
func validateList(q Query) error {
	if q.QueryKind != "list" {
		return nil
	}
	// An explicit out-of-grant selector is forbidden, not an empty count.
	if q.Namespace != "" && !q.Scope.ClusterScoped && (q.Namespace == "__cluster__" || !slices.Contains(q.Scope.Namespaces, q.Namespace)) {
		return ErrScope
	}
	if !slices.Contains([]string{"", "canonicalId", "name", "kind", "namespace", "health", "updatedAt"}, q.Sort) || !slices.Contains([]string{"", "asc", "desc"}, q.Order) || !slices.Contains([]string{"", "normal", "abnormal", "unknown", "degraded"}, q.Health) {
		return errors.New("INVALID_ARGUMENT")
	}
	if !slices.Contains([]string{"", "hardware", "kubernetes", "network", "storage"}, q.Domain) {
		return errors.New("INVALID_ARGUMENT")
	}
	if !utf8.ValidString(q.Search) || utf8.RuneCountInString(q.Search) > 256 {
		return errors.New("INVALID_ARGUMENT")
	}
	if len(q.CanonicalIDs) > 50 {
		return errors.New("INVALID_ARGUMENT")
	}
	seen := map[string]bool{}
	for _, value := range q.CanonicalIDs {
		id, err := resource.ParseCanonicalID(value)
		if err != nil || seen[value] {
			return errors.New("INVALID_ARGUMENT")
		}
		seen[value] = true
		if id.Tenant != q.Scope.Tenant || id.Scope != q.Scope.Cluster {
			return ErrScope
		}
	}
	if q.Label != "" {
		parts := strings.SplitN(q.Label, "=", 2)
		if len(parts) != 2 || parts[0] == "" || len(q.Label) > 384 {
			return errors.New("INVALID_ARGUMENT")
		}
	}
	return nil
}
func entityHealth(e resource.Entity) string {
	if health, ok := e.Attributes["health"].(string); ok {
		if health == "critical" {
			return "abnormal"
		}
		return health
	}
	status, ok := e.Attributes["status"].(map[string]any)
	if !ok {
		return "unknown"
	}
	conditions, _, _ := unstructured.NestedSlice(status, "conditions")
	for _, c := range conditions {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" {
			switch m["status"] {
			case "True":
				return "normal"
			case "False":
				return "abnormal"
			default:
				return "unknown"
			}
		}
	}
	phase, _ := status["phase"].(string)
	switch phase {
	case "Running", "Succeeded", "Bound", "Active":
		return "normal"
	case "Failed":
		return "abnormal"
	case "Pending":
		return "degraded"
	}
	return "unknown"
}
func entityDomain(e resource.Entity) string {
	id, err := resource.ParseCanonicalID(e.CanonicalID)
	if err != nil {
		return "unknown"
	}
	if id.Domain == "hardware" {
		return "hardware"
	}
	if id.Domain != "k8s" {
		return "unknown"
	}
	switch e.Kind {
	case "PersistentVolumeClaim", "PersistentVolume", "StorageClass", "CSIDriver", "CSINode", "VolumeAttachment":
		return "storage"
	case "Service", "EndpointSlice", "Endpoints", "NetworkPolicy":
		return "network"
	case "VirtualMachine", "VirtualMachineInstance", "VirtualMachineInstanceMigration", "DataVolume":
		return "virtualization"
	default:
		return "kubernetes"
	}
}
func listMatches(q Query, e resource.Entity) bool {
	if q.Domain != "" && entityDomain(e) != q.Domain {
		return false
	}
	if len(q.CanonicalIDs) > 0 && !slices.Contains(q.CanonicalIDs, e.CanonicalID) {
		return false
	}
	if q.Kind != "" && q.Kind != e.Kind || q.Namespace != "" && !(q.Namespace == "__cluster__" && e.Namespace == "") && q.Namespace != e.Namespace || q.Name != "" && q.Name != e.Name || q.Health != "" && q.Health != entityHealth(e) {
		return false
	}
	if q.Search != "" {
		id, err := resource.ParseCanonicalID(e.CanonicalID)
		if err != nil || !strings.Contains(strings.ToLower(e.Name+" "+e.Kind+" "+id.StableID), strings.ToLower(q.Search)) {
			return false
		}
	}
	if q.Label != "" {
		pair := strings.SplitN(q.Label, "=", 2)
		actual, exists := e.Labels[pair[0]]
		if !exists || actual != pair[1] {
			return false
		}
	}
	return true
}
func listKey(q Query, e resource.Entity) string {
	switch q.Sort {
	case "name":
		return e.Name
	case "kind":
		return e.Kind
	case "namespace":
		return e.Namespace
	case "health":
		return entityHealth(e)
	case "updatedAt":
		return e.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	return e.CanonicalID
}
