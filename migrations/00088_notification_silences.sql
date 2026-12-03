-- +goose Up
SET ROLE schema_owner;
-- Alert silences (C-115/116/117) and source alert-rule links (C-118/119/120)
-- only gate the notification dispatch pass; they never change findings,
-- incidents or historical evidence. Windows are absolute instants so expiry
-- is evaluated by the dispatcher itself, never by a page staying open.
CREATE TABLE platform.notification_silences (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 silence_id uuid NOT NULL,
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128 AND name = btrim(name)),
 cluster_uid text NOT NULL CHECK (char_length(cluster_uid) BETWEEN 1 AND 512 AND cluster_uid = btrim(cluster_uid)),
 namespace text NOT NULL DEFAULT '' CHECK (char_length(namespace) <= 253 AND namespace = btrim(namespace)),
 resource_canonical_id text CHECK (resource_canonical_id IS NULL OR (char_length(resource_canonical_id) BETWEEN 1 AND 512 AND resource_canonical_id = btrim(resource_canonical_id))),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL,
 reason text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 512 AND reason = btrim(reason)),
 status text NOT NULL CHECK (status IN ('active','ended')),
 ended_at timestamptz,
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,silence_id),
 UNIQUE(tenant_id,name),
 CHECK (starts_at < ends_at),
 CHECK ((status = 'ended') = (ended_at IS NOT NULL))
);
CREATE INDEX notification_silences_active ON platform.notification_silences(tenant_id,cluster_uid) WHERE status = 'active';
CREATE TABLE platform.notification_rule_links (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 rule_link_id uuid NOT NULL,
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128 AND name = btrim(name)),
 match_mode text NOT NULL CHECK (match_mode IN ('rule_id','rule_family')),
 rule_identity text NOT NULL CHECK (char_length(rule_identity) BETWEEN 1 AND 512 AND rule_identity = btrim(rule_identity)),
 cluster_uid text NOT NULL CHECK (char_length(cluster_uid) BETWEEN 1 AND 512 AND cluster_uid = btrim(cluster_uid)),
 namespace text NOT NULL DEFAULT '' CHECK (char_length(namespace) <= 253 AND namespace = btrim(namespace)),
 resource_canonical_id text CHECK (resource_canonical_id IS NULL OR (char_length(resource_canonical_id) BETWEEN 1 AND 512 AND resource_canonical_id = btrim(resource_canonical_id))),
 status text NOT NULL CHECK (status IN ('active','disabled')),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,rule_link_id),
 UNIQUE(tenant_id,name)
);
CREATE INDEX notification_rule_links_disabled ON platform.notification_rule_links(tenant_id,cluster_uid) WHERE status = 'disabled';
-- Append-only suppression trace: one row for the first dispatch decision a
-- given silence or disabled rule link makes for a (incident, route) pair.
-- Rows never satisfy the delivery dedupe predicate, so a pending notification
-- is still dispatched after the window ends or the link is re-enabled.
CREATE TABLE platform.notification_suppressions (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 suppression_id uuid NOT NULL,
 silence_id uuid,
 rule_link_id uuid,
 incident_id uuid NOT NULL,
 route_id uuid NOT NULL,
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,suppression_id),
 FOREIGN KEY(tenant_id,silence_id) REFERENCES platform.notification_silences(tenant_id,silence_id),
 FOREIGN KEY(tenant_id,rule_link_id) REFERENCES platform.notification_rule_links(tenant_id,rule_link_id),
 FOREIGN KEY(tenant_id,route_id) REFERENCES platform.notification_routes(tenant_id,route_id),
 CHECK ((silence_id IS NULL) <> (rule_link_id IS NULL)),
 UNIQUE(tenant_id,incident_id,route_id,silence_id),
 UNIQUE(tenant_id,incident_id,route_id,rule_link_id)
);
CREATE INDEX notification_suppressions_pair ON platform.notification_suppressions(tenant_id,incident_id,route_id);
ALTER TABLE platform.notification_silences ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_silences FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_silences
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.notification_rule_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_rule_links FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_rule_links
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.notification_suppressions ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_suppressions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_suppressions
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT,INSERT,UPDATE ON platform.notification_silences,platform.notification_rule_links TO api_runtime_role;
GRANT SELECT ON platform.notification_silences,platform.notification_rule_links TO worker_runtime_role;
GRANT SELECT ON platform.notification_suppressions TO api_runtime_role,worker_runtime_role;
GRANT INSERT ON platform.notification_suppressions TO worker_runtime_role;
RESET ROLE;
