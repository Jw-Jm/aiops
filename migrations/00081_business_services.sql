-- +goose Up
SET ROLE schema_owner;

-- Business ownership is separate from discovered Kubernetes Service objects.
-- Resource and member labels are snapshots: later deletion/renaming must not
-- transfer an association to another object sharing its display name.
CREATE TABLE platform.business_services (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 service_id uuid NOT NULL,
 cluster_uid text NOT NULL,
 namespace_scope text[] NOT NULL CHECK(cardinality(namespace_scope) BETWEEN 1 AND 100 AND array_position(namespace_scope,NULL) IS NULL),
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128 AND name = btrim(name)),
 environment text NOT NULL CHECK (char_length(environment) BETWEEN 1 AND 128 AND environment = btrim(environment)),
 team text NOT NULL CHECK (char_length(team) BETWEEN 1 AND 128 AND team = btrim(team)),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 created_by text NOT NULL,
 updated_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,service_id),
 FOREIGN KEY(tenant_id,cluster_uid) REFERENCES platform.cluster_registrations(tenant_id,cluster_uid)
);
CREATE TABLE platform.business_service_resources (
 tenant_id uuid NOT NULL,
 service_id uuid NOT NULL,
 canonical_id text NOT NULL,
 namespace text NOT NULL,
 name text NOT NULL,
 kind text NOT NULL,
 PRIMARY KEY(tenant_id,service_id,canonical_id),
 FOREIGN KEY(tenant_id,service_id) REFERENCES platform.business_services(tenant_id,service_id)
);
CREATE INDEX business_service_resource_lookup ON platform.business_service_resources(tenant_id,canonical_id,service_id);
CREATE TABLE platform.business_service_members (
 tenant_id uuid NOT NULL,
 service_id uuid NOT NULL,
 user_id uuid NOT NULL,
 display_name text NOT NULL,
 PRIMARY KEY(tenant_id,service_id,user_id),
 FOREIGN KEY(tenant_id,service_id) REFERENCES platform.business_services(tenant_id,service_id),
 FOREIGN KEY(tenant_id,user_id) REFERENCES identity.accounts(tenant_id,user_id)
);
CREATE TABLE platform.business_service_revisions (
 tenant_id uuid NOT NULL,
 service_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object'),
 recorded_by text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,service_id,revision),
 FOREIGN KEY(tenant_id,service_id) REFERENCES platform.business_services(tenant_id,service_id)
);

ALTER TABLE platform.business_services ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.business_services FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.business_services
 USING(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.business_service_resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.business_service_resources FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.business_service_resources
 USING(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.business_service_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.business_service_members FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.business_service_members
 USING(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.business_service_revisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.business_service_revisions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.business_service_revisions
 USING(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT,INSERT,UPDATE ON platform.business_services TO api_runtime_role;
GRANT SELECT,INSERT,DELETE ON platform.business_service_resources,platform.business_service_members TO api_runtime_role;
GRANT SELECT ON platform.business_services,platform.business_service_resources,platform.business_service_members TO worker_runtime_role;
GRANT SELECT,INSERT ON platform.business_service_revisions TO api_runtime_role;
GRANT SELECT ON platform.business_service_revisions TO worker_runtime_role;

-- +goose StatementBegin
CREATE FUNCTION platform.guard_business_service_revision_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'business service revisions are immutable' USING ERRCODE='42501';
END $$;
-- +goose StatementEnd
CREATE TRIGGER business_service_revisions_immutable BEFORE UPDATE OR DELETE ON platform.business_service_revisions
 FOR EACH ROW EXECUTE FUNCTION platform.guard_business_service_revision_immutable();
REVOKE ALL ON FUNCTION platform.guard_business_service_revision_immutable() FROM PUBLIC;

-- Do not grant operators a general account inventory or identity-table access.
-- Callers first authorize every selected resource in their transaction. The
-- fixed projection exposes only active operators covering all its namespaces,
-- and uses the existing account -> grant shared-lock authority fence.
-- +goose StatementBegin
CREATE FUNCTION identity.business_service_members(
 p_tenant uuid,p_cluster text,p_namespaces text[],p_users uuid[],p_after uuid,p_limit integer
) RETURNS TABLE(user_id uuid,display_name text)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
 IF p_tenant IS NULL OR p_tenant IS DISTINCT FROM NULLIF(current_setting('app.tenant_id',true),'')::uuid
    OR p_cluster IS NULL OR p_cluster = '' OR p_namespaces IS NULL
    OR cardinality(p_namespaces) NOT BETWEEN 1 AND 100 OR array_position(p_namespaces,NULL) IS NOT NULL
    OR p_limit IS NULL OR p_limit NOT BETWEEN 1 AND 101 THEN
   RETURN;
 END IF;
 RETURN QUERY
 SELECT a.user_id,a.display_name
 FROM identity.accounts a
 JOIN LATERAL platform.native_operator_scope_shared(p_tenant,a.user_id) g ON true
 WHERE a.tenant_id=p_tenant AND a.status='active'
   AND (p_users IS NULL OR a.user_id=ANY(p_users))
   AND (p_after IS NULL OR a.user_id>p_after)
   AND g.scope->'clusterUids' ? p_cluster
   AND (jsonb_array_length(g.scope->'namespaces')=0 OR NOT EXISTS(
     SELECT 1 FROM unnest(p_namespaces) ns WHERE ns='' OR NOT (g.scope->'namespaces' ? ns)))
 ORDER BY a.user_id LIMIT p_limit;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION identity.business_service_members(uuid,text,text[],uuid[],uuid,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.business_service_members(uuid,text,text[],uuid[],uuid,integer) TO api_runtime_role;

RESET ROLE;
