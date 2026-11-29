package investigation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"ops-platform/internal/graph"
)

func TestHistoryBudgetIncludesProofAndRecordMetadata(t *testing.T) {
	source := graph.SourceAuthority{SourceRegistrationID: uuid.NewString(), Revision: 1, ScopeDigest: graph.ScopeDigest("fixture")}
	baseline := ResourceObservation{ObservationID: uuid.New(), Source: source}
	h := ResourceHistory{Complete: true, Baselines: []ResourceObservation{baseline}, CoverageProofs: []HistoryCoverageProof{{Source: source, Status: "complete"}}}
	for n := 0; n < 40; n++ {
		h.Records = append(h.Records, ResourceObservation{ObservationID: uuid.New(), Source: source, Projection: map[string]any{"status": strings.Repeat("x", 1000)}})
	}
	for n := 0; n < 100; n++ {
		h.CoverageTransitions = append(h.CoverageTransitions, ResourceCoverage{SourceID: source.SourceRegistrationID, GVR: "/v1/pods", ScopeDigest: source.ScopeDigest})
	}
	before, _ := json.Marshal(h)
	if len(before) < 64<<10 {
		t.Fatal("fixture does not reproduce the overflowing wire response")
	}
	if err := boundResourceHistory(&h); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(h)
	if len(after) > historyDocumentBytes || h.Complete || !h.Truncated || len(h.MissingEvidence) == 0 {
		t.Fatal("oversize history was silently accepted")
	}
	if len(h.Baselines) != 1 || h.Baselines[0].ObservationID != baseline.ObservationID || h.CoverageProofs[0].Source != source {
		t.Fatal("baseline/source authority changed")
	}
	if len(h.Records) == 0 {
		t.Fatal("bounded prefix was replaced by a sentinel")
	}
	// A normal tool envelope with budget and many reference IDs must still fit.
	refs := []string{}
	for n := 0; n < 80; n++ {
		refs = append(refs, uuid.NewString())
	}
	wire, _ := json.Marshal(map[string]any{"schemaVersion": "tool-response/v3", "data": h, "evidenceRefs": refs, "budget": strings.Repeat("x", 2048)})
	if len(wire) > (64<<10)-4096 {
		t.Fatal("reserved tool envelope still overflows")
	}
}

func TestHistoryBudgetNeverDropsSourceAuthorityOrClaimsOmittedProofComplete(t *testing.T) {
	source := graph.SourceAuthority{SourceRegistrationID: uuid.NewString(), Revision: 1, ScopeDigest: graph.ScopeDigest("fixture")}
	h := ResourceHistory{Complete: true, CoverageProofs: []HistoryCoverageProof{{Source: source, Status: "complete", Streams: []HistoryStreamCoverage{{GVR: strings.Repeat("x", 70<<10)}}}}}
	if err := boundResourceHistory(&h); err != nil {
		t.Fatal(err)
	}
	if h.Complete || !h.Truncated || h.CoverageProofs[0].Source != source || !h.CoverageProofs[0].Truncated || h.CoverageProofs[0].Status != "partial" {
		t.Fatal("omitted proof was relabelled complete")
	}
	h = ResourceHistory{CoverageProofs: []HistoryCoverageProof{{Source: graph.SourceAuthority{ScopeDigest: strings.Repeat("x", 70<<10)}}}}
	if err := boundResourceHistory(&h); err != ErrBudget {
		t.Fatal("authority stripped to bypass byte limit", err)
	}
}

func TestChangeBudgetKeepsAuthorityAndSmallHistoryIsUnchanged(t *testing.T) {
	source := graph.SourceAuthority{SourceRegistrationID: uuid.NewString(), Revision: 1, ScopeDigest: graph.ScopeDigest("fixture")}
	h := ResourceChanges{Complete: true, Sources: []graph.SourceAuthority{source}}
	for n := 0; n < 40; n++ {
		h.Changes = append(h.Changes, ResourceChange{Values: []ResourceFieldChange{{Field: "spec", Before: strings.Repeat("x", 1800), After: strings.Repeat("y", 1800)}}})
	}
	if err := boundResourceChanges(&h); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(h)
	if len(raw) > historyDocumentBytes || !h.Truncated || h.Complete || h.Sources[0] != source || len(h.Changes) == 0 {
		t.Fatal("change wire bounding lost facts or authority")
	}
	small := ResourceHistory{Complete: true, Baselines: []ResourceObservation{{ObservationID: uuid.New(), Source: source}}}
	before, _ := json.Marshal(small)
	if err := boundResourceHistory(&small); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(small)
	if string(before) != string(after) {
		t.Fatal("small complete history was modified")
	}
}
