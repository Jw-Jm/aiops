package contract_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	"ops-platform/internal/audit"
	"ops-platform/internal/contract"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Visual data must be a possible native response, not just enough to render a card.
func TestProjectCloseoutVisualReadContracts(t *testing.T) {
	for _, family := range []string{"events", "incidents"} {
		t.Run(family, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "web", "tests", "v12", family+"-security-reference", "data.json"))
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Findings  []json.RawMessage            `json:"findings"`
				Incidents []json.RawMessage            `json:"incidents"`
				Evidence  []json.RawMessage            `json:"evidence"`
				Timelines map[string][]json.RawMessage `json:"timelines"`
			}
			if err = json.Unmarshal(raw, &fixture); err != nil {
				t.Fatal(err)
			}
			for _, finding := range fixture.Findings {
				if err = contract.Validate("https://ops.local/schemas/finding/v2", finding); err != nil {
					t.Errorf("finding: %v", err)
				}
			}
			schema := "https://ops.local/schemas/incident-summary/v2"
			if family == "incidents" {
				schema = "https://ops.local/schemas/incident/v2"
			}
			for _, evidence := range fixture.Evidence {
				if err = contract.Validate("https://ops.local/schemas/evidence/v2", evidence); err != nil {
					t.Errorf("evidence: %v", err)
				}
			}
			for _, timeline := range fixture.Timelines {
				for _, event := range timeline {
					if err = contract.Validate("https://ops.local/schemas/incident-timeline/v2", event); err != nil {
						t.Errorf("timeline: %v", err)
					}
				}
			}
			for _, incident := range fixture.Incidents {
				if err = contract.Validate(schema, incident); err != nil {
					t.Errorf("incident: %v", err)
				}
			}
		})
	}
}

func TestProjectCloseoutRCAVisualReadContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "tests", "v12", "incidents-security-reference", "rca-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []json.RawMessage
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if err = contract.Validate("https://ops.local/schemas/current-rca/v2", fixture); err != nil {
			t.Errorf("current RCA: %v", err)
		}
	}
}

func TestProjectCloseoutHistoryVisualReadContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "tests", "v12", "incidents-security-reference", "history-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		for _, key := range []string{"running", "completed"} {
			if err = contract.Validate("https://ops.local/schemas/investigation-job/v2", row[key]); err != nil {
				t.Errorf("%s: %v", key, err)
			}
		}
		for key, schema := range map[string]string{"runningSteps": "investigation-step/v2", "completedSteps": "investigation-step/v2"} {
			var values []json.RawMessage
			if err = json.Unmarshal(row[key], &values); err != nil {
				t.Fatal(err)
			}
			for _, v := range values {
				if err = contract.Validate("https://ops.local/schemas/"+schema, v); err != nil {
					t.Errorf("%s: %v", key, err)
				}
			}
		}
	}
}

func TestProjectCloseoutAuditVisualRecordProof(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "tests", "v12", "incidents-security-reference", "audit-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var row struct {
		AuditID, EntityID, EntityKind, EventType, Subject, CreatedAt, CanonicalJSON, CanonicalDigest string
		Record                                                                                       map[string]any
	}
	if err = json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	created, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(row.CanonicalJSON))
	if row.CanonicalDigest != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatal("fixture digest mismatch")
	}
	proof, modern, err := audit.RecordProof(audit.Entry{TenantID: uuid.MustParse("11111111-1111-4111-8111-111111111111"), RecordID: uuid.MustParse(row.AuditID), EntityID: uuid.MustParse(row.EntityID), EntityKind: row.EntityKind, EventType: row.EventType, Subject: row.Subject, Payload: row.Record, CreatedAt: created}, sum[:])
	if err != nil || !modern || string(proof) != row.CanonicalJSON {
		t.Fatalf("native canonical proof mismatch: %v", err)
	}
}
