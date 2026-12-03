package notification

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
)

// ErrUnknownScope marks a silence or rule link that names a cluster the tenant
// does not have registered: the platform never accepts out-of-range scope.
var ErrUnknownScope = errors.New("notification scope names a cluster unknown to this tenant")

// ErrSilenced marks an explicit retry that an active silence or a disabled
// rule link currently blocks; the reference names the deciding rule.
type ErrSilenced struct{ Reference string }

func (err *ErrSilenced) Error() string {
	return "notification is currently suppressed by " + err.Reference
}

type Silence struct {
	TenantID            uuid.UUID  `json:"tenantId"`
	SilenceID           uuid.UUID  `json:"silenceId"`
	Name                string     `json:"name"`
	ClusterUID          string     `json:"clusterUid"`
	Namespace           string     `json:"namespace"`
	ResourceCanonicalID *string    `json:"resourceCanonicalId"`
	StartsAt            time.Time  `json:"startsAt"`
	EndsAt              time.Time  `json:"endsAt"`
	Reason              string     `json:"reason"`
	Status              string     `json:"status"`
	EndedAt             *time.Time `json:"endedAt"`
	Revision            int64      `json:"revision"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

type RuleLink struct {
	TenantID            uuid.UUID `json:"tenantId"`
	RuleLinkID          uuid.UUID `json:"ruleLinkId"`
	Name                string    `json:"name"`
	MatchMode           string    `json:"matchMode"`
	RuleIdentity        string    `json:"ruleIdentity"`
	ClusterUID          string    `json:"clusterUid"`
	Namespace           string    `json:"namespace"`
	ResourceCanonicalID *string   `json:"resourceCanonicalId"`
	Status              string    `json:"status"`
	Revision            int64     `json:"revision"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// Suppression is the append-only trace of one dispatch decision: it records
// which silence or disabled rule link first suppressed a (incident, route)
// pair. It is not a delivery receipt and never satisfies the dispatch dedupe
// predicate, so a pending notification still goes out after the window ends.
type Suppression struct {
	TenantID      uuid.UUID  `json:"tenantId"`
	SuppressionID uuid.UUID  `json:"suppressionId"`
	SilenceID     *uuid.UUID `json:"silenceId"`
	RuleLinkID    *uuid.UUID `json:"ruleLinkId"`
	IncidentID    uuid.UUID  `json:"incidentId"`
	RouteID       uuid.UUID  `json:"routeId"`
	DecidedAt     time.Time  `json:"decidedAt"`
}

func validScopeText(value string, max int) bool {
	return len(value) <= max && value != "" && strings.TrimSpace(value) == value
}

func validOptionalNamespace(value string) bool {
	return value == "" || (len(value) <= 253 && strings.TrimSpace(value) == value)
}

// validateCanonicalScope keeps a silence or rule link inside the tenant and
// the declared cluster: a canonical id from another tenant, another cluster
// or an unparsable form can never widen what the rule may affect.
func validateCanonicalScope(raw, tenant, cluster string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 512 || strings.TrimSpace(raw) != raw {
		return ErrInvalidInput
	}
	id, err := resource.ParseCanonicalID(raw)
	if err != nil || id.Tenant != tenant || id.Scope != cluster {
		return ErrInvalidInput
	}
	return nil
}

// A silence window is only created over a cluster the tenant actually has
// registered; unknown or foreign cluster names are rejected before insert.
func (service *Service) assertTenantCluster(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, clusterUID string) error {
	var registered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.cluster_registrations WHERE tenant_id=$1 AND cluster_uid=$2)`, tenant, clusterUID).Scan(&registered); err != nil {
		return err
	}
	if !registered {
		return ErrUnknownScope
	}
	return nil
}

func validSilenceWindow(starts, ends time.Time) bool {
	return !starts.IsZero() && !ends.IsZero() && ends.After(starts)
}

type SilenceInput struct {
	Name                string
	ClusterUID          string
	Namespace           string
	ResourceCanonicalID string
	StartsAt            time.Time
	EndsAt              time.Time
	Reason              string
}

func (input SilenceInput) validate(tenant uuid.UUID) error {
	if input.Name == "" || strings.TrimSpace(input.Name) != input.Name || len(input.Name) > 128 {
		return ErrInvalidInput
	}
	if !validScopeText(input.ClusterUID, 512) || !validOptionalNamespace(input.Namespace) {
		return ErrInvalidInput
	}
	if !validSilenceWindow(input.StartsAt, input.EndsAt) {
		return ErrInvalidInput
	}
	if input.Reason == "" || strings.TrimSpace(input.Reason) != input.Reason || len(input.Reason) > 512 {
		return ErrInvalidInput
	}
	return validateCanonicalScope(input.ResourceCanonicalID, tenant.String(), input.ClusterUID)
}

func (service *Service) CreateSilence(ctx context.Context, actor auth.RequestContext, input SilenceInput) (Silence, error) {
	if err := input.validate(actor.TenantID); err != nil {
		return Silence{}, err
	}
	id := uuid.Must(uuid.NewV7())
	silence := Silence{TenantID: actor.TenantID, SilenceID: id}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		if err := service.assertTenantCluster(ctx, tx, actor.TenantID, input.ClusterUID); err != nil {
			return err
		}
		var canonical any
		if input.ResourceCanonicalID != "" {
			canonical = input.ResourceCanonicalID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.notification_silences(tenant_id,silence_id,name,cluster_uid,namespace,resource_canonical_id,starts_at,ends_at,reason,status) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'active')`,
			actor.TenantID, id, input.Name, input.ClusterUID, input.Namespace, canonical, input.StartsAt.UTC(), input.EndsAt.UTC(), input.Reason); err != nil {
			return err
		}
		if err := scanSilence(ctx, tx, &silence); err != nil {
			return err
		}
		_, err := audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_silence.created", EntityKind: "notification_silence", EntityID: id, Subject: actor.Subject, Payload: map[string]any{"name": input.Name, "cluster_uid": input.ClusterUID, "namespaced": input.Namespace != "", "resource_scoped": input.ResourceCanonicalID != "", "starts_at": input.StartsAt.UTC(), "ends_at": input.EndsAt.UTC()}})
		return err
	})
	if err != nil {
		if isConflict(err) {
			return Silence{}, ErrConflict
		}
		return Silence{}, err
	}
	return silence, nil
}

