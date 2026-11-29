package investigation

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/analytics"
	"ops-platform/internal/graph"
	"ops-platform/internal/integrations/kubernetes"
)

func TestHistoryCoverageRequiresAnUnbrokenPersistedCollector(t *testing.T) {
	start := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Second)
	source := graph.SourceAuthority{SourceRegistrationID: uuid.NewString(), Revision: 1, ScopeDigest: graph.ScopeDigest("source")}
	gvr := kubernetes.GVR{Version: "v1", Resource: "pods", Kind: "Pod"}
	w := analytics.QueryTimeRange{From: start.Add(20 * time.Second), To: start.Add(60 * time.Second), Timezone: "UTC"}
	makeRows := func() []ResourceCoverage {
		rows := []ResourceCoverage{}
		collector := uuid.New()
		listed := start.Add(-time.Second)
		for n := 0; n <= 8; n++ {
			at := start.Add(time.Duration(n) * 10 * time.Second)
			probe := at
			rows = append(rows, ResourceCoverage{SourceID: source.SourceRegistrationID, Revision: 1, ScopeDigest: source.ScopeDigest, GVR: gvr.Key(), ObservedAt: at, LastListAt: &listed, LastProbeAt: &probe, CollectorID: &collector, CheckpointKind: "heartbeat", WatchConnected: true, WatchContinuous: true})
		}
		return rows
	}
	for _, name := range []string{"complete", "legacy", "disconnect", "stop", "missing", "restart", "relist", "revision", "scope", "stale-probe", "no-tail", "truncated", "future", "standby-disconnected"} {
		t.Run(name, func(t *testing.T) {
			rows := makeRows()
			truncated := false
			now := time.Now().UTC()
			complete := name == "complete" || name == "standby-disconnected"
			switch name {
			case "legacy":
				for i := range rows {
					rows[i].CollectorID = nil
					rows[i].CheckpointKind = "legacy"
				}
			case "disconnect":
				rows[4].WatchConnected = false
			case "stop":
				rows[4].CheckpointKind = "stop"
			case "missing":
				rows = append(rows[:3], rows[7:]...)
			case "restart":
				id := uuid.New()
				for i := 4; i < len(rows); i++ {
					rows[i].CollectorID = &id
				}
			case "relist":
				listed := start.Add(35 * time.Second)
				for i := 4; i < len(rows); i++ {
					rows[i].LastListAt = &listed
				}
			case "revision":
				rows[4].Revision = 2
			case "scope":
				rows[4].ScopeDigest = graph.ScopeDigest("changed")
			case "stale-probe":
				probe := start.Add(-time.Minute)
				rows[4].LastProbeAt = &probe
			case "no-tail":
				rows = rows[:6]
			case "truncated":
				truncated = true
			case "future":
				now = w.From.Add(10 * time.Second)
			case "standby-disconnected":
				id := uuid.New()
				extra := makeRows()
				for i := range extra {
					extra[i].CollectorID = &id
					extra[i].WatchConnected = false
					extra[i].ObservedAt = extra[i].ObservedAt.Add(time.Millisecond)
				}
				rows = append(rows, extra...)
			}
			proof := EvaluateHistoryCoverage(w, source, rows, []kubernetes.GVR{gvr}, truncated, now)
			if (proof.Status == "complete") != complete {
				t.Fatalf("coverage=%+v", proof)
			}
			if !complete && !truncated && len(proof.Streams[0].Gaps) == 0 {
				t.Fatal("incomplete history hid its time gap")
			}
			for _, stream := range proof.Streams {
				for _, span := range stream.Covered {
					if span.From.Before(w.From) || span.To.After(w.To) || !span.To.After(span.From) {
						t.Fatalf("coverage widened the requested window: %+v", span)
					}
				}
			}
		})
	}
}

func TestHistoryCoverageRequiresEveryDeclaredKind(t *testing.T) {
	now := time.Now().UTC()
	w := analytics.QueryTimeRange{From: now.Add(-time.Minute), To: now, Timezone: "UTC"}
	p := EvaluateHistoryCoverage(w, graph.SourceAuthority{}, nil, kubernetes.CoreRequiredGVRs(), false, now)
	if p.Status == "complete" || len(p.Streams) != len(kubernetes.CoreRequiredGVRs()) {
		t.Fatalf("missing source became complete: %+v", p)
	}
	for _, stream := range p.Streams {
		if len(stream.Gaps) != 1 || !stream.Gaps[0].From.Equal(w.From) || !stream.Gaps[0].To.Equal(w.To) {
			t.Fatalf("missing kind lost explicit gap: %+v", stream)
		}
	}
}
