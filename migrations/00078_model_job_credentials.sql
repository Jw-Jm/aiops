-- +goose Up
SET ROLE schema_owner;
-- Freeze encrypted credentials at admission; later edits affect only new work.
CREATE TABLE platform.model_job_credentials (
  tenant_id uuid NOT NULL,
  job_id uuid NOT NULL,
  connection_id uuid NOT NULL,
  connection_revision bigint NOT NULL CHECK (connection_revision > 0),
  profile_reference text NOT NULL,
  credential_envelope jsonb NOT NULL CHECK (jsonb_typeof(credential_envelope) = 'object'),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (tenant_id, job_id),
  FOREIGN KEY (tenant_id, job_id) REFERENCES investigation.jobs (tenant_id, job_id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, connection_id) REFERENCES platform.model_connections (tenant_id, connection_id)
);
ALTER TABLE platform.model_job_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.model_job_credentials FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.model_job_credentials
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT ON platform.model_job_credentials TO api_runtime_role;
CREATE TRIGGER model_job_credentials_immutable BEFORE UPDATE ON platform.model_job_credentials
  FOR EACH ROW EXECUTE FUNCTION platform.guard_model_test_immutable();
RESET ROLE;