func scanSilence(ctx context.Context, tx pgx.Tx, silence *Silence) error {
	var canonical *string
	err := tx.QueryRow(ctx, `SELECT name,cluster_uid,namespace,resource_canonical_id,starts_at,ends_at,reason,status,ended_at,revision,created_at,updated_at FROM platform.notification_silences WHERE tenant_id=$1 AND silence_id=$2`,
		silence.TenantID, silence.SilenceID).Scan(&silence.Name, &silence.ClusterUID, &silence.Namespace, &canonical, &silence.StartsAt, &silence.EndsAt, &silence.Reason, &silence.Status, &silence.EndedAt, &silence.Revision, &silence.CreatedAt, &silence.UpdatedAt)
	if err == nil {
		silence.ResourceCanonicalID = canonical
	}
	return err
}

func (service *Service) ListSilences(ctx context.Context, actor auth.RequestContext) ([]Silence, error) {
	silences := []Silence{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT silence_id,name,cluster_uid,namespace,resource_canonical_id,starts_at,ends_at,reason,status,ended_at,revision,created_at,updated_at FROM platform.notification_silences WHERE tenant_id=$1 ORDER BY created_at DESC,silence_id`, actor.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			silence := Silence{TenantID: actor.TenantID}
			if err := rows.Scan(&silence.SilenceID, &silence.Name, &silence.ClusterUID, &silence.Namespace, &silence.ResourceCanonicalID, &silence.StartsAt, &silence.EndsAt, &silence.Reason, &silence.Status, &silence.EndedAt, &silence.Revision, &silence.CreatedAt, &silence.UpdatedAt); err != nil {
				return err
			}
			silences = append(silences, silence)
		}
		return rows.Err()
	})
	return silences, err
}

// UpdateSilence adjusts the window end or reason of a silence that has not
// been ended yet. The scope identity (cluster, namespace, resource) and the
// start instant are immutable: changing who is silenced after the fact would
// rewrite what earlier suppression traces mean.
func (service *Service) UpdateSilence(ctx context.Context, actor auth.RequestContext, silenceID uuid.UUID, expectedRevision int64, endsAt *time.Time, reason *string) (Silence, error) {
	if silenceID == uuid.Nil || expectedRevision < 1 || (endsAt == nil && reason == nil) {
		return Silence{}, ErrInvalidInput
	}
	if endsAt != nil && endsAt.IsZero() {
		return Silence{}, ErrInvalidInput
	}
	if reason != nil && (*reason == "" || strings.TrimSpace(*reason) != *reason || len(*reason) > 512) {
		return Silence{}, ErrInvalidInput
	}
	silence := Silence{TenantID: actor.TenantID, SilenceID: silenceID}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE platform.notification_silences SET ends_at=COALESCE($3,ends_at),reason=COALESCE($4,reason),revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$1 AND silence_id=$2 AND revision=$5 AND status='active' AND ($6::timestamptz IS NULL OR $6>starts_at)`,
			actor.TenantID, silenceID, endsAt, reason, expectedRevision, endsAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		if err := scanSilence(ctx, tx, &silence); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_silence.updated", EntityKind: "notification_silence", EntityID: silenceID, Subject: actor.Subject, Payload: map[string]any{"revision": silence.Revision, "ends_at_changed": endsAt != nil, "reason_changed": reason != nil}})
		return err
	})
	if err != nil {
		return Silence{}, err
	}
	return silence, nil
}

