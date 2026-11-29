-- +goose Up
SET ROLE schema_owner;

-- P5-03 model service management: the four user-facing fields plus explicitly
-- separated connection, admission and selection states. The API key is stored
-- only as a Transit envelope (see internal/modelconnection); no plaintext,
-- digest-of-plaintext-only column or echo path exists here. Admission columns
-- are a projection of the deployment-frozen admitted material: a row can never
-- manufacture admission evidence from a successful connection test.
CREATE TABLE platform.model_connections (
  tenant_id uuid NOT NULL REFERENCES platform.tenants (tenant_id),
  connection_id uuid NOT NULL,
  base_url text NOT NULL CHECK (base_url ~ '^https?://[^/?#@]+/v1$'),
  model_id text NOT NULL CHECK (char_length(model_id) BETWEEN 1 AND 128
    AND model_id ~ '^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$'),
  context_value integer CHECK (context_value IS NULL OR context_value BETWEEN 1024 AND 1000000),
  context_source text NOT NULL DEFAULT 'administrator_entered'
    CHECK (context_source IN ('provider_reported', 'administrator_entered')),
  provider_reported_max integer CHECK (provider_reported_max IS NULL OR provider_reported_max BETWEEN 1024 AND 1000000),
  credential_envelope jsonb NOT NULL CHECK (jsonb_typeof(credential_envelope) = 'object'
    AND (credential_envelope->>'version') = 'transit-envelope/v1'),
  credential_revision bigint NOT NULL DEFAULT 1 CHECK (credential_revision > 0),
  enabled boolean NOT NULL DEFAULT false,
  connection_state text NOT NULL DEFAULT 'untested'
    CHECK (connection_state IN ('untested', 'passed', 'failed', 'unknown')),
  connection_checked_at timestamptz,
  connection_failure_code text CHECK (connection_failure_code IS NULL OR connection_failure_code IN (
    'unreachable', 'authentication_failed', 'model_missing', 'protocol_unsupported', 'timeout', 'context_exceeded')),
  last_test_id uuid,
  admission_state text NOT NULL DEFAULT 'unknown'
    CHECK (admission_state IN ('admitted', 'pending', 'unknown', 'rejected')),
  admission_evidence_digest text CHECK (admission_evidence_digest IS NULL
    OR admission_evidence_digest ~ '^sha256:[0-9a-f]{64}$'),
  admission_profile_reference text CHECK (admission_profile_reference IS NULL OR (
    char_length(admission_profile_reference) BETWEEN 73 AND 256
    AND admission_profile_reference ~ '^[A-Za-z0-9][A-Za-z0-9._/-]{0,95}@sha256:[a-f0-9]{64}$')),
  admission_evaluated_at timestamptz,
  created_by text NOT NULL CHECK (char_length(created_by) BETWEEN 1 AND 512),
  updated_by text NOT NULL CHECK (char_length(updated_by) BETWEEN 1 AND 512),
  revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (tenant_id, connection_id),
  UNIQUE (tenant_id, base_url, model_id),
  -- Only admitted material may carry a frozen profile reference; everything
  -- else must stay reference-free so a saved row cannot look runnable.
  CHECK ((admission_state = 'admitted'
            AND admission_evidence_digest IS NOT NULL
            AND admission_profile_reference IS NOT NULL
            AND admission_evaluated_at IS NOT NULL)
         OR (admission_state <> 'admitted' AND admission_profile_reference IS NULL))
);

CREATE TABLE platform.model_connection_tests (
  tenant_id uuid NOT NULL REFERENCES platform.tenants (tenant_id),
  test_id uuid NOT NULL,
  connection_id uuid NOT NULL,
  connection_state text NOT NULL CHECK (connection_state IN ('passed', 'failed', 'unknown')),
  protocol_detected text NOT NULL CHECK (protocol_detected = 'openai_compatible'),
  task_protocol_supported boolean,
  checks jsonb NOT NULL CHECK (jsonb_typeof(checks) = 'array' AND jsonb_array_length(checks) BETWEEN 1 AND 5),
  failure_code text CHECK (failure_code IS NULL OR failure_code IN (
    'unreachable', 'authentication_failed', 'model_missing', 'protocol_unsupported', 'timeout', 'context_exceeded')),
  triggered_by text NOT NULL CHECK (char_length(triggered_by) BETWEEN 1 AND 512),
  tested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (tenant_id, test_id),
  FOREIGN KEY (tenant_id, connection_id) REFERENCES platform.model_connections (tenant_id, connection_id)
);

CREATE INDEX model_connections_selection ON platform.model_connections
  (tenant_id, enabled, admission_state, admission_profile_reference);
CREATE INDEX model_connection_tests_recent ON platform.model_connection_tests
  (tenant_id, connection_id, tested_at DESC);

ALTER TABLE platform.model_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.model_connections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.model_connections
 USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
 WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
ALTER TABLE platform.model_connection_tests ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.model_connection_tests FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.model_connection_tests
 USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
 WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON platform.model_connections TO api_runtime_role;
GRANT SELECT ON platform.model_connections TO worker_runtime_role;
GRANT SELECT, INSERT ON platform.model_connection_tests TO api_runtime_role;

-- Test receipts are immutable evidence: only inserts are allowed, so a stored
-- result can never be rewritten to make an earlier failure disappear.
-- +goose StatementBegin
CREATE FUNCTION platform.guard_model_test_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'model connection test receipts are immutable' USING ERRCODE = '42501';
END $$;
-- +goose StatementEnd
CREATE TRIGGER model_connection_tests_immutable BEFORE UPDATE OR DELETE ON platform.model_connection_tests
  FOR EACH ROW EXECUTE FUNCTION platform.guard_model_test_immutable();
REVOKE ALL ON FUNCTION platform.guard_model_test_immutable() FROM PUBLIC;

-- The native step-up challenge operation set gains model administration so the
-- four-field writes and the test action can require fresh re-verification.
ALTER TABLE identity.step_up_challenges DROP CONSTRAINT step_up_challenges_operation_check;
ALTER TABLE identity.step_up_challenges ADD CONSTRAINT step_up_challenges_operation_check CHECK (operation IN (
  'command_execution', 'user_administration', 'mfa_enrollment', 'mfa_reset',
  'recovery_code_regenerate', 'source_administration', 'cluster_administration',
  'registry_administration', 'execution_profile_administration', 'model_administration'
));

RESET ROLE;
