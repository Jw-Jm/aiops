package notification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/persistence"
)

var (
	ErrInvalidInput = errors.New("notification input is invalid")
	ErrConflict     = errors.New("notification revision or identity conflicts with current state")
	ErrNotFound     = errors.New("notification channel, route or delivery was not found")
)

var severities = map[string]bool{"critical": true, "warning": true, "info": true}

type Channel struct {
	TenantID       uuid.UUID `json:"tenantId"`
	ChannelID      uuid.UUID `json:"channelId"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	EndpointDigest string    `json:"endpointDigest"`
	Status         string    `json:"status"`
	Revision       int64     `json:"revision"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type Route struct {
	TenantID  uuid.UUID `json:"tenantId"`
	RouteID   uuid.UUID `json:"routeId"`
	ServiceID uuid.UUID `json:"serviceId"`
	ChannelID uuid.UUID `json:"channelId"`
	Severity  []string  `json:"severity"`
	Status    string    `json:"status"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Delivery struct {
	TenantID        uuid.UUID  `json:"tenantId"`
	DeliveryID      uuid.UUID  `json:"deliveryId"`
	ChannelID       uuid.UUID  `json:"channelId"`
	RouteID         *uuid.UUID `json:"routeId"`
	ServiceID       *uuid.UUID `json:"serviceId"`
	IncidentID      *uuid.UUID `json:"incidentId"`
	Kind            string     `json:"kind"`
	State           string     `json:"state"`
	Attempt         int64      `json:"attempt"`
	ResponseStatus  *int       `json:"responseStatus"`
	ResponseSummary string     `json:"responseSummary"`
	DispatchedAt    time.Time  `json:"dispatchedAt"`
	RecordedAt      time.Time  `json:"recordedAt"`
}

// The endpoint itself is a secret: it is accepted once, stored only as a
// Transit envelope and never returned; the digest identifies it for audits.
func ValidateEndpoint(raw string) error {
	if len(raw) == 0 || len(raw) > 2048 || strings.TrimSpace(raw) != raw {
		return ErrInvalidInput
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" {
		return ErrInvalidInput
	}
	if port := parsed.Port(); port != "" && port != "443" {
		if _, err := net.LookupPort("tcp", port); err != nil {
			return ErrInvalidInput
		}
	}
	return nil
}

func EndpointDigest(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// AllowedCIDRs accepts literal addresses only; the guarded dialer resolves once
// and connects only to matching addresses. An empty list denies everything.
func AllowedCIDRs(raw string) (func(string) bool, error) {
	allow := func(string) bool { return false }
	if raw == "" {
		return allow, nil
	}
	var ranges []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		_, network, err := net.ParseCIDR(strings.TrimSpace(item))
		if err != nil {
			return nil, ErrInvalidInput
		}
		ranges = append(ranges, network)
	}
	return func(host string) bool {
		host = strings.Trim(host, "[]")
		ip := net.ParseIP(host)
		if ip == nil {
			return false
		}
		for _, network := range ranges {
			if network.Contains(ip) {
				return true
			}
		}
		return false
	}, nil
}

func validSeverities(values []string) bool {
	if len(values) == 0 || len(values) > 3 {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		if !severities[value] || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

type Service struct {
	pool   persistence.TxBeginner
	sealer modelconnection.CredentialSealer
	client *http.Client
	now    func() time.Time
}

// NewService builds the delivery service. The optional client lets tests
// trust an isolated receiver's CA; production leaves the default client with
// full certificate verification.
func NewService(pool persistence.TxBeginner, sealer modelconnection.CredentialSealer, endpointAllowed func(string) bool, client ...*http.Client) (*Service, error) {
	if pool == nil || sealer == nil || endpointAllowed == nil {
		return nil, errors.New("notification service requires a pool, sealer and endpoint policy")
	}
	service := &Service{pool: pool, sealer: sealer, client: DeliveryClient(), now: time.Now}
	if len(client) > 1 {
		return nil, errors.New("at most one delivery client is allowed")
	}
	if len(client) == 1 {
		if client[0] == nil {
			return nil, errors.New("delivery client must not be nil")
		}
		service.client = client[0]
	}
	guarded, err := restrictDeliveryClient(service.client, endpointAllowed)
	if err != nil {
		return nil, err
	}
	service.client = guarded
	return service, nil
}

// DeliveryClient never follows redirects: the egress allow list applies to
// the sealed endpoint only, so a redirect answer is the final outcome and is
// reported as a failed delivery instead of reaching another host.
func DeliveryClient() *http.Client {
	return &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// InTransaction joins the HTTP step-up/idempotency transaction through pgx savepoints.
func (service *Service) InTransaction(tx pgx.Tx) *Service {
	copy := *service
	copy.pool = tx
	return &copy
}

func isConflict(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "unique") || strings.Contains(message, "duplicate key") || strings.Contains(message, "violates foreign key")
}

func (service *Service) openEndpointEnvelope(ctx context.Context, tenant, channelID uuid.UUID, raw []byte) (string, error) {
	var envelope platformcrypto.Envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return "", fmt.Errorf("notification endpoint envelope invalid: %w", err)
	}
	opened, err := service.sealer.Open(ctx, tenant, channelID, envelope)
	if err != nil {
		return "", fmt.Errorf("notification endpoint unseal failed: %w", err)
	}
	endpoint := string(opened)
	if ValidateEndpoint(endpoint) != nil {
		return "", ErrInvalidInput
	}
	return endpoint, nil
}

func (service *Service) CreateChannel(ctx context.Context, actor auth.RequestContext, name, endpoint string) (Channel, error) {
	if name == "" || strings.TrimSpace(name) != name || len(name) > 128 || ValidateEndpoint(endpoint) != nil {
		return Channel{}, ErrInvalidInput
	}
	id := uuid.Must(uuid.NewV7())
	envelope, err := service.sealer.Seal(ctx, actor.TenantID, id, []byte(endpoint))
	if err != nil {
		return Channel{}, fmt.Errorf("seal notification endpoint: %w", err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return Channel{}, err
	}
	channel := Channel{TenantID: actor.TenantID, ChannelID: id}
	err = persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO platform.notification_channels(tenant_id,channel_id,name,kind,endpoint_envelope,endpoint_digest,status) VALUES($1,$2,$3,'webhook',$4,$5,'active')`, actor.TenantID, id, name, raw, EndpointDigest(endpoint)); err != nil {
			return err
		}
		if err := scanChannel(ctx, tx, &channel); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_channel.created", EntityKind: "notification_channel", EntityID: id, Subject: actor.Subject, Payload: map[string]any{"name": name, "kind": "webhook", "endpoint_digest": channel.EndpointDigest}})
		return err
	})
	if err != nil {
		if isConflict(err) {
			return Channel{}, ErrConflict
		}
		return Channel{}, err
	}
	return channel, nil
}

