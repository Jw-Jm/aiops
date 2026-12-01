package businessservice

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"ops-platform/internal/resource"
)

var (
	ErrInvalid   = errors.New("invalid business service")
	ErrConflict  = errors.New("business service revision changed")
	ErrForbidden = errors.New("business service scope denied")
	ErrNotFound  = errors.New("business service not found")
	ErrMember    = errors.New("responsible member is not eligible")
)

const MaxResources = 100

type Input struct {
	ClusterUID           string      `json:"clusterUid"`
	Name                 string      `json:"name"`
	Environment          string      `json:"environment"`
	Team                 string      `json:"team"`
	ResourceCanonicalIDs []string    `json:"resourceCanonicalIds"`
	ResponsibleUserIDs   []uuid.UUID `json:"responsibleUserIds"`
	ExpectedRevision     *int64      `json:"expectedRevision,omitempty"`
}

func (v Input) Validate(tenant uuid.UUID, updating bool) error {
	if tenant == uuid.Nil || !label(v.ClusterUID, 512) || !label(v.Name, 128) || !label(v.Environment, 128) || !label(v.Team, 128) ||
		(!updating && len(v.ResourceCanonicalIDs) < 1) || len(v.ResourceCanonicalIDs) > MaxResources || len(v.ResponsibleUserIDs) < 1 || len(v.ResponsibleUserIDs) > 20 ||
		(updating && (v.ExpectedRevision == nil || *v.ExpectedRevision < 1)) || (!updating && v.ExpectedRevision != nil) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, raw := range v.ResourceCanonicalIDs {
		id, err := resource.ParseCanonicalID(raw)
		if err != nil || id.Tenant != tenant.String() || id.Scope != v.ClusterUID || seen[raw] {
			return ErrInvalid
		}
		seen[raw] = true
	}
	users := map[uuid.UUID]bool{}
	for _, id := range v.ResponsibleUserIDs {
		if id == uuid.Nil || users[id] {
			return ErrInvalid
		}
		users[id] = true
	}
	return nil
}

func label(v string, max int) bool {
	return utf8.ValidString(v) && strings.TrimSpace(v) == v && utf8.RuneCountInString(v) >= 1 && utf8.RuneCountInString(v) <= max && strings.IndexFunc(v, unicode.IsControl) < 0
}

type Resource struct {
	CanonicalID    string     `json:"canonicalId"`
	Namespace      string     `json:"namespace"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	State          string     `json:"state"`
	LastObservedAt *time.Time `json:"lastObservedAt"`
}

type Member struct {
	UserID      uuid.UUID `json:"userId"`
	DisplayName string    `json:"displayName"`
	State       string    `json:"state"`
}

type Service struct {
	TenantID           uuid.UUID  `json:"tenantId"`
	ServiceID          uuid.UUID  `json:"serviceId"`
	ClusterUID         string     `json:"clusterUid"`
	NamespaceScope     []string   `json:"namespaceScope"`
	Name               string     `json:"name"`
	Environment        string     `json:"environment"`
	Team               string     `json:"team"`
	Revision           int64      `json:"revision"`
	Resources          []Resource `json:"resources"`
	ResponsibleMembers []Member   `json:"responsibleMembers"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

func namespaces(resources []Resource) []string {
	out := []string{}
	for _, r := range resources {
		if !slices.Contains(out, r.Namespace) {
			out = append(out, r.Namespace)
		}
	}
	slices.Sort(out)
	return out
}
