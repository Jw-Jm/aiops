-- +goose Up
SET ROLE schema_owner;
-- L12 controlled job templates. The template row is the working identity; every
-- revision appends an immutable version snapshot. Command text is never stored:
-- the server composes it from the enumerated kind, so no free-form shell can enter.
CREATE TABLE platform.job_templates (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 template_id uuid NOT NULL,
 cluster_uid text NOT NULL CHECK (length(cluster_uid) BETWEEN 1 AND 512),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
 kind text NOT NULL CHECK (kind IN ('logs','describe')),
 namespace text NOT NULL CHECK (length(namespace) BETWEEN 1 AND 63),
 latest_version integer NOT NULL DEFAULT 1 CHECK (latest_version >= 1),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision >= 1),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (tenant_id, template_id),
 UNIQUE (tenant_id, cluster_uid, name),
 FOREIGN KEY (tenant_id, cluster_uid) REFERENCES platform.cluster_registrations(tenant_id,cluster_uid)
);
CREATE TABLE platform.job_template_versions (
 tenant_id uuid NOT NULL,
 template_id uuid NOT NULL,
 version integer NOT NULL CHECK (version >= 1),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
 kind text NOT NULL CHECK (kind IN ('logs','describe')),
 namespace text NOT NULL CHECK (length(namespace) BETWEEN 1 AND 63),
 status text NOT NULL CHECK (status IN ('draft','published')),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (tenant_id, template_id, version),
 FOREIGN KEY (tenant_id, template_id) REFERENCES platform.job_templates(tenant_id,template_id)
);
-- Historical bindings stay stable: a published version row can never change.
-- +goose StatementBegin
CREATE FUNCTION platform.job_template_versions_append_only() RETURNS trigger AS $$
BEGIN
 RAISE EXCEPTION 'job template versions are append-only';
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER job_template_versions_append_only
 BEFORE UPDATE OR DELETE ON platform.job_template_versions
 FOR EACH ROW EXECUTE FUNCTION platform.job_template_versions_append_only();
ALTER TABLE platform.job_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.job_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.job_templates
 USING (tenant_id = current_setting('app.tenant_id')::uuid);
ALTER TABLE platform.job_template_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.job_template_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.job_template_versions
 USING (tenant_id = current_setting('app.tenant_id')::uuid);
GRANT SELECT ON platform.job_templates,platform.job_template_versions TO api_runtime_role,worker_runtime_role;
GRANT INSERT,UPDATE ON platform.job_templates TO api_runtime_role;
GRANT INSERT ON platform.job_template_versions TO api_runtime_role;
RESET ROLE;