func scanChannel(ctx context.Context, tx pgx.Tx, channel *Channel) error {
	return tx.QueryRow(ctx, `SELECT name,kind,endpoint_digest,status,revision,created_at,updated_at FROM platform.notification_channels WHERE tenant_id=$1 AND channel_id=$2`, channel.TenantID, channel.ChannelID).Scan(&channel.Name, &channel.Kind, &channel.EndpointDigest, &channel.Status, &channel.Revision, &channel.CreatedAt, &channel.UpdatedAt)
}

func (service *Service) ListChannels(ctx context.Context, actor auth.RequestContext) ([]Channel, error) {
	channels := []Channel{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT channel_id,name,kind,endpoint_digest,status,revision,created_at,updated_at FROM platform.notification_channels WHERE tenant_id=$1 ORDER BY name`, actor.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			channel := Channel{TenantID: actor.TenantID}
			if err := rows.Scan(&channel.ChannelID, &channel.Name, &channel.Kind, &channel.EndpointDigest, &channel.Status, &channel.Revision, &channel.CreatedAt, &channel.UpdatedAt); err != nil {
				return err
			}
			channels = append(channels, channel)
		}
		return rows.Err()
	})
	return channels, err
}

func (service *Service) UpdateChannel(ctx context.Context, actor auth.RequestContext, channelID uuid.UUID, expectedRevision int64, status *string, endpoint *string) (Channel, error) {
	if channelID == uuid.Nil || expectedRevision < 1 || (status == nil && endpoint == nil) {
		return Channel{}, ErrInvalidInput
	}
	if status != nil && *status != "active" && *status != "disabled" {
		return Channel{}, ErrInvalidInput
	}
	if endpoint != nil && ValidateEndpoint(*endpoint) != nil {
		return Channel{}, ErrInvalidInput
	}
	var sealed []byte
	if endpoint != nil {
		envelope, err := service.sealer.Seal(ctx, actor.TenantID, channelID, []byte(*endpoint))
		if err != nil {
			return Channel{}, fmt.Errorf("seal notification endpoint: %w", err)
		}
		if sealed, err = json.Marshal(envelope); err != nil {
			return Channel{}, err
		}
	}
	channel := Channel{TenantID: actor.TenantID, ChannelID: channelID}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE platform.notification_channels SET status=COALESCE($3,status),endpoint_envelope=COALESCE($4,endpoint_envelope),endpoint_digest=COALESCE($5,endpoint_digest),revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$1 AND channel_id=$2 AND revision=$6 RETURNING name,kind,endpoint_digest,status,revision,created_at,updated_at`,
			actor.TenantID, channelID, status, sealed, digestOrNull(endpoint), expectedRevision).Scan(&channel.Name, &channel.Kind, &channel.EndpointDigest, &channel.Status, &channel.Revision, &channel.CreatedAt, &channel.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_channel.updated", EntityKind: "notification_channel", EntityID: channelID, Subject: actor.Subject, Payload: map[string]any{"revision": channel.Revision, "status": channel.Status, "endpoint_rotated": endpoint != nil}})
		return err
	})
	if err != nil {
		return Channel{}, err
	}
	return channel, nil
}

