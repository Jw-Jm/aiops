package source

import (
	"github.com/google/uuid"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
	"testing"
	"time"
)

func TestCollectionProofCannotFollowRegistrationOrOldRevision(t *testing.T) {
	now := time.Now().UTC()
	s := SourceRegistration{TenantID: uuid.New(), SourceID: uuid.New(), SourceType: "kubernetes", ClusterUID: "cluster-a", Revision: 1, Status: "active", BackendLogicalID: "native", DataScopeMapping: DataScopeMapping{Scopes: map[string][]string{"cluster": {"cluster-a"}, "namespace": {"apps"}}}}
	digest := evidence.BindingScopeDigest(evidence.Binding{Tenant: s.TenantID.String(), SourceID: s.SourceID.String(), Revision: 1, SourceType: s.SourceType, BackendLogicalID: s.BackendLogicalID, ScopeMapping: s.DataScopeMapping})
	checkpoints := []collectionCheckpoint{}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		at := now.Add(-time.Second)
		checkpoints = append(checkpoints, collectionCheckpoint{GVR: gvr.Key(), Digest: digest, Kind: "heartbeat", At: at, Listed: &at, Probe: &at, Connected: true, Continuous: true})
	}
	for _, tc := range []struct {
		name, want string
		mutate     func(*SourceRegistration, []collectionCheckpoint)
	}{
		{"complete", "observing", func(_ *SourceRegistration, _ []collectionCheckpoint) {}},
		{"new revision", "degraded", func(s *SourceRegistration, _ []collectionCheckpoint) { s.Revision++ }},
		{"disabled registration", "disabled", func(s *SourceRegistration, _ []collectionCheckpoint) { s.Status = "disabled" }},
		{"unproven transport", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].Probe = nil }},
		{"expired heartbeat", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].At = now.Add(-time.Minute) }},
		{"future timestamp", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].At = now.Add(time.Minute) }},
		{"disconnected", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].Connected = false }},
		{"stopped", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].Kind = "stop" }},
		{"legacy", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].Kind = "legacy" }},
		{"wrong scope", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].Digest = "sha256:wrong" }},
		{"error", "degraded", func(_ *SourceRegistration, c []collectionCheckpoint) { c[0].HasError = true }},
		{"unsupported adapter", "unknown", func(s *SourceRegistration, _ []collectionCheckpoint) {
			s.SourceType = "ipmi"
			s.BackendLogicalID = ""
			s.DataScopeMapping = DataScopeMapping{}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyS := s
			copyC := append([]collectionCheckpoint(nil), checkpoints...)
			tc.mutate(&copyS, copyC)
			got := collectionObservation(copyS, true, now, copyC)
			if got.State != tc.want {
				t.Fatalf("state=%s reason=%s healthy=%d", got.State, got.Reason, got.HealthyKinds)
			}
		})
	}
	if got := collectionObservation(s, true, now, nil); got.State != "pending" {
		t.Fatal(got)
	}
	if got := collectionObservation(s, false, now, checkpoints); got.State != "disabled" {
		t.Fatal(got)
	}
	if got := collectionObservation(s, true, now, checkpoints[:len(checkpoints)-1]); got.State != "degraded" {
		t.Fatal(got)
	}
}