// EndSilence is the formal C-117 terminal transition. Ending keeps every
// historical trace: the row and its suppression records stay readable.
func (service *Service) EndSilence(ctx context.Context, actor auth.RequestContext, silenceID uuid.UUID, expectedRevision int64) (Silence, error) {
	if silenceID == uuid.Nil || expectedRevision < 1 {
		return Silence{}, ErrInvalidInput
	}
	silence := Silence{TenantID: actor.TenantID, SilenceID: silenceID}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE platform.notification_silences SET status='ended',ended_at=clock_timestamp(),revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$1 AND silence_id=$2 AND revision=$3 AND status='active' RETURNING name`,
			actor.TenantID, silenceID, expectedRevision).Scan(&silence.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if err := scanSilence(ctx, tx, &silence); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_silence.ended", EntityKind: "notification_silence", EntityID: silenceID, Subject: actor.Subject, Payload: map[string]any{"revision": silence.Revision}})
		return err
	})
	if err != nil {
		return Silence{}, err
	}
	return silence, nil
}

type RuleLinkInput struct {
	Name                string
	MatchMode           string
	RuleIdentity        string
	ClusterUID          string
	Namespace           string
	ResourceCanonicalID string
}

func (input RuleLinkInput) validate(tenant uuid.UUID) error {
	if input.Name == "" || strings.TrimSpace(input.Name) != input.Name || len(input.Name) > 128 {
		return ErrInvalidInput
	}
	if input.MatchMode != "rule_id" && input.MatchMode != "rule_family" {
		return ErrInvalidInput
	}
	// The same bounded identity rules as the finding envelope: no empty or
	// control-bearing values can become a match identity.
	if len(input.RuleIdentity) == 0 || len(input.RuleIdentity) > 512 || strings.TrimSpace(input.RuleIdentity) != input.RuleIdentity || strings.ContainsAny(input.RuleIdentity, "\x00\r\n") {
		return ErrInvalidInput
	}
	if !validScopeText(input.ClusterUID, 512) || !validOptionalNamespace(input.Namespace) {
		return ErrInvalidInput
	}
	return validateCanonicalScope(input.ResourceCanonicalID, tenant.String(), input.ClusterUID)
}

func (service *Service) CreateRuleLink(ctx context.Context, actor auth.RequestContext, input RuleLinkInput) (RuleLink, error) {
	if err := input.validate(actor.TenantID); err != nil {
		return RuleLink{}, err
	}
	id := uuid.Must(uuid.NewV7())
	link := RuleLink{TenantID: actor.TenantID, RuleLinkID: id}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		if err := service.assertTenantCluster(ctx, tx, actor.TenantID, input.ClusterUID); err != nil {
			return err
		}
		var canonical any
		if input.ResourceCanonicalID != "" {
			canonical = input.ResourceCanonicalID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.notification_rule_links(tenant_id,rule_link_id,name,match_mode,rule_identity,cluster_uid,namespace,resource_canonical_id,status) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'active')`,
			actor.TenantID, id, input.Name, input.MatchMode, input.RuleIdentity, input.ClusterUID, input.Namespace, canonical); err != nil {
			return err
		}
		if err := scanRuleLink(ctx, tx, &link); err != nil {
			return err
		}
		_, err := audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_rule_link.created", EntityKind: "notification_rule_link", EntityID: id, Subject: actor.Subject, Payload: map[string]any{"name": input.Name, "match_mode": input.MatchMode, "cluster_uid": input.ClusterUID, "namespaced": input.Namespace != "", "resource_scoped": input.ResourceCanonicalID != ""}})
		return err
	})
	if err != nil {
		if isConflict(err) {
			return RuleLink{}, ErrConflict
		}
		return RuleLink{}, err
	}
	return link, nil
}

