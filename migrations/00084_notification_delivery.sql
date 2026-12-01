-- +goose Up
SET ROLE schema_owner;
CREATE TABLE platform.notification_channels (
 tenant_id uuid NOT NULL REFERENCES platform.tenants(tenant_id),
 channel_id uuid NOT NULL,
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128 AND name = btrim(name)),
 kind text NOT NULL CHECK (kind = 'webhook'),
 endpoint_envelope jsonb NOT NULL CHECK (jsonb_typeof(endpoint_envelope) = 'object'
   AND (endpoint_envelope->>'version') = 'transit-envelope/v1'),
 endpoint_digest text NOT NULL CHECK (endpoint_digest ~ '^sha256:[a-f0-9]{64}$'),
 status text NOT NULL CHECK (status IN ('active','disabled')),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,channel_id),
 UNIQUE(tenant_id,name)
);
CREATE TABLE platform.notification_routes (
 tenant_id uuid NOT NULL,
 route_id uuid NOT NULL,
 service_id uuid NOT NULL,
 channel_id uuid NOT NULL,
 severity text[] NOT NULL CHECK(cardinality(severity) BETWEEN 1 AND 3
   AND array_position(severity,NULL) IS NULL
   AND severity <@ ARRAY['critical','warning','info']::text[]
   AND ARRAY['critical','warning','info']::text[] && severity),
 status text NOT NULL CHECK (status IN ('active','disabled')),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,route_id),
 UNIQUE(tenant_id,service_id,channel_id),
 FOREIGN KEY(tenant_id,channel_id) REFERENCES platform.notification_channels(tenant_id,channel_id),
 FOREIGN KEY(tenant_id,service_id) REFERENCES platform.business_services(tenant_id,service_id)
);
CREATE TABLE platform.notification_deliveries (
 tenant_id uuid NOT NULL,
 delivery_id uuid NOT NULL,
 channel_id uuid NOT NULL,
 route_id uuid,
 service_id uuid,
 incident_id uuid,
 kind text NOT NULL CHECK (kind IN ('incident_open','controlled_test')),
 state text NOT NULL CHECK (state IN ('pending','delivered','failed','unknown')),
 attempt bigint NOT NULL CHECK (attempt > 0),
 response_status int,
 response_summary text NOT NULL CHECK (char_length(response_summary) <= 512),
 dispatched_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,delivery_id),
 FOREIGN KEY(tenant_id,channel_id) REFERENCES platform.notification_channels(tenant_id,channel_id),
 FOREIGN KEY(tenant_id,route_id) REFERENCES platform.notification_routes(tenant_id,route_id),
 FOREIGN KEY(tenant_id,service_id) REFERENCES platform.business_services(tenant_id,service_id)
);
CREATE INDEX notification_deliveries_recent ON platform.notification_deliveries(tenant_id,recorded_at DESC,delivery_id DESC);
CREATE UNIQUE INDEX notification_deliveries_incident_dedupe ON platform.notification_deliveries(tenant_id,incident_id,route_id) WHERE kind = 'incident_open';
ALTER TABLE platform.notification_channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_channels FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_channels
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.notification_routes ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_routes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_routes
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
ALTER TABLE platform.notification_deliveries ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.notification_deliveries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform.notification_deliveries
 USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON platform.notification_channels,platform.notification_routes,platform.notification_deliveries TO api_runtime_role,worker_runtime_role;
GRANT INSERT,UPDATE ON platform.notification_channels,platform.notification_routes TO api_runtime_role;
GRANT INSERT,UPDATE ON platform.notification_deliveries TO api_runtime_role,worker_runtime_role;
RESET ROLE;
