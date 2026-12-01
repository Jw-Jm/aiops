package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return dispatchOutcome{State: "unknown", ResponseSummary: "timeout: outcome not confirmed by receiver"}
		}
		return dispatchOutcome{State: "failed", ResponseSummary: "unreachable: " + errClass(err)}
	}
	status := response.StatusCode
	body, _ := io.ReadAll(io.LimitReader(response.Body, 256))
	response.Body.Close()
	// Receipt text must stay valid UTF-8 without control bytes: a poisoned
	// summary would otherwise fail the insert and force a duplicate dispatch.
	summary := sanitizeReceiptText(string(body))
	outcome := dispatchOutcome{ResponseStatus: &status, ResponseSummary: fmt.Sprintf("http %d", status)}
	if summary != "" {
		outcome.ResponseSummary += " " + summary
	}
	if status >= 200 && status < 300 {
		outcome.State = "delivered"
	} else {
		outcome.State = "failed"
	}
	return outcome
}

func sanitizeReceiptText(raw string) string {
	var clean strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		clean.WriteRune(r)
		if clean.Len() >= 128 {
			break
		}
	}
	return strings.TrimSpace(clean.String())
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

func hostOf(raw string) string {
	start := strings.Index(raw, "://")
	if start < 0 {
		return ""
	}
	rest := raw[start+3:]
	if slash := strings.IndexAny(rest, "/"); slash >= 0 {
		rest = rest[:slash]
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = rest[at+1:]
	}
	if host, _, err := net.SplitHostPort(rest); err == nil {
		return host
	}
	return rest
}

