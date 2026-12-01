-- +goose Up
SET ROLE schema_owner;
CREATE TABLE platform.source_connection_materials (
 tenant_id uuid NOT NULL,
 source_id uuid NOT NULL,
 material_id uuid NOT NULL,
 credential_revision bigint NOT NULL CHECK(credential_revision>0),
 auth_ref text NOT NULL CHECK(auth_ref ~ '^openbao://[A-Za-z0-9_./-]+$'),
 endpoint text NOT NULL,
 mode text NOT NULL CHECK(mode IN ('basic','bearer')),
 envelope jsonb NOT NULL CHECK(envelope->>'version'='transit-envelope/v1'),
 source_scope jsonb NOT NULL CHECK(jsonb_typeof(source_scope)='object'),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,source_id,credential_revision),
 UNIQUE(tenant_id,material_id),
 FOREIGN KEY(tenant_id,source_id) REFERENCES platform.source_registrations(tenant_id,source_id)
);
ALTER TABLE platform.source_connection_materials ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.source_connection_materials FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.source_connection_materials
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON platform.source_connection_materials TO api_runtime_role,worker_runtime_role;
GRANT INSERT ON platform.source_connection_materials TO api_runtime_role;
REVOKE UPDATE,DELETE,TRUNCATE ON platform.source_connection_materials FROM PUBLIC,api_runtime_role,worker_runtime_role;
ALTER TABLE platform.source_credential_observations
 DROP CONSTRAINT source_credential_observations_reason_check,
 ADD CONSTRAINT source_credential_observations_reason_check CHECK(reason IN('credential_binding_matched','credential_binding_undeclared','credential_file_unreadable','managed_material_unavailable'));
RESET ROLE;