func scanRuleLink(ctx context.Context, tx pgx.Tx, link *RuleLink) error {
	var canonical *string
	err := tx.QueryRow(ctx, `SELECT name,match_mode,rule_identity,cluster_uid,namespace,resource_canonical_id,status,revision,created_at,updated_at FROM platform.notification_rule_links WHERE tenant_id=$1 AND rule_link_id=$2`,
		link.TenantID, link.RuleLinkID).Scan(&link.Name, &link.MatchMode, &link.RuleIdentity, &link.ClusterUID, &link.Namespace, &canonical, &link.Status, &link.Revision, &link.CreatedAt, &link.UpdatedAt)
	if err == nil {
		link.ResourceCanonicalID = canonical
	}
	return err
}

func (service *Service) ListRuleLinks(ctx context.Context, actor auth.RequestContext) ([]RuleLink, error) {
	links := []RuleLink{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT rule_link_id,name,match_mode,rule_identity,cluster_uid,namespace,resource_canonical_id,status,revision,created_at,updated_at FROM platform.notification_rule_links WHERE tenant_id=$1 ORDER BY created_at DESC,rule_link_id`, actor.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			link := RuleLink{TenantID: actor.TenantID}
			if err := rows.Scan(&link.RuleLinkID, &link.Name, &link.MatchMode, &link.RuleIdentity, &link.ClusterUID, &link.Namespace, &link.ResourceCanonicalID, &link.Status, &link.Revision, &link.CreatedAt, &link.UpdatedAt); err != nil {
				return err
			}
			links = append(links, link)
		}
		return rows.Err()
	})
	return links, err
}

// UpdateRuleLink is the formal C-120启停: only the association status changes,
// never the source facts. A disabled link suppresses new dispatch for its
// rule within its scope; re-enabling stops suppressing immediately.
func (service *Service) UpdateRuleLink(ctx context.Context, actor auth.RequestContext, ruleLinkID uuid.UUID, expectedRevision int64, status string) (RuleLink, error) {
	if ruleLinkID == uuid.Nil || expectedRevision < 1 || (status != "active" && status != "disabled") {
		return RuleLink{}, ErrInvalidInput
	}
	link := RuleLink{TenantID: actor.TenantID, RuleLinkID: ruleLinkID}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE platform.notification_rule_links SET status=$3,revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$1 AND rule_link_id=$2 AND revision=$4 RETURNING name`,
			actor.TenantID, ruleLinkID, status, expectedRevision).Scan(&link.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if err := scanRuleLink(ctx, tx, &link); err != nil {
			return err
		}
		_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: "notification_rule_link.updated", EntityKind: "notification_rule_link", EntityID: ruleLinkID, Subject: actor.Subject, Payload: map[string]any{"revision": link.Revision, "status": status}})
		return err
	})
	if err != nil {
		return RuleLink{}, err
	}
	return link, nil
}