func digestOrNull(endpoint *string) any {
	if endpoint == nil {
		return nil
	}
	return EndpointDigest(*endpoint)
}

func (service *Service) CreateRoute(ctx context.Context, actor auth.RequestContext, serviceID, channelID uuid.UUID, severity []string) (Route, error) {
	if serviceID == uuid.Nil || channelID == uuid.Nil || !validSeverities(severity) {
		return Route{}, ErrInvalidInput
	}
	id := uuid.Must(uuid.NewV7())
	route := Route{TenantID: actor.TenantID, RouteID: id, ServiceID: serviceID, ChannelID: channelID, Severity: severity}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO platform.notification_routes(tenant_id,route_id,service_id,channel_id,severity,status) VALUES($1,$2,$3,$4,$5,'active')`, actor.TenantID, id, serviceID, channelID, severity); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT status,revision,created_at,updated_at FROM platform.notification_routes WHERE tenant_id=$1 AND route_id=$2`, actor.TenantID, id).Scan(&route.Status, &route.Revision, &route.CreatedAt, &route.UpdatedAt); err != nil {
			return err
		}
		_, err := audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_route.created", EntityKind: "notification_route", EntityID: id, Subject: actor.Subject, Payload: map[string]any{"service_id": serviceID, "channel_id": channelID, "severity": severity}})
		return err
	})
	if err != nil {
		if isConflict(err) {
			return Route{}, ErrConflict
		}
		return Route{}, err
	}
	return route, nil
}

func (service *Service) ListRoutes(ctx context.Context, actor auth.RequestContext) ([]Route, error) {
	routes := []Route{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT route_id,service_id,channel_id,severity,status,revision,created_at,updated_at FROM platform.notification_routes WHERE tenant_id=$1 ORDER BY created_at`, actor.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			route := Route{TenantID: actor.TenantID}
			if err := rows.Scan(&route.RouteID, &route.ServiceID, &route.ChannelID, &route.Severity, &route.Status, &route.Revision, &route.CreatedAt, &route.UpdatedAt); err != nil {
				return err
			}
			routes = append(routes, route)
		}
		return rows.Err()
	})
	return routes, err
}

func (service *Service) ListDeliveries(ctx context.Context, actor auth.RequestContext, limit int) ([]Delivery, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	deliveries := []Delivery{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT delivery_id,channel_id,route_id,service_id,incident_id,kind,state,attempt,response_status,response_summary,dispatched_at,recorded_at FROM platform.notification_deliveries WHERE tenant_id=$1 ORDER BY recorded_at DESC,delivery_id DESC LIMIT $2`, actor.TenantID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			delivery := Delivery{TenantID: actor.TenantID}
			if err := rows.Scan(&delivery.DeliveryID, &delivery.ChannelID, &delivery.RouteID, &delivery.ServiceID, &delivery.IncidentID, &delivery.Kind, &delivery.State, &delivery.Attempt, &delivery.ResponseStatus, &delivery.ResponseSummary, &delivery.DispatchedAt, &delivery.RecordedAt); err != nil {
				return err
			}
			deliveries = append(deliveries, delivery)
		}
		return rows.Err()
	})
	return deliveries, err
}
