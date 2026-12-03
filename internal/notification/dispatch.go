package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	"ops-platform/internal/persistence"
)

type notificationPayload struct {
	SchemaVersion       string `json:"schemaVersion"`
	Kind                string `json:"kind"`
	ServiceID           string `json:"serviceId,omitempty"`
	IncidentID          string `json:"incidentId,omitempty"`
	Severity            string `json:"severity,omitempty"`
	ResourceCanonicalID string `json:"resourceCanonicalId,omitempty"`
	Attempt             int64  `json:"attempt"`
	OccurredAt          string `json:"occurredAt"`
}

type dispatchOutcome struct {
	State           string
	ResponseStatus  *int
	ResponseSummary string
}

// classify keeps unknown outcomes honest: a timeout means the receiver may or
// may not have processed the notification, so it is never reported as failed
// or delivered. Summaries carry status and error class only; endpoints and
// their secrets never appear in receipts.
func classify(response *http.Response, err error) dispatchOutcome {
	if err != nil {
		if strings.Contains(err.Error(), "egress policy") {
			return dispatchOutcome{State: "failed", ResponseSummary: "endpoint outside the allowed egress ranges"}
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "Client.Timeout") {
			return dispatchOutcome{State: "unknown", ResponseSummary: "timeout: outcome not confirmed by receiver"}
		}
		return dispatchOutcome{State: "failed", ResponseSummary: "unreachable: " + errClass(err)}
	}
	status := response.StatusCode
	response.Body.Close()
	outcome := dispatchOutcome{ResponseStatus: &status, ResponseSummary: fmt.Sprintf("http %d", status)}
	if status >= 200 && status < 300 {
		outcome.State = "delivered"
	} else {
		outcome.State = "failed"
	}
	return outcome
}

func errClass(err error) string {
	message := err.Error()
	for _, class := range []string{"x509", "tls", "certificate", "dial", "reset", "refused", "no such host"} {
		if strings.Contains(message, class) {
			return class
		}
	}
	return "request error"
}