func (service *Service) ListSuppressions(ctx context.Context, actor auth.RequestContext, limit int, incidentID, silenceID, ruleLinkID *uuid.UUID) ([]Suppression, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	suppressions := []Suppression{}
	err := persistence.WithTenantTx(ctx, service.pool, actor.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT suppression_id,silence_id,rule_link_id,incident_id,route_id,decided_at FROM platform.notification_suppressions WHERE tenant_id=$1 AND ($2::uuid IS NULL OR incident_id=$2) AND ($3::uuid IS NULL OR silence_id=$3) AND ($4::uuid IS NULL OR rule_link_id=$4) ORDER BY decided_at DESC,suppression_id DESC LIMIT $5`,
			actor.TenantID, incidentID, silenceID, ruleLinkID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			suppression := Suppression{TenantID: actor.TenantID}
			if err := rows.Scan(&suppression.SuppressionID, &suppression.SilenceID, &suppression.RuleLinkID, &suppression.IncidentID, &suppression.RouteID, &suppression.DecidedAt); err != nil {
				return err
			}
			suppressions = append(suppressions, suppression)
		}
		return rows.Err()
	})
	return suppressions, err
}

// The dispatch-time suppression guard. A silence matches when it is active,
// the current instant is inside its window and the incident falls inside its
// scope: exact cluster, optional namespace and optional canonical resource.
// Expiry is evaluated from the window itself, so no worker or page has to
// keep the rule alive.
const silenceMatchSQL = `SELECT s.silence_id FROM platform.notification_silences s WHERE s.tenant_id=$1 AND s.status='active' AND clock_timestamp()>=s.starts_at AND clock_timestamp()<s.ends_at AND s.cluster_uid=$2 AND (s.namespace='' OR s.namespace=$3) AND (s.resource_canonical_id IS NULL OR s.resource_canonical_id=$4) ORDER BY s.starts_at,s.silence_id LIMIT 1`

const ruleLinkBlockSQL = `SELECT rl.rule_link_id FROM platform.notification_rule_links rl WHERE rl.tenant_id=$1 AND rl.status='disabled' AND rl.cluster_uid=$2 AND (rl.namespace='' OR rl.namespace=$3) AND (rl.resource_canonical_id IS NULL OR rl.resource_canonical_id=$4) AND EXISTS(SELECT 1 FROM incident.finding_links fl JOIN finding.records fr ON fr.tenant_id=fl.tenant_id AND fr.finding_id=fl.finding_id WHERE fl.tenant_id=$1 AND fl.incident_id=$5 AND fr.lifecycle_state='firing' AND ((rl.match_mode='rule_id' AND fr.payload->>'ruleId'=rl.rule_identity) OR (rl.match_mode='rule_family' AND fr.payload->>'ruleFamily'=rl.rule_identity))) ORDER BY rl.created_at,rl.rule_link_id LIMIT 1`

type incidentScope struct {
	cluster   string
	namespace string
	canonical string
}

func loadIncidentScope(ctx context.Context, tx pgx.Tx, tenant, incident uuid.UUID) (incidentScope, error) {
	var scope incidentScope
	var cluster *string
	err := tx.QueryRow(ctx, `SELECT cluster_uid,namespace,COALESCE(resource_canonical_id,'') FROM incident.records WHERE tenant_id=$1 AND incident_id=$2`, tenant, incident).Scan(&cluster, &scope.namespace, &scope.canonical)
	if errors.Is(err, pgx.ErrNoRows) {
		return scope, ErrNotFound
	}
	if err != nil {
		return scope, err
	}
	if cluster != nil {
		scope.cluster = *cluster
	}
	return scope, nil
}

// blockingRule returns the silence or disabled rule link that currently
// suppresses the incident, or nil when the pair is dispatchable. Incidents
// without a cluster scope are never matched: an unknown origin cannot be
// claimed by a silence.
func blockingRule(ctx context.Context, tx pgx.Tx, tenant, incident uuid.UUID) (kind string, id uuid.UUID, err error) {
	scope, err := loadIncidentScope(ctx, tx, tenant, incident)
	if err != nil {
		return "", uuid.Nil, err
	}
	if scope.cluster == "" {
		return "", uuid.Nil, nil
	}
	err = tx.QueryRow(ctx, silenceMatchSQL, tenant, scope.cluster, scope.namespace, scope.canonical).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, ruleLinkBlockSQL, tenant, scope.cluster, scope.namespace, scope.canonical, incident).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", uuid.Nil, nil
		}
		if err != nil {
			return "", uuid.Nil, err
		}
		return "rule_link", id, nil
	}
	if err != nil {
		return "", uuid.Nil, err
	}
	return "silence", id, nil
}

// recordSuppression writes the append-only trace for the first decision a
// rule makes on a pair. Concurrent passes converge on one row; losing the
// race still ends with the trace present.
func recordSuppression(ctx context.Context, tx pgx.Tx, tenant, incident, route uuid.UUID, kind string, ruleID uuid.UUID) error {
	column := "silence_id"
	if kind == "rule_link" {
		column = "rule_link_id"
	}
	_, err := tx.Exec(ctx, `INSERT INTO platform.notification_suppressions(tenant_id,suppression_id,`+column+`,incident_id,route_id) VALUES($1,$2,$3,$4,$5) ON CONFLICT(tenant_id,incident_id,route_id,`+column+") DO NOTHING",
		tenant, uuid.Must(uuid.NewV7()), ruleID, incident, route)
	return err
}

// loadRuleName resolves a human-readable reference for a suppression or a
// denial message; unknown ids keep an honest generic reference.
func loadRuleName(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, kind string, ruleID uuid.UUID) string {
	table, column := "platform.notification_silences", "silence_id"
	if kind == "rule_link" {
		table, column = "platform.notification_rule_links", "rule_link_id"
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT name FROM `+table+` WHERE tenant_id=$1 AND `+column+`=$2`, tenant, ruleID).Scan(&name)
	if err != nil {
		return fmt.Sprintf("%s/%s", kind, ruleID)
	}
	return fmt.Sprintf("%s/%s", kind, name)
}
