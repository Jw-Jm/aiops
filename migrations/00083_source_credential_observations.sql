-- +goose Up
SET ROLE schema_owner;
CREATE TABLE platform.source_credential_observations (
 tenant_id uuid NOT NULL,
 observation_id uuid NOT NULL,
 source_id uuid NOT NULL,
 source_revision bigint NOT NULL CHECK(source_revision>0),
 credential_revision bigint NOT NULL CHECK(credential_revision>0),
 auth_ref text NOT NULL CHECK(auth_ref ~ '^openbao://[A-Za-z0-9_./-]+$'),
 material_digest text NOT NULL CHECK(material_digest ~ '^sha256:[a-f0-9]{64}$'),
 state text NOT NULL CHECK(state IN('verified','undeclared','unavailable')),
 reason text NOT NULL CHECK(reason IN('credential_binding_matched','credential_binding_undeclared','credential_file_unreadable')),
 observed_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,observation_id),
 FOREIGN KEY(tenant_id,source_id) REFERENCES platform.source_registrations(tenant_id,source_id)
);
CREATE INDEX source_credential_latest ON platform.source_credential_observations(tenant_id,source_id,observed_at DESC);
ALTER TABLE platform.source_credential_observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.source_credential_observations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.source_credential_observations
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON platform.source_credential_observations TO api_runtime_role,worker_runtime_role;
GRANT INSERT ON platform.source_credential_observations TO worker_runtime_role;
-- +goose StatementBegin
CREATE FUNCTION platform.guard_source_credential_observation_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'source credential observations are immutable' USING ERRCODE='42501'; END $$;
-- +goose StatementEnd
CREATE TRIGGER source_credential_observations_immutable BEFORE UPDATE OR DELETE ON platform.source_credential_observations
 FOR EACH ROW EXECUTE FUNCTION platform.guard_source_credential_observation_immutable();
REVOKE ALL ON FUNCTION platform.guard_source_credential_observation_immutable() FROM PUBLIC;
RESET ROLE;
