-- +goose Up
SET ROLE schema_owner;
CREATE TABLE platform.source_permission_checks (
 tenant_id uuid NOT NULL,
 check_id uuid NOT NULL,
 source_id uuid NOT NULL,
 source_revision bigint NOT NULL CHECK(source_revision>0),
 credential_revision bigint NOT NULL CHECK(credential_revision>0),
 credential_digest text NOT NULL CHECK(credential_digest ~ '^sha256:[a-f0-9]{64}$'),
 source_scope_digest text NOT NULL CHECK(source_scope_digest ~ '^sha256:[a-f0-9]{64}$'),
 endpoint_digest text NOT NULL CHECK(endpoint_digest ~ '^sha256:[a-f0-9]{64}$'),
 state text NOT NULL CHECK(state IN('passed','failed','unknown')),
 reason text NOT NULL CHECK(reason IN('readonly_scope_verified','invalid_scope','review_unavailable','invalid_review','review_incomplete','excess_permission','read_permission_missing','authentication_failed','review_denied','credential_invalid')),
 checked_at timestamptz NOT NULL,
 valid_until timestamptz,
 report jsonb NOT NULL CHECK(jsonb_typeof(report)='object' AND octet_length(report::text)<=65536),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,check_id),
 FOREIGN KEY(tenant_id,source_id) REFERENCES platform.source_registrations(tenant_id,source_id),
 CHECK((state='passed' AND valid_until IS NOT NULL AND valid_until>checked_at) OR (state<>'passed' AND valid_until IS NULL))
);
CREATE INDEX source_permission_latest ON platform.source_permission_checks(tenant_id,source_id,source_revision,recorded_at DESC,check_id DESC);
ALTER TABLE platform.source_permission_checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.source_permission_checks FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.source_permission_checks
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON platform.source_permission_checks TO api_runtime_role,worker_runtime_role;
GRANT INSERT ON platform.source_permission_checks TO worker_runtime_role;
-- +goose StatementBegin
CREATE FUNCTION platform.guard_source_permission_check_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'source permission checks are immutable' USING ERRCODE='42501'; END $$;
-- +goose StatementEnd
CREATE TRIGGER source_permission_checks_immutable BEFORE UPDATE OR DELETE ON platform.source_permission_checks
 FOR EACH ROW EXECUTE FUNCTION platform.guard_source_permission_check_immutable();
REVOKE ALL ON FUNCTION platform.guard_source_permission_check_immutable() FROM PUBLIC;
RESET ROLE;
