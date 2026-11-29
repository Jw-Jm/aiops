package modelconnection

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/modelprofile"
)

// Querier is satisfied by pgx.Tx; callers wrap reads in WithTenantTx so row
// level security sees the tenant.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

const connectionColumns = `tenant_id,connection_id,base_url,model_id,context_value,context_source,provider_reported_max,
credential_envelope,credential_revision,enabled,connection_state,connection_checked_at,connection_failure_code,last_test_id,
admission_state,admission_evidence_digest,admission_profile_reference,admission_evaluated_at,
created_by,updated_by,revision,created_at,updated_at`

func scanInto(sc interface{ Scan(dest ...any) error }) (Connection, error) {
	var c Connection
	var envelope []byte
	err := sc.Scan(&c.TenantID, &c.ConnectionID, &c.BaseURL, &c.ModelID, &c.ContextValue, &c.ContextSource, &c.ProviderReportedMax,
		&envelope, &c.CredentialRevision, &c.Enabled, &c.ConnectionState, &c.ConnectionCheckedAt, &c.ConnectionFailureCode, &c.LastTestID,
		&c.AdmissionState, &c.AdmissionEvidenceDigest, &c.AdmissionProfileReference, &c.AdmissionEvaluatedAt,
		&c.CreatedBy, &c.UpdatedBy, &c.Revision, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	if json.Unmarshal(envelope, &c.CredentialEnvelope) != nil {
		return c, ErrSealedCredential
	}
	return c, nil
}

func Get(ctx context.Context, q Querier, tenantID, connectionID uuid.UUID) (Connection, error) {
	return scanInto(q.QueryRow(ctx, `SELECT `+connectionColumns+` FROM platform.model_connections WHERE tenant_id=$1 AND connection_id=$2`, tenantID, connectionID))
}

// List returns connections ordered by creation; after is a connection id used
// as a keyset cursor.
func List(ctx context.Context, q Querier, tenantID uuid.UUID, after *uuid.UUID, limit int) ([]Connection, error) {
	sql := `SELECT ` + connectionColumns + ` FROM platform.model_connections WHERE tenant_id=$1`
	args := []any{tenantID}
	if after != nil {
		sql += ` AND (created_at,connection_id) > (SELECT created_at,connection_id FROM platform.model_connections WHERE tenant_id=$1 AND connection_id=$2)`
		args = append(args, *after)
	}
	sql += ` ORDER BY created_at,connection_id`
	if limit > 0 {
		sql += ` LIMIT $` + string(rune('0'+len(args)+1))
		args = append(args, limit+1)
	}
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Connection
	for rows.Next() {
		c, err := scanInto(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func Insert(ctx context.Context, q Querier, c Connection) error {
	envelope, err := json.Marshal(c.CredentialEnvelope)
	if err != nil {
		return err
	}
	// ON CONFLICT keeps the idempotency savepoint usable: a duplicate insert
	// reports zero rows instead of aborting the surrounding transaction.
	tag, err := q.Exec(ctx, `INSERT INTO platform.model_connections(`+connectionColumns+`)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,clock_timestamp(),clock_timestamp())
ON CONFLICT (tenant_id, base_url, model_id) DO NOTHING`,
		c.TenantID, c.ConnectionID, c.BaseURL, c.ModelID, c.ContextValue, c.ContextSource, c.ProviderReportedMax,
		envelope, c.CredentialRevision, c.Enabled, c.ConnectionState, c.ConnectionCheckedAt, c.ConnectionFailureCode, c.LastTestID,
		c.AdmissionState, c.AdmissionEvidenceDigest, c.AdmissionProfileReference, c.AdmissionEvaluatedAt,
		c.CreatedBy, c.UpdatedBy, c.Revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrDuplicateConnection
	}
	return nil
}

// Update persists an already-tested configuration under optimistic
// concurrency: zero affected rows report ErrRevisionConflict and the caller
// keeps the previous row untouched.
func Update(ctx context.Context, q Querier, c Connection, expectedRevision int64) error {
	envelope, err := json.Marshal(c.CredentialEnvelope)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `UPDATE platform.model_connections SET
base_url=$3,model_id=$4,context_value=$5,context_source=$6,provider_reported_max=$7,
credential_envelope=$8,credential_revision=$9,enabled=$10,connection_state=$11,connection_checked_at=$12,connection_failure_code=$13,last_test_id=$14,
admission_state=$15,admission_evidence_digest=$16,admission_profile_reference=$17,admission_evaluated_at=$18,
updated_by=$19,revision=revision+1,updated_at=clock_timestamp()
WHERE tenant_id=$1 AND connection_id=$2 AND revision=$20`,
		c.TenantID, c.ConnectionID, c.BaseURL, c.ModelID, c.ContextValue, c.ContextSource, c.ProviderReportedMax,
		envelope, c.CredentialRevision, c.Enabled, c.ConnectionState, c.ConnectionCheckedAt, c.ConnectionFailureCode, c.LastTestID,
		c.AdmissionState, c.AdmissionEvidenceDigest, c.AdmissionProfileReference, c.AdmissionEvaluatedAt,
		c.UpdatedBy, expectedRevision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrRevisionConflict
	}
	return nil
}

// RecordTestResult stores the immutable receipt and the observed connection
// state produced by a re-test, without changing the four configured fields.
// A newly measured provider maximum may tighten the stored user limit; it
// never silently widens it.
func RecordTestResult(ctx context.Context, q Querier, tenantID, connectionID uuid.UUID, state string, checkedAt time.Time, failureCode *string, lastTestID uuid.UUID, contextValue *int, contextSource string, providerMax *int) error {
	tag, err := q.Exec(ctx, `UPDATE platform.model_connections SET
connection_state=$3,connection_checked_at=$4,connection_failure_code=$5,last_test_id=$6,
context_value=CASE WHEN $7::integer IS NULL THEN context_value ELSE LEAST(COALESCE(context_value,$7::integer),$7::integer, COALESCE($9::integer, $7::integer)) END,
context_source=CASE WHEN $7::integer IS NULL OR context_source='administrator_entered' THEN context_source ELSE $8::text END,
provider_reported_max=COALESCE($9::integer, provider_reported_max),
revision=revision+1,updated_at=clock_timestamp()
WHERE tenant_id=$1 AND connection_id=$2`,
		tenantID, connectionID, state, checkedAt, failureCode, lastTestID, contextValue, contextSource, providerMax)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrRevisionConflict
	}
	return nil
}

func InsertTest(ctx context.Context, q Querier, r TestReceipt) error {
	checks, err := json.Marshal(r.Checks)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO platform.model_connection_tests(tenant_id,test_id,connection_id,connection_state,protocol_detected,task_protocol_supported,checks,failure_code,triggered_by,tested_at)
VALUES($1,$2,$3,$4,'openai_compatible',$5,$6,$7,$8,$9)`,
		r.TenantID, r.TestID, r.ConnectionID, r.State, r.TaskProtocolSupported, checks, r.FailureCode, r.TriggeredBy, r.TestedAt)
	return err
}

func GetTest(ctx context.Context, q Querier, tenantID, testID uuid.UUID) (TestReceipt, error) {
	var r TestReceipt
	var checks []byte
	err := q.QueryRow(ctx, `SELECT tenant_id,test_id,connection_id,connection_state,task_protocol_supported,checks,failure_code,triggered_by,tested_at
FROM platform.model_connection_tests WHERE tenant_id=$1 AND test_id=$2`, tenantID, testID).
		Scan(&r.TenantID, &r.TestID, &r.ConnectionID, &r.State, &r.TaskProtocolSupported, &checks, &r.FailureCode, &r.TriggeredBy, &r.TestedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if json.Unmarshal(checks, &r.Checks) != nil {
		return r, ErrInvalidInput
	}
	return r, nil
}

// Runnable reports whether one connection is enabled, admitted by the frozen
// material and currently connection-tested as passed. New assistant jobs may
// run only through such a connection; existing jobs keep their frozen version
// and are unaffected by any stored configuration change.
func Runnable(ctx context.Context, q Querier, tenantID uuid.UUID, frozen *modelprofile.Profile) (bool, error) {
	if frozen == nil {
		return false, nil
	}
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.model_connections
WHERE tenant_id=$1 AND enabled AND admission_state='admitted' AND admission_profile_reference=$2 AND connection_state='passed')`,
		tenantID, frozen.Reference()).Scan(&exists)
	return exists, err
}

// FreezeForJob runs in the job admission transaction. FOR SHARE orders a
// concurrent edit/disable against admission, while retaining the old envelope.
func FreezeForJob(ctx context.Context, q Querier, tenantID, jobID uuid.UUID, profileReference string) error {
	tag, err := q.Exec(ctx, `INSERT INTO platform.model_job_credentials
(tenant_id,job_id,connection_id,connection_revision,profile_reference,credential_envelope,context_window)
SELECT tenant_id,$2,connection_id,revision,admission_profile_reference,credential_envelope,context_value
FROM platform.model_connections WHERE tenant_id=$1 AND enabled AND admission_state='admitted'
AND admission_profile_reference=$3 AND connection_state='passed' AND context_value IS NOT NULL
ORDER BY created_at,connection_id LIMIT 1 FOR SHARE`, tenantID, jobID, profileReference)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

// CredentialForJob uses the immutable snapshot, never a mutable connection.
// Missing snapshots identify older jobs using the deployment credential.
func CredentialForJob(ctx context.Context, q Querier, sealer CredentialSealer, tenantID, jobID uuid.UUID, profileReference string) ([]byte, bool, error) {
	var connectionID uuid.UUID
	var reference string
	var raw []byte
	err := q.QueryRow(ctx, `SELECT connection_id,profile_reference,credential_envelope
FROM platform.model_job_credentials WHERE tenant_id=$1 AND job_id=$2`, tenantID, jobID).Scan(&connectionID, &reference, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var envelope platformcrypto.Envelope
	if reference != profileReference || json.Unmarshal(raw, &envelope) != nil || sealer == nil {
		return nil, false, ErrSealedCredential
	}
	key, err := sealer.Open(ctx, tenantID, connectionID, envelope)
	if err != nil || len(key) == 0 {
		return nil, false, ErrSealedCredential
	}
	return key, true, nil
}

// ContextForJob returns the immutable user limit, not a later provider maximum.
func ContextForJob(ctx context.Context, q Querier, tenantID, jobID uuid.UUID) (*int, error) {
	var limit *int
	err := q.QueryRow(ctx, `SELECT context_window FROM platform.model_job_credentials WHERE tenant_id=$1 AND job_id=$2`, tenantID, jobID).Scan(&limit)
	if err != nil || limit == nil || *limit < 1024 || *limit > 1000000 {
		return nil, ErrSealedCredential
	}
	return limit, nil
}

// LastTest loads the receipt a connection points at, when still stored.
func LastTest(ctx context.Context, q Querier, tenantID uuid.UUID, lastTestID uuid.NullUUID) (*TestReceipt, error) {
	if !lastTestID.Valid {
		return nil, nil
	}
	receipt, err := GetTest(ctx, q, tenantID, lastTestID.UUID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &receipt, nil
}
