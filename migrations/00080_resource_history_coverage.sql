-- +goose Up
SET ROLE schema_owner;
-- Old transition rows remain readable, but cannot attest continuous coverage.
ALTER TABLE platform.resource_observation_coverage
 ADD COLUMN collector_id uuid,
 ADD COLUMN source_scope_digest text,
 ADD COLUMN last_probe_at timestamptz,
 ADD COLUMN checkpoint_kind text NOT NULL DEFAULT 'legacy'
 CHECK(checkpoint_kind IN('legacy','state','heartbeat','stop')),
 ADD CONSTRAINT resource_coverage_proof_identity CHECK(
  checkpoint_kind='legacy' OR (collector_id IS NOT NULL AND source_scope_digest ~ '^sha256:[a-f0-9]{64}$')
 );
CREATE INDEX resource_coverage_source_window ON platform.resource_observation_coverage(tenant_id,source_id,observed_at);
-- The epoch is created by the first authorized producer, at database time.
-- It proves storage history only, not coverage of external detectors.
CREATE TABLE platform.history_recording_origins (
 tenant_id uuid PRIMARY KEY REFERENCES platform.tenants(tenant_id),
 recording_started_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE platform.history_recording_origins ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.history_recording_origins FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.history_recording_origins USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid) WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON platform.history_recording_origins TO api_runtime_role,worker_runtime_role;
GRANT INSERT(tenant_id) ON platform.history_recording_origins TO worker_runtime_role;
RESET ROLE;
