package httpapi

import (
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"ops-platform/internal/finding"
	"ops-platform/internal/graph"
	"time"
)

const incidentSeveritySQL = `(SELECT COALESCE((array_agg(f.payload->>'severity' ORDER BY CASE f.payload->>'severity' WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 WHEN 'info' THEN 2 ELSE 3 END))[1],'unknown') FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=t.tenant_id AND l.incident_id=t.incident_id)`

func sp05ListSQL(kind string, tenant uuid.UUID, cluster, after string, scope graph.Scope, limit int, r *http.Request) (string, []any, error) {
	q := r.URL.Query()
	if after != "" {
		if _, err := uuid.Parse(after); err != nil {
			return "", nil, finding.ErrInvalid
		}
	}
	var from, to *time.Time
	clockNames := []string{"observedFrom", "observedTo"}
	if kind == "incidents" {
		clockNames = []string{"openedFrom", "openedTo"}
	}
	for n, key := range clockNames {
		if value := q.Get(key); value != "" {
			clock, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				return "", nil, finding.ErrInvalid
			}
			if n == 0 {
				from = &clock
			} else {
				to = &clock
			}
		}
	}
	if from != nil && to != nil && from.After(*to) {
		return "", nil, finding.ErrInvalid
	}
	if value := q.Get("incidentId"); value != "" {
		if _, err := uuid.Parse(value); err != nil {
			return "", nil, finding.ErrInvalid
		}
	}
	// Authorization grants cover the whole cluster. A saved analytics result
	// instead carries an explicit selection of namespaces plus cluster objects.
	namespaceVisible := func(alias string) string {
		if q.Has("assistantQueryResultId") {
			return fmt.Sprintf("(($4 AND %s.namespace='') OR %s.namespace=ANY($5::text[]))", alias, alias)
		}
		return fmt.Sprintf("($4 OR %s.namespace=ANY($5::text[]))", alias)
	}
	table, id, state, payload, clock := "finding.records", "finding_id", "lifecycle_state", "t.payload", "t.observed_at"
	args := []any{tenant, cluster, after, scope.ClusterScoped, scope.Namespaces, q.Get("state"), q.Get("resourceCanonicalId"), limit + 1, q.Get("severity"), from, to}
	extra := ` AND ($9='' OR t.payload->>'severity'=$9) AND ($12='' OR EXISTS(SELECT 1 FROM incident.finding_links l WHERE l.tenant_id=t.tenant_id AND l.finding_id=t.finding_id AND l.incident_id::text=$12)) AND ($13='' OR EXISTS(SELECT 1 FROM platform.source_registrations s WHERE s.tenant_id=t.tenant_id AND s.source_id=t.source_id AND s.source_type=$13))`
	if kind == "incidents" {
		table, id, state, clock = "incident.records", "incident_id", "state", "t.created_at"
		severity := incidentSeveritySQL
		payload = `jsonb_build_object('schemaVersion','incident/v2','tenantId',t.tenant_id,'incidentId',t.incident_id,'state',t.state,'revision',t.revision,'severity',` + severity + `,'title',COALESCE((SELECT f.payload->>'normalizedSymptom' FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=t.tenant_id AND l.incident_id=t.incident_id ORDER BY f.finding_id LIMIT 1),t.resource_canonical_id),'rcaStatus',CASE WHEN t.current_rca_revision>0 THEN 'unverified' ELSE 'unresolved' END,'currentRcaRevision',t.current_rca_revision,'resourceCanonicalId',t.resource_canonical_id,'namespace',t.namespace,'clusterUid',t.cluster_uid,'fingerprint',t.fingerprint,'policyVersion',t.policy_version,'assigneeSubject',COALESCE(t.assignee_subject,''),'assignedAt',t.assigned_at,'createdAt',t.created_at,'updatedAt',t.updated_at)`
		extra = ` AND ($9='' OR ` + severity + `=$9) AND ($12='' OR COALESCE((SELECT v.result->'result'->>'status' FROM incident.rca_revisions v WHERE v.tenant_id=t.tenant_id AND v.incident_id=t.incident_id AND v.revision=t.current_rca_revision),'unresolved')=$12) AND NOT EXISTS(SELECT 1 FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=t.tenant_id AND l.incident_id=t.incident_id AND NOT ` + namespaceVisible("f") + `)`
		args = append(args, q.Get("rcaStatus"))
	} else {
		args = append(args, q.Get("incidentId"), q.Get("sourceSystem"))
	}
	resourcesIndex := len(args) + 1
	if q.Has("businessServiceId") {
		service, ok := r.Context().Value(businessServiceFilterKey{}).(*businessServiceFilter)
		if !ok || service == nil {
			return "", nil, finding.ErrInvalid
		}
		args = append(args, service.CanonicalIDs)
		extra += fmt.Sprintf(" AND t.resource_canonical_id=ANY($%d::text[])", len(args))
		resourcesIndex = len(args) + 1
	}
	args = append(args, scope.Resources)
	extra += fmt.Sprintf(" AND (COALESCE(cardinality($%d::text[]),0)=0 OR t.resource_canonical_id=ANY($%d::text[]))", resourcesIndex, resourcesIndex)
	if kind == "incidents" {
		extra += fmt.Sprintf(" AND NOT EXISTS(SELECT 1 FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=t.tenant_id AND l.incident_id=t.incident_id AND NOT (COALESCE(cardinality($%d::text[]),0)=0 OR f.resource_canonical_id=ANY($%d::text[])))", resourcesIndex, resourcesIndex)
	}
	if q.Has("assistantQueryResultId") {
		if q.Has("namespace") {
			args = append(args, q.Get("namespace"))
			extra += fmt.Sprintf(" AND t.namespace=$%d", len(args))
		}
		if kind == "findings" {
			clock = "(t.payload->>'startsAt')::timestamptz"
			extra += " AND t.schema_version='finding-envelope/v2' AND t.payload->>'timeReliable'='true'"
		}
		// Analytics windows are half open; preserve that boundary on a drill.
		extra += " AND ($11::timestamptz IS NULL OR " + clock + "<$11)"
	}
	sql := fmt.Sprintf(`SELECT t.%s,%s FROM %s t WHERE t.tenant_id=$1 AND t.cluster_uid=$2 AND ($3='' OR t.%s::text>$3) AND %s AND ($6='' OR t.%s=$6) AND ($7='' OR t.resource_canonical_id=$7) AND ($10::timestamptz IS NULL OR %s>=$10) AND ($11::timestamptz IS NULL OR %s<=$11)%s ORDER BY t.%s LIMIT $8`, id, payload, table, id, namespaceVisible("t"), state, clock, clock, extra, id)
	return sql, args, nil
}
