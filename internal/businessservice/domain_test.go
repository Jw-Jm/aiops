package businessservice

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestOwnershipInputRejectsUnstableAndForeignReferences(t *testing.T) {
	tenant := uuid.New()
	valid := func() Input {
		return Input{ClusterUID: "cluster-a", Name: "支付服务", Environment: "production", Team: "支付团队", ResourceCanonicalIDs: []string{"k8s+v1://" + tenant.String() + "/cluster-a/apps/Deployment/uid-original"}, ResponsibleUserIDs: []uuid.UUID{uuid.New()}}
	}
	if err := valid().Validate(tenant, false); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Input){
		"display name instead of canonical identity": func(v *Input) { v.ResourceCanonicalIDs = []string{"payment-api"} },
		"foreign tenant": func(v *Input) {
			v.ResourceCanonicalIDs = []string{"k8s+v1://" + uuid.NewString() + "/cluster-a/apps/Deployment/uid-original"}
		},
		"foreign cluster":             func(v *Input) { v.ClusterUID = "cluster-b" },
		"duplicate resource":          func(v *Input) { v.ResourceCanonicalIDs = append(v.ResourceCanonicalIDs, v.ResourceCanonicalIDs[0]) },
		"no resources":                func(v *Input) { v.ResourceCanonicalIDs = nil },
		"unknown member":              func(v *Input) { v.ResponsibleUserIDs = []uuid.UUID{uuid.Nil} },
		"duplicate member":            func(v *Input) { v.ResponsibleUserIDs = append(v.ResponsibleUserIDs, v.ResponsibleUserIDs[0]) },
		"control characters":          func(v *Input) { v.Team = "ops\nteam" },
		"whitespace-only environment": func(v *Input) { v.Environment = " " },
		"revision on create":          func(v *Input) { n := int64(1); v.ExpectedRevision = &n },
	} {
		t.Run(name, func(t *testing.T) {
			v := valid()
			change(&v)
			if !errors.Is(v.Validate(tenant, false), ErrInvalid) {
				t.Fatal("invalid ownership accepted")
			}
		})
	}
	updated := valid()
	if updated.Validate(tenant, true) == nil {
		t.Fatal("update without revision accepted")
	}
	n := int64(2)
	updated.ExpectedRevision = &n
	if err := updated.Validate(tenant, true); err != nil {
		t.Fatal(err)
	}
}
