package source

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/persistence"
)

type PermissionObservation struct {
	State          string     `json:"state"`
	Reason         string     `json:"reason"`
	SourceRevision int64      `json:"sourceRevision"`
	CheckID        *uuid.UUID `json:"checkId"`
	CheckedAt      *time.Time `json:"checkedAt"`
	ValidUntil     *time.Time `json:"validUntil"`
}

func RecordPermissionCheck(ctx context.Context, pool persistence.TxBeginner, b evidence.Binding, identity kubernetes.CredentialIdentity, report kubernetes.PermissionReport) error {
	tenant, err := uuid.Parse(b.Tenant)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return persistence.WithTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		var valid bool
		if err := tx.QueryRow(ctx, `SELECT platform.sp05_lock_evidence_source($1,$2,$3)`, tenant, b.SourceID, b.Revision).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return ErrRevisionConflict
		}
		var revision int64
		var mapping []byte
		if err := tx.QueryRow(ctx, `SELECT credential_revision,data_scope_mapping FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2 AND revision=$3 AND status='active' AND source_type=$4 AND backend_logical_id=$5`, tenant, b.SourceID, b.Revision, b.SourceType, b.BackendLogicalID).Scan(&revision, &mapping); err != nil {
			return err
		}
		current := b
		if json.Unmarshal(mapping, &current.ScopeMapping) != nil || evidence.BindingScopeDigest(current) != evidence.BindingScopeDigest(b) {
			return ErrRevisionConflict
		}
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO platform.source_permission_checks(tenant_id,check_id,source_id,source_revision,credential_revision,credential_digest,source_scope_digest,endpoint_digest,state,reason,checked_at,valid_until,report) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, tenant, id, b.SourceID, b.Revision, revision, identity.Digest, evidence.BindingScopeDigest(b), evidence.Digest([]byte(b.Endpoint)), report.State, report.Reason, report.CheckedAt, report.ValidUntil, raw); err != nil {
			return err
		}
		_, err := audit.Append(ctx, tx, audit.Entry{TenantID: tenant, RecordID: uuid.New(), EntityID: uuid.MustParse(b.SourceID), EntityKind: "source", EventType: "source.readonly_checked", Subject: "platform-worker", Payload: map[string]any{"check_id": id, "source_revision": b.Revision, "state": report.State, "reason": report.Reason}})
		return err
	})
}

func attachPermissionObservations(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, sources []SourceRegistration, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT s.source_id,p.check_id,p.state,p.reason,p.checked_at,p.valid_until,p.source_scope_digest FROM platform.source_registrations s JOIN LATERAL(SELECT c.* FROM platform.source_permission_checks c WHERE c.tenant_id=s.tenant_id AND c.source_id=s.source_id AND c.source_revision=s.revision AND c.credential_revision=s.credential_revision ORDER BY c.recorded_at DESC,c.check_id DESC LIMIT 1)p ON true WHERE s.tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	defer rows.Close()
	records := map[uuid.UUID]*PermissionObservation{}
	digests := map[uuid.UUID]string{}
	for rows.Next() {
		var id, check uuid.UUID
		var p PermissionObservation
		var digest string
		if err := rows.Scan(&id, &check, &p.State, &p.Reason, &p.CheckedAt, &p.ValidUntil, &digest); err != nil {
			return err
		}
		p.CheckID = &check
		records[id] = &p
		digests[id] = digest
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range sources {
		s := &sources[i]
		current := records[s.SourceID]
		expected := evidence.BindingScopeDigest(evidence.Binding{Tenant: tenant.String(), SourceID: s.SourceID.String(), Revision: s.Revision, SourceType: s.SourceType, BackendLogicalID: s.BackendLogicalID, ScopeMapping: s.DataScopeMapping})
		if current == nil || digests[s.SourceID] != expected {
			current = &PermissionObservation{State: "pending", Reason: "not_checked"}
		}
		if s.SourceType != "kubernetes" {
			current = &PermissionObservation{State: "unknown", Reason: "unsupported_source_type"}
		}
		current.SourceRevision = s.Revision
		if s.Status != "active" || (s.Collection != nil && s.Collection.State == "disabled") {
			current.State, current.Reason = "disabled", "registration_disabled"
		} else if current.State == "passed" && (current.ValidUntil == nil || !now.Before(*current.ValidUntil)) {
			current.State, current.Reason = "expired", "check_expired"
		}
		s.Permission = current
	}
	return nil
}