func (service *Service) post(ctx context.Context, endpoint string, payload notificationPayload) dispatchOutcome {
	if !service.endpointAllowed(hostOf(endpoint)) {
		return dispatchOutcome{State: "failed", ResponseSummary: "endpoint outside the allowed egress ranges"}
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

// insertReceipt records one attempt. The partial unique index on incident
// deliveries makes concurrent dispatch a no-op instead of a duplicate.
func insertReceipt(ctx context.Context, tx pgx.Tx, delivery Delivery) error {
	_, err := tx.Exec(ctx, `INSERT INTO platform.notification_deliveries(tenant_id,delivery_id,channel_id,route_id,service_id,incident_id,kind,state,attempt,response_status,response_summary,dispatched_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		delivery.TenantID, delivery.DeliveryID, delivery.ChannelID, delivery.RouteID, delivery.ServiceID, delivery.IncidentID, delivery.Kind, delivery.State, delivery.Attempt, delivery.ResponseStatus, delivery.ResponseSummary, delivery.DispatchedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil
	}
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

const incidentSeverityExpr = `COALESCE((SELECT f.payload->>'severity' FROM incident.finding_links l JOIN finding.records f USING(tenant_id,finding_id) WHERE l.tenant_id=i.tenant_id AND l.incident_id=i.incident_id ORDER BY CASE f.payload->>'severity' WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 WHEN 'info' THEN 2 ELSE 3 END LIMIT 1),'unknown')`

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
		endpoint, err := service.openEndpointEnvelope(ctx, actor.TenantID, channelID, envelope)
		if err != nil {
			return err
		}
		severity, canonical := "", ""
		if incidentID != nil {
			if err := tx.QueryRow(ctx, `SELECT i.resource_canonical_id,`+incidentSeverityExpr+` FROM incident.records i WHERE i.tenant_id=$1 AND i.incident_id=$2`, actor.TenantID, incidentID).Scan(&canonical, &severity); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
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

func (service *Service) dispatchTenant(ctx context.Context, tenant uuid.UUID) error {
	return persistence.WithTenantTx(ctx, service.pool, tenant, func(tx pgx.Tx) error {
		incidents, err := tx.Query(ctx, `SELECT i.incident_id,i.resource_canonical_id,`+incidentSeverityExpr+` AS severity FROM incident.records i WHERE i.tenant_id=$1 AND i.state='open' AND COALESCE(i.resource_canonical_id,'')<>'' AND EXISTS(SELECT 1 FROM platform.notification_routes r JOIN platform.business_service_resources b ON b.tenant_id=r.tenant_id AND b.service_id=r.service_id JOIN platform.notification_channels c ON c.tenant_id=r.tenant_id AND c.channel_id=r.channel_id WHERE r.tenant_id=i.tenant_id AND r.status='active' AND c.status='active' AND b.canonical_id=i.resource_canonical_id AND NOT EXISTS(SELECT 1 FROM platform.notification_deliveries d WHERE d.tenant_id=i.tenant_id AND d.incident_id=i.incident_id AND d.route_id=r.route_id AND d.kind='incident_open')) ORDER BY i.created_at LIMIT 10`, tenant)
		if err != nil {
			return err
		}
		type pending struct {
			id        uuid.UUID
			canonical string
			severity  string
		}
		var queue []pending
		for incidents.Next() {
			var item pending
			if err := incidents.Scan(&item.id, &item.canonical, &item.severity); err != nil {
				incidents.Close()
				return err
			}
			queue = append(queue, item)
		}
		if err := incidents.Err(); err != nil {
			incidents.Close()
			return err
		}
		incidents.Close()
		for _, item := range queue {
			// Per-route backlog: an incident delivered on one route is still
			// delivered on a route enabled later; the partial unique index
			// keeps concurrent passes single-delivery per (incident, route).
			routes, err := tx.Query(ctx, `SELECT r.route_id,r.channel_id,r.service_id,c.endpoint_envelope FROM platform.notification_routes r JOIN platform.business_service_resources b ON b.tenant_id=r.tenant_id AND b.service_id=r.service_id JOIN platform.notification_channels c ON c.tenant_id=r.tenant_id AND c.channel_id=r.channel_id WHERE r.tenant_id=$1 AND r.status='active' AND c.status='active' AND b.canonical_id=$2 AND $3=ANY(r.severity) AND NOT EXISTS(SELECT 1 FROM platform.notification_deliveries d WHERE d.tenant_id=r.tenant_id AND d.incident_id=$4 AND d.route_id=r.route_id AND d.kind='incident_open')`, tenant, item.canonical, item.severity, item.id)
			if err != nil {
				return err
			}
			type target struct {
				routeID   uuid.UUID
				channelID uuid.UUID
				serviceID uuid.UUID
				envelope  []byte
			}
			var targets []target
			for routes.Next() {
				var item target
				if err := routes.Scan(&item.routeID, &item.channelID, &item.serviceID, &item.envelope); err != nil {
					routes.Close()
					return err
				}
				targets = append(targets, item)
			}
			if err := routes.Err(); err != nil {
				routes.Close()
				return err
			}
			routes.Close()
			for _, item2 := range targets {
				endpoint, err := service.openEndpointEnvelope(ctx, tenant, item2.channelID, item2.envelope)
				if err != nil {
					routeID, serviceID := item2.routeID, item2.serviceID
					_ = insertReceipt(ctx, tx, Delivery{TenantID: tenant, DeliveryID: uuid.Must(uuid.NewV7()), ChannelID: item2.channelID, RouteID: &routeID, ServiceID: &serviceID, IncidentID: &item.id, Kind: "incident_open", State: "failed", Attempt: 1, ResponseSummary: "endpoint unavailable: " + errClass(err), DispatchedAt: service.now().UTC()})
					continue
				}
				outcome := service.post(ctx, endpoint, notificationPayload{SchemaVersion: "ops-notification/v1", Kind: "incident_open", ServiceID: item2.serviceID.String(), IncidentID: item.id.String(), Severity: item.severity, ResourceCanonicalID: item.canonical, Attempt: 1, OccurredAt: service.now().UTC().Format(time.RFC3339Nano)})
				routeID, serviceID, incidentID := item2.routeID, item2.serviceID, item.id
				delivery := Delivery{TenantID: tenant, DeliveryID: uuid.Must(uuid.NewV7()), ChannelID: item2.channelID, RouteID: &routeID, ServiceID: &serviceID, IncidentID: &incidentID, Kind: "incident_open", State: outcome.State, Attempt: 1, ResponseStatus: outcome.ResponseStatus, ResponseSummary: outcome.ResponseSummary, DispatchedAt: service.now().UTC()}
				if err := insertReceipt(ctx, tx, delivery); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
