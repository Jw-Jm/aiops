package investigation

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"ops-platform/internal/analytics"
	"ops-platform/internal/graph"
	"ops-platform/internal/integrations/kubernetes"
)

// Checkpoints attest persisted observations, not hypothetical event times.
// A process restart, relist, stale probe or missing checkpoint cannot be bridged.
const historyCheckpointMaxGap = 35 * time.Second

type HistoryCoverageInterval struct {
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	CollectorID string    `json:"collectorId,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}
type HistoryStreamCoverage struct {
	GVR     string                    `json:"gvr"`
	Status  string                    `json:"status"`
	Covered []HistoryCoverageInterval `json:"covered"`
	Gaps    []HistoryCoverageInterval `json:"gaps"`
}
type HistoryCoverageProof struct {
	SchemaVersion    string                   `json:"schemaVersion"`
	Window           analytics.QueryTimeRange `json:"window"`
	Source           graph.SourceAuthority    `json:"source"`
	Status           string                   `json:"status"`
	Streams          []HistoryStreamCoverage  `json:"streams"`
	CheckpointDigest string                   `json:"checkpointDigest"`
	Truncated        bool                     `json:"truncated"`
}

func checkpointHealthy(c ResourceCoverage, source graph.SourceAuthority, now time.Time) bool {
	return c.CollectorID != nil && c.CollectorID.String() != "00000000-0000-0000-0000-000000000000" && c.CheckpointKind != "legacy" && c.CheckpointKind != "stop" && c.SourceID == source.SourceRegistrationID && c.Revision == source.Revision && c.ScopeDigest == source.ScopeDigest && !c.ObservedAt.After(now.Add(time.Second)) && c.LastListAt != nil && !c.LastListAt.After(c.ObservedAt) && c.LastProbeAt != nil && !c.LastProbeAt.After(c.ObservedAt.Add(time.Second)) && c.ObservedAt.Sub(*c.LastProbeAt) <= 45*time.Second && c.WatchConnected && c.WatchContinuous && !c.HasError
}

func EvaluateHistoryCoverage(w analytics.QueryTimeRange, source graph.SourceAuthority, rows []ResourceCoverage, required []kubernetes.GVR, truncated bool, now time.Time) HistoryCoverageProof {
	out := HistoryCoverageProof{SchemaVersion: "history-coverage-proof/v1", Window: w, Source: source, Status: "partial", Streams: []HistoryStreamCoverage{}, CheckpointDigest: graph.ScopeDigest(rows), Truncated: truncated}
	if w.From.IsZero() || !w.To.After(w.From) || len(required) == 0 {
		return out
	}
	complete := !truncated
	for _, gvr := range required {
		stream := HistoryStreamCoverage{GVR: gvr.Key(), Status: "partial", Covered: []HistoryCoverageInterval{}, Gaps: []HistoryCoverageInterval{}}
		checkpoints := []ResourceCoverage{}
		for _, c := range rows {
			if c.SourceID == source.SourceRegistrationID && c.GVR == gvr.Key() {
				checkpoints = append(checkpoints, c)
			}
		}
		sort.Slice(checkpoints, func(i, j int) bool { return checkpoints[i].ObservedAt.Before(checkpoints[j].ObservedAt) })
		groups := map[string][]ResourceCoverage{}
		for _, c := range checkpoints {
			id := "legacy"
			if c.CollectorID != nil {
				id = c.CollectorID.String()
			}
			groups[id] = append(groups[id], c)
		}
		best := time.Duration(-1)
		ids := []string{}
		for id := range groups {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			chain := groups[id]
			candidate := []HistoryCoverageInterval{}
			for i := 1; i < len(chain); i++ {
				a, b := chain[i-1], chain[i]
				if !checkpointHealthy(a, source, now) || !checkpointHealthy(b, source, now) || *a.CollectorID != *b.CollectorID || !a.LastListAt.Equal(*b.LastListAt) || b.ObservedAt.Sub(a.ObservedAt) > historyCheckpointMaxGap || !b.ObservedAt.After(a.ObservedAt) {
					continue
				}
				from, to := a.ObservedAt, b.ObservedAt
				if from.Before(w.From) {
					from = w.From
				}
				if to.After(w.To) {
					to = w.To
				}
				if !to.After(from) {
					continue
				}
				n := len(candidate)
				if n > 0 && candidate[n-1].To.Equal(from) && candidate[n-1].CollectorID == a.CollectorID.String() {
					candidate[n-1].To = to
				} else {
					candidate = append(candidate, HistoryCoverageInterval{From: from, To: to, CollectorID: a.CollectorID.String()})
				}
			}
			duration := time.Duration(0)
			for _, span := range candidate {
				duration += span.To.Sub(span.From)
			}
			if duration > best {
				best = duration
				stream.Covered = candidate
			}
		}

		cursor := w.From
		for _, span := range stream.Covered {
			if span.From.After(cursor) {
				stream.Gaps = append(stream.Gaps, HistoryCoverageInterval{From: cursor, To: span.From, Reason: coverageGapReason(checkpoints, cursor, span.From, source)})
			}
			if span.To.After(cursor) {
				cursor = span.To
			}
		}
		if cursor.Before(w.To) {
			stream.Gaps = append(stream.Gaps, HistoryCoverageInterval{From: cursor, To: w.To, Reason: coverageGapReason(checkpoints, cursor, w.To, source)})
		}
		if len(stream.Gaps) == 0 && !truncated {
			stream.Status = "complete"
		} else {
			complete = false
		}
		out.Streams = append(out.Streams, stream)
	}
	if complete {
		out.Status = "complete"
	}
	return out
}

func coverageGapReason(rows []ResourceCoverage, from, to time.Time, source graph.SourceAuthority) string {
	if len(rows) == 0 || rows[0].ObservedAt.After(from) {
		return "collection_start_unobserved"
	}
	var previous *ResourceCoverage
	for i := range rows {
		c := &rows[i]
		if c.ObservedAt.After(to) {
			break
		}
		if c.ObservedAt.Before(from) {
			previous = c
			continue
		}
		if c.CheckpointKind == "legacy" || c.CollectorID == nil {
			return "legacy_coverage_unverified"
		}
		if c.Revision != source.Revision {
			return "source_revision_changed"
		}
		if c.ScopeDigest != source.ScopeDigest {
			return "source_scope_changed"
		}
		if c.CheckpointKind == "stop" {
			return "collector_stopped"
		}
		if !c.WatchConnected || !c.WatchContinuous || c.HasError {
			return "collection_disconnected_or_unhealthy"
		}
		if previous != nil && previous.CollectorID != nil && *previous.CollectorID != *c.CollectorID {
			return "collector_restarted"
		}
		previous = c
	}
	return "checkpoint_missing_or_stale"
}

func readHistoryCoverageTx(ctx context.Context, tx pgx.Tx, j Job, source graph.SourceAuthority, w analytics.QueryTimeRange) (HistoryCoverageProof, []ResourceCoverage, error) {
	// One head and tail per GVR, plus every in-window checkpoint. Limits fail
	// closed and compact intervals keep the committed tool reply bounded.
	rows, err := tx.Query(ctx, `WITH points AS (
 (SELECT DISTINCT ON(gvr,collector_id) * FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND observed_at<=$3 AND observed_at>=$3::timestamptz-interval '35 seconds' ORDER BY gvr,collector_id,observed_at DESC)
 UNION ALL
 (SELECT * FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND observed_at>$3 AND observed_at<$4)
 UNION ALL
 (SELECT DISTINCT ON(gvr,collector_id) * FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND observed_at>=$4 AND observed_at<=$4::timestamptz+interval '35 seconds' ORDER BY gvr,collector_id,observed_at)
 ) SELECT source_id::text,source_revision,gvr,observed_at,last_list_at,watch_connected,watch_continuous,has_error,collector_id,COALESCE(source_scope_digest,''),last_probe_at,checkpoint_kind FROM points ORDER BY gvr,observed_at LIMIT 4097`, j.TenantID, source.SourceRegistrationID, w.From, w.To)
	if err != nil {
		return HistoryCoverageProof{}, nil, err
	}
	defer rows.Close()
	checkpoints := []ResourceCoverage{}
	transitions := []ResourceCoverage{}
	truncated := false
	for rows.Next() {
		var c ResourceCoverage
		if err := rows.Scan(&c.SourceID, &c.Revision, &c.GVR, &c.ObservedAt, &c.LastListAt, &c.WatchConnected, &c.WatchContinuous, &c.HasError, &c.CollectorID, &c.ScopeDigest, &c.LastProbeAt, &c.CheckpointKind); err != nil {
			return HistoryCoverageProof{}, nil, err
		}
		if len(checkpoints) == 4096 {
			truncated = true
			break
		}
		checkpoints = append(checkpoints, c)
		if c.CheckpointKind != "heartbeat" {
			if len(transitions) == 100 {
				truncated = true
			} else {
				transitions = append(transitions, c)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return HistoryCoverageProof{}, nil, err
	}
	return EvaluateHistoryCoverage(w, source, checkpoints, kubernetes.CoreRequiredGVRs(), truncated, time.Now().UTC()), transitions, nil
}