func (service *Service) post(ctx context.Context, endpoint string, payload notificationPayload) dispatchOutcome {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < service.client.Timeout+2*time.Second {
		return dispatchOutcome{State: "failed", ResponseSummary: "request not sent: insufficient completion budget"}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return dispatchOutcome{State: "failed", ResponseSummary: "payload build failed"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return dispatchOutcome{State: "failed", ResponseSummary: "request build failed"}
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := service.client.Do(request)
	return classify(response, err)
}

// insertReceipt records one claimed attempt; the unique index is a final
// integrity check, not a substitute for claiming before the network request.
func insertReceipt(ctx context.Context, tx pgx.Tx, delivery Delivery) error {
	_, err := tx.Exec(ctx, `INSERT INTO platform.notification_deliveries(tenant_id,delivery_id,channel_id,route_id,service_id,incident_id,kind,state,attempt,response_status,response_summary,dispatched_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		delivery.TenantID, delivery.DeliveryID, delivery.ChannelID, delivery.RouteID, delivery.ServiceID, delivery.IncidentID, delivery.Kind, delivery.State, delivery.Attempt, delivery.ResponseStatus, delivery.ResponseSummary, delivery.DispatchedAt)
	return err
}

func (service *Service) activeChannelEndpoint(ctx context.Context, tx pgx.Tx, tenant, channelID uuid.UUID) (string, error) {
	var envelope []byte
	var status string
	err := tx.QueryRow(ctx, `SELECT endpoint_envelope,status FROM platform.notification_channels WHERE tenant_id=$1 AND channel_id=$2`, tenant, channelID).Scan(&envelope, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if status != "active" {
		return "", ErrConflict
	}
	return service.openEndpointEnvelope(ctx, tenant, channelID, envelope)
}

// ControlledTest dispatches one explicit notification through the channel so
// operators verify routing against an isolated receiver before relying on it.
func (service *Service) ControlledTest(ctx context.Context, actor auth.RequestContext, channelID uuid.UUID) (Delivery, error) {
	if channelID == uuid.Nil {
		return Delivery{}, ErrInvalidInput
	}
	delivery := Delivery{TenantID: actor.TenantID, DeliveryID: uuid.Must(uuid.NewV7()), ChannelID: channelID, Kind: "controlled_test", Attempt: 1}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		endpoint, err := service.activeChannelEndpoint(ctx, tx, actor.TenantID, channelID)
		if err != nil {
			return err
		}
		outcome := service.post(ctx, endpoint, notificationPayload{SchemaVersion: "ops-notification/v1", Kind: delivery.Kind, Attempt: 1, OccurredAt: service.now().UTC().Format(time.RFC3339Nano)})
		delivery.State, delivery.ResponseStatus, delivery.ResponseSummary = outcome.State, outcome.ResponseStatus, outcome.ResponseSummary
		delivery.DispatchedAt = service.now().UTC()
		if err := insertReceipt(ctx, tx, delivery); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_channel.tested", EntityKind: "notification_channel", EntityID: channelID, Subject: actor.Subject, Payload: map[string]any{"state": outcome.State}})
		return err
	})
	if err != nil {
		return Delivery{}, err
	}
	return delivery, nil
}

const incidentSeverityExpr = `COALESCE((SELECT f.payload->>'severity' FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=i.tenant_id AND l.incident_id=i.incident_id AND f.lifecycle_state='firing' ORDER BY CASE f.payload->>'severity' WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 WHEN 'info' THEN 2 ELSE 3 END LIMIT 1),'unknown')`

// Retry re-dispatches an existing receipt as a new attempt; unknown outcomes
// stay unknown until an attempt actually confirms them.
func (service *Service) Retry(ctx context.Context, actor auth.RequestContext, deliveryID uuid.UUID) (Delivery, error) {
	if deliveryID == uuid.Nil {
		return Delivery{}, ErrInvalidInput
	}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		var envelope []byte
		var routeID, serviceID, incidentID *uuid.UUID
		var channelID uuid.UUID
		var kind string
		var attempt int64
		err := tx.QueryRow(ctx, `SELECT d.channel_id,d.route_id,d.service_id,d.incident_id,d.kind,d.attempt,c.endpoint_envelope FROM platform.notification_deliveries d JOIN platform.notification_channels c ON c.tenant_id=d.tenant_id AND c.channel_id=d.channel_id WHERE d.tenant_id=$1 AND d.delivery_id=$2 FOR UPDATE OF d`, actor.TenantID, deliveryID).Scan(&channelID, &routeID, &serviceID, &incidentID, &kind, &attempt, &envelope)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		endpoint, err := service.activeChannelEndpoint(ctx, tx, actor.TenantID, channelID)
		if err != nil {
			return err
		}
		severity, canonical := "", ""
		if incidentID != nil {
			if routeID == nil || serviceID == nil {
				return ErrConflict
			}
			if err := tx.QueryRow(ctx, `SELECT i.resource_canonical_id,`+incidentSeverityExpr+notificationTargetFrom+` AND i.incident_id=$2 AND r.route_id=$3 AND r.service_id=$4 AND r.channel_id=$5`, actor.TenantID, incidentID, routeID, serviceID, channelID).Scan(&canonical, &severity); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrConflict
				}
				return err
			}
			// An explicit retry is a new send: an active silence or a disabled
			// rule link currently suppressing the incident blocks it with a
			// named reference instead of silently ignoring the request.
			blockingKind, ruleID, guardErr := blockingRule(ctx, tx, actor.TenantID, *incidentID)
			if guardErr != nil {
				return guardErr
			}
			if blockingKind != "" {
				return &ErrSilenced{Reference: loadRuleName(ctx, tx, actor.TenantID, blockingKind, ruleID)}
			}
		}
		next := attempt + 1
		outcome := service.post(ctx, endpoint, notificationPayload{SchemaVersion: "ops-notification/v1", Kind: kind, ServiceID: idString(serviceID), IncidentID: idString(incidentID), Severity: severity, ResourceCanonicalID: canonical, Attempt: next, OccurredAt: service.now().UTC().Format(time.RFC3339Nano)})
		if _, err := tx.Exec(ctx, `UPDATE platform.notification_deliveries SET state=$3,attempt=$4,response_status=$5,response_summary=$6,dispatched_at=$7 WHERE tenant_id=$1 AND delivery_id=$2`, actor.TenantID, deliveryID, outcome.State, next, outcome.ResponseStatus, outcome.ResponseSummary, service.now().UTC()); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_delivery.retried", EntityKind: "notification_delivery", EntityID: deliveryID, Subject: actor.Subject, Payload: map[string]any{"attempt": next, "state": outcome.State}})
		return err
	})
	if err != nil {
		return Delivery{}, err
	}
	return service.loadDelivery(ctx, actor, deliveryID)
}

func idString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func (service *Service) loadDelivery(ctx context.Context, actor auth.RequestContext, deliveryID uuid.UUID) (Delivery, error) {
	delivery := Delivery{TenantID: actor.TenantID}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT delivery_id,channel_id,route_id,service_id,incident_id,kind,state,attempt,response_status,response_summary,dispatched_at,recorded_at FROM platform.notification_deliveries WHERE tenant_id=$1 AND delivery_id=$2`, actor.TenantID, deliveryID).Scan(&delivery.DeliveryID, &delivery.ChannelID, &delivery.RouteID, &delivery.ServiceID, &delivery.IncidentID, &delivery.Kind, &delivery.State, &delivery.Attempt, &delivery.ResponseStatus, &delivery.ResponseSummary, &delivery.DispatchedAt, &delivery.RecordedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Delivery{}, ErrNotFound
	}
	return delivery, err
}

// RunPass visits every tenant under its own SET LOCAL boundary, finds open
// incidents that have no delivery yet and dispatches them along the active
// routes of the business services that currently own the affected resource.
// One unavailable tenant or route cannot prevent the others from progressing.
// The tenant enumerator is supplied by the caller (the worker's pool).
func (service *Service) RunPass(ctx context.Context, tenants func(context.Context) ([]uuid.UUID, error)) error {
	list, err := tenants(ctx)
	if err != nil {
		return errors.New("notification tenant enumeration failed")
	}
	var last error
	for _, tenant := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := service.dispatchTenant(ctx, tenant); err != nil && ctx.Err() == nil {
			last = err
		}
	}
	return last
}

// Every dispatched pair is rechecked under a transaction-level claim. A crash
// after POST can still require receiver-side deduplication; normal workers do not race sends.
const notificationTargetFrom = ` FROM incident.records i
 JOIN platform.business_service_resources b ON b.tenant_id=i.tenant_id AND b.canonical_id=i.resource_canonical_id
 JOIN platform.business_services bs ON bs.tenant_id=b.tenant_id AND bs.service_id=b.service_id
 JOIN platform.notification_routes r ON r.tenant_id=b.tenant_id AND r.service_id=b.service_id
 JOIN platform.notification_channels c ON c.tenant_id=r.tenant_id AND c.channel_id=r.channel_id
 JOIN platform.cluster_registrations cr ON cr.tenant_id=bs.tenant_id AND cr.cluster_uid=bs.cluster_uid
 JOIN platform.tenants t ON t.tenant_id=i.tenant_id
 WHERE i.tenant_id=$1 AND i.state='open' AND r.status='active' AND c.status='active' AND cr.status='active' AND t.status='active'
 AND (` + incidentSeverityExpr + `)=ANY(r.severity)
 AND EXISTS(SELECT 1 FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=i.tenant_id AND l.incident_id=i.incident_id AND f.lifecycle_state='firing')
 AND NOT EXISTS(SELECT 1 FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) LEFT JOIN platform.source_registrations s ON s.tenant_id=f.tenant_id AND s.source_id=f.source_id
 WHERE l.tenant_id=i.tenant_id AND l.incident_id=i.incident_id AND f.lifecycle_state='firing' AND
 (s.source_id IS NULL OR s.status<>'active' OR NOT COALESCE(s.data_scope_mapping->'scopes'->'cluster' ? bs.cluster_uid,false)
 OR (f.namespace<>'' AND NOT COALESCE(s.data_scope_mapping->'scopes'->'namespace' ? f.namespace,false))))`

func (service *Service) dispatchTenant(ctx context.Context, tenant uuid.UUID) error {
	type pair struct{ incident, route uuid.UUID }
	var pairs []pair
	err := persistence.WithTenantTx(ctx, service.pool, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT i.incident_id,r.route_id`+notificationTargetFrom+` AND NOT EXISTS(SELECT 1 FROM platform.notification_deliveries d WHERE d.tenant_id=i.tenant_id AND d.incident_id=i.incident_id AND d.route_id=r.route_id AND d.kind='incident_open')
	 AND NOT EXISTS(SELECT 1 FROM platform.notification_suppressions sup
	   LEFT JOIN platform.notification_silences s ON s.tenant_id=sup.tenant_id AND s.silence_id=sup.silence_id
	   LEFT JOIN platform.notification_rule_links rl ON rl.tenant_id=sup.tenant_id AND rl.rule_link_id=sup.rule_link_id
	   WHERE sup.tenant_id=i.tenant_id AND sup.incident_id=i.incident_id AND sup.route_id=r.route_id
	     AND ((s.silence_id IS NOT NULL AND s.status='active' AND clock_timestamp()>=s.starts_at AND clock_timestamp()<s.ends_at
	         AND s.cluster_uid=i.cluster_uid AND (s.namespace='' OR s.namespace=i.namespace)
	         AND (s.resource_canonical_id IS NULL OR s.resource_canonical_id=COALESCE(i.resource_canonical_id,'')))
	       OR (rl.rule_link_id IS NOT NULL AND rl.status='disabled'
	         AND rl.cluster_uid=i.cluster_uid AND (rl.namespace='' OR rl.namespace=i.namespace)
	         AND (rl.resource_canonical_id IS NULL OR rl.resource_canonical_id=COALESCE(i.resource_canonical_id,''))
	         AND EXISTS(SELECT 1 FROM incident.finding_links fl JOIN finding.records fr ON fr.tenant_id=fl.tenant_id AND fr.finding_id=fl.finding_id
	           WHERE fl.tenant_id=i.tenant_id AND fl.incident_id=i.incident_id AND fr.lifecycle_state='firing'
	             AND ((rl.match_mode='rule_id' AND fr.payload->>'ruleId'=rl.rule_identity)
	               OR (rl.match_mode='rule_family' AND fr.payload->>'ruleFamily'=rl.rule_identity))))))
	 ORDER BY i.created_at,i.incident_id,r.route_id LIMIT 10`, tenant)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.incident, &p.route); err != nil {
				return err
			}
			pairs = append(pairs, p)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	for _, p := range pairs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < service.client.Timeout+2*time.Second {
			return nil
		}
		// Once a request starts, cancellation must not discard its unknown receipt.
		receiptContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), service.client.Timeout+12*time.Second)
		err := persistence.WithTenantTx(receiptContext, service.pool, tenant, func(tx pgx.Tx) error {
			var claimed bool
			if err := tx.QueryRow(receiptContext, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))`, "notification/"+tenant.String()+"/"+p.incident.String()+"/"+p.route.String()).Scan(&claimed); err != nil {
				return err
			}
			if !claimed {
				return nil
			}
			// The suppression decision is made under the claim so concurrent
			// passes agree on one trace. A vanished incident just skips the
			// pair like the send path does.
			kind, ruleID, err := blockingRule(receiptContext, tx, tenant, p.incident)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					return nil
				}
				return err
			}
			if kind != "" {
				return recordSuppression(receiptContext, tx, tenant, p.incident, p.route, kind, ruleID)
			}
			var channelID, serviceID uuid.UUID
			var canonical, severity string
			var envelope []byte
			err = tx.QueryRow(receiptContext, `SELECT c.channel_id,r.service_id,i.resource_canonical_id,`+incidentSeverityExpr+`,c.endpoint_envelope`+notificationTargetFrom+` AND i.incident_id=$2 AND r.route_id=$3 AND NOT EXISTS(SELECT 1 FROM platform.notification_deliveries d WHERE d.tenant_id=i.tenant_id AND d.incident_id=i.incident_id AND d.route_id=r.route_id AND d.kind='incident_open')`, tenant, p.incident, p.route).Scan(&channelID, &serviceID, &canonical, &severity, &envelope)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			endpoint, err := service.openEndpointEnvelope(receiptContext, tenant, channelID, envelope)
			outcome := dispatchOutcome{State: "failed", ResponseSummary: "endpoint unavailable"}
			if err == nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if deadline, _ := receiptContext.Deadline(); time.Until(deadline) < service.client.Timeout+2*time.Second {
					return nil
				}
				if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < service.client.Timeout+2*time.Second {
					return nil
				}
				outcome = service.post(ctx, endpoint, notificationPayload{SchemaVersion: "ops-notification/v1", Kind: "incident_open", ServiceID: serviceID.String(), IncidentID: p.incident.String(), Severity: severity, ResourceCanonicalID: canonical, Attempt: 1, OccurredAt: service.now().UTC().Format(time.RFC3339Nano)})
			}
			return insertReceipt(receiptContext, tx, Delivery{TenantID: tenant, DeliveryID: uuid.Must(uuid.NewV7()), ChannelID: channelID, RouteID: &p.route, ServiceID: &serviceID, IncidentID: &p.incident, Kind: "incident_open", State: outcome.State, Attempt: 1, ResponseStatus: outcome.ResponseStatus, ResponseSummary: outcome.ResponseSummary, DispatchedAt: service.now().UTC()})
		})
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}
