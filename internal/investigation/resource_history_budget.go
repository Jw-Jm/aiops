package investigation

import "encoding/json"

// Leave room for tool metadata, budget receipts and change Evidence references
// below the unchanged 64 KiB tool envelope (including its 4 KiB reserve).
const historyDocumentBytes = 48 << 10

func fitHistoryDocument(value any, mark func(), trim func() bool) error {
	marked := false
	for {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if len(raw) <= historyDocumentBytes {
			return nil
		}
		if !marked {
			mark()
			marked = true
		}
		if !trim() {
			// Never discard source authority merely to make a reply fit.
			return ErrBudget
		}
	}
}

func boundResourceHistory(h *ResourceHistory) error {
	return fitHistoryDocument(h, func() {
		h.Complete, h.Truncated = false, true
		h.MissingEvidence = append(h.MissingEvidence, "history_response_bytes_limit_reached")
	}, func() bool {
		switch {
		case len(h.CoverageTransitions) > 0:
			h.CoverageTransitions = h.CoverageTransitions[:len(h.CoverageTransitions)/2]
		case len(h.Records) > 0:
			h.Records = h.Records[:len(h.Records)/2]
		case len(h.Events) > 0:
			h.Events = h.Events[:len(h.Events)/2]
		case len(h.Relations) > 0:
			h.Relations = h.Relations[:len(h.Relations)/2]
		case len(h.Baselines) > 0:
			h.Baselines = h.Baselines[:len(h.Baselines)/2]
			h.MissingEvidence = append(h.MissingEvidence, "window_start_state_omitted_by_byte_limit")
		default:
			return compactCoverageProof(h.CoverageProofs)
		}
		return true
	})
}

func compactCoverageProof(proofs []HistoryCoverageProof) bool {
	for i := len(proofs) - 1; i >= 0; i-- {
		if len(proofs[i].Streams) == 0 {
			continue
		}
		proofs[i].Streams = []HistoryStreamCoverage{}
		proofs[i].Truncated, proofs[i].Status = true, "partial"
		return true
	}
	return false
}

func boundResourceChanges(h *ResourceChanges) error {
	return fitHistoryDocument(h, func() {
		h.Complete, h.Truncated = false, true
		h.MissingEvidence = append(h.MissingEvidence, "change_response_bytes_limit_reached")
	}, func() bool {
		if len(h.Changes) > 0 {
			h.Changes = h.Changes[:len(h.Changes)/2]
			return true
		}
		if len(h.Executions) > 0 {
			h.Executions = h.Executions[:len(h.Executions)/2]
			return true
		}
		return compactCoverageProof(h.CoverageProofs)
	})
}
