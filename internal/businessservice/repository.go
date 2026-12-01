package businessservice

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	"ops-platform/internal/graph"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
)

type Repository struct{ Pool persistence.TxBeginner }

// AuthorizeWrite runs before the replay ledger and covers both the old service
// and every proposed reference. It does not trust caller-provided namespaces.
func (r Repository) AuthorizeWrite(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, id uuid.UUID, input Input) error {
	if err := input.Validate(actor.TenantID, id != uuid.Nil); err != nil {
		return err
	}
	scope, err := Scope(ctx, tx, actor, input.ClusterUID)
	if err != nil {
		return err
	}
	previous := []Resource{}
	if id != uuid.Nil {
		old, err := load(ctx, tx, actor, id, true)
		if err != nil {
			return err
		}
		if old.ClusterUID != input.ClusterUID {
			return ErrInvalid
		}
		previous = old.Resources
	}
	for _, canonical := range input.ResourceCanonicalIDs {
		var ns string
		err := tx.QueryRow(ctx, `SELECT namespace FROM platform.resource_entities WHERE tenant_id=$1 AND canonical_id=$2`, actor.TenantID, canonical).Scan(&ns)
		if errors.Is(err, pgx.ErrNoRows) {
			i := slices.IndexFunc(previous, func(ref Resource) bool { return ref.CanonicalID == canonical })
			if i < 0 {
				return ErrForbidden
			}
			ns = previous[i].Namespace
		} else if err != nil {
			return err
		}
		if !scope.Allows(canonical, ns) {
			return ErrForbidden
		}
	}
	return nil
}

// Scope is rebuilt in the consuming transaction, including replay. A platform
// administrator without an operator grant never inherits business authority.
func Scope(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, cluster string) (graph.Scope, error) {
	if tx == nil || actor.TenantID == uuid.Nil || actor.Subject == "" || !auth.HasRole(auth.WithRequestContext(ctx, actor), auth.Operator) {
		return graph.Scope{}, ErrForbidden
	}
	s, err := graph.EffectiveTx(ctx, tx, actor.TenantID.String(), actor.Subject, cluster, true)
	if err != nil {
		return s, ErrForbidden
	}
	if s.Namespaces == nil {
		s.Namespaces = []string{}
	}
	if s.Resources == nil {
		s.Resources = []string{}
	}
	return s, nil
}

func (r Repository) Get(ctx context.Context, actor auth.RequestContext, id uuid.UUID) (Service, error) {
	var out Service
	err := persistence.WithTenantTx(ctx, r.Pool, actor.TenantID, func(tx pgx.Tx) error {
		var err error
		out, err = load(ctx, tx, actor, id, false)
		return err
	})
	return out, err
}

func (r Repository) List(ctx context.Context, actor auth.RequestContext, cluster, canonical string, after uuid.UUID, limit int) ([]Service, *uuid.UUID, error) {
	out := []Service{}
	var next *uuid.UUID
	if !label(cluster, 512) || limit < 1 || limit > 100 {
		return out, next, ErrInvalid
	}
	if canonical != "" {
		id, err := resource.ParseCanonicalID(canonical)
		if err != nil || id.Tenant != actor.TenantID.String() || id.Scope != cluster {
			return out, next, ErrInvalid
		}
	}
	err := persistence.WithTenantTx(ctx, r.Pool, actor.TenantID, func(tx pgx.Tx) error {
		scope, err := Scope(ctx, tx, actor, cluster)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT b.service_id FROM platform.business_services b
 WHERE b.tenant_id=$1 AND b.cluster_uid=$2 AND ($3::uuid IS NULL OR b.service_id>$3)
 AND NOT EXISTS(SELECT 1 FROM unnest(b.namespace_scope) ns WHERE NOT ($4 OR ns=ANY($5::text[])))
 AND (cardinality($6::text[])=0 OR EXISTS(SELECT 1 FROM platform.business_service_resources r WHERE r.tenant_id=b.tenant_id AND r.service_id=b.service_id))
 AND NOT EXISTS(SELECT 1 FROM platform.business_service_resources r WHERE r.tenant_id=b.tenant_id AND r.service_id=b.service_id
   AND (NOT ($4 OR r.namespace=ANY($5::text[])) OR NOT (cardinality($6::text[])=0 OR r.canonical_id=ANY($6::text[]))))
 AND ($7='' OR EXISTS(SELECT 1 FROM platform.business_service_resources r WHERE r.tenant_id=b.tenant_id AND r.service_id=b.service_id AND r.canonical_id=$7))
 ORDER BY b.service_id LIMIT $8`, actor.TenantID, cluster, nullableUUID(after), scope.ClusterScoped, scope.Namespaces, scope.Resources, canonical, limit+1)
		if err != nil {
			return err
		}
		ids := []uuid.UUID{}
		for rows.Next() {
			var id uuid.UUID
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(ids) > limit {
			last := ids[limit-1]
			next = &last
			ids = ids[:limit]
		}
		for _, id := range ids {
			item, err := load(ctx, tx, actor, id, false)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return nil
	})
	return out, next, err
}

func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func load(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, id uuid.UUID, lock bool) (Service, error) {
	out := Service{Resources: []Resource{}, ResponsibleMembers: []Member{}}
	query := `SELECT tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,revision,created_at,updated_at FROM platform.business_services WHERE tenant_id=$1 AND service_id=$2`
	if lock {
		query += " FOR UPDATE"
	} else {
		query += " FOR SHARE"
	}
	err := tx.QueryRow(ctx, query, actor.TenantID, id).Scan(&out.TenantID, &out.ServiceID, &out.ClusterUID, &out.NamespaceScope, &out.Name, &out.Environment, &out.Team, &out.Revision, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	scope, err := Scope(ctx, tx, actor, out.ClusterUID)
	if err != nil {
		return out, err
	}
	for _, ns := range out.NamespaceScope {
		if !scope.ClusterScoped && !slices.Contains(scope.Namespaces, ns) {
			return out, ErrForbidden
		}
	}
	rows, err := tx.Query(ctx, `SELECT r.canonical_id,r.namespace,COALESCE(e.name,r.name),r.kind,
 CASE WHEN e.canonical_id IS NULL THEN 'unavailable' WHEN e.deleted_at IS NOT NULL THEN 'retired'
 WHEN EXISTS(SELECT 1 FROM platform.resource_aliases a JOIN platform.source_registrations s USING(tenant_id,source_id)
   WHERE a.tenant_id=r.tenant_id AND a.canonical_id=r.canonical_id AND s.status='active'
     AND s.data_scope_mapping->'scopes'->'cluster' ? $3
     AND (r.namespace='' OR s.data_scope_mapping->'scopes'->'namespace' ? r.namespace)) THEN 'observed' ELSE 'unavailable' END,e.observed_at
 FROM platform.business_service_resources r LEFT JOIN platform.resource_entities e USING(tenant_id,canonical_id)
 WHERE r.tenant_id=$1 AND r.service_id=$2 ORDER BY r.canonical_id`, actor.TenantID, id, out.ClusterUID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var ref Resource
		if err = rows.Scan(&ref.CanonicalID, &ref.Namespace, &ref.Name, &ref.Kind, &ref.State, &ref.LastObservedAt); err != nil {
			rows.Close()
			return out, err
		}
		out.Resources = append(out.Resources, ref)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if len(out.Resources) == 0 && len(scope.Resources) > 0 {
		return out, ErrForbidden
	}
	for _, ref := range out.Resources {
		if !scope.Allows(ref.CanonicalID, ref.Namespace) {
			return out, ErrForbidden
		}
	}
	rows, err = tx.Query(ctx, `SELECT user_id,display_name FROM platform.business_service_members WHERE tenant_id=$1 AND service_id=$2 ORDER BY user_id`, actor.TenantID, id)
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for rows.Next() {
		var m Member
		if err = rows.Scan(&m.UserID, &m.DisplayName); err != nil {
			rows.Close()
			return out, err
		}
		m.State = "unavailable"
		out.ResponsibleMembers = append(out.ResponsibleMembers, m)
		ids = append(ids, m.UserID)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	eligible, _, err := members(ctx, tx, actor.TenantID, out.ClusterUID, out.NamespaceScope, ids, uuid.Nil, 100)
	if err != nil {
		return out, err
	}
	for i := range out.ResponsibleMembers {
		if slices.ContainsFunc(eligible, func(m Member) bool { return m.UserID == out.ResponsibleMembers[i].UserID }) {
			out.ResponsibleMembers[i].State = "eligible"
		}
	}
	return out, nil
}

func members(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, cluster string, ns []string, ids []uuid.UUID, after uuid.UUID, limit int) ([]Member, *uuid.UUID, error) {
	out := []Member{}
	var next *uuid.UUID
	if limit < 1 || limit > 100 {
		return out, next, ErrInvalid
	}
	rows, err := tx.Query(ctx, `SELECT user_id,display_name FROM identity.business_service_members($1,$2,$3,$4,$5,$6)`, tenant, cluster, ns, ids, nullableUUID(after), limit+1)
	if err != nil {
		return out, next, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Member
		if err = rows.Scan(&m.UserID, &m.DisplayName); err != nil {
			return out, next, err
		}
		m.State = "eligible"
		out = append(out, m)
	}
	if len(out) > limit {
		last := out[limit-1].UserID
		next = &last
		out = out[:limit]
	}
	return out, next, rows.Err()
}

func resourceRefs(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, cluster string, ids []string, previous []Resource) ([]Resource, error) {
	scope, err := Scope(ctx, tx, actor, cluster)
	if err != nil {
		return nil, err
	}
	out := []Resource{}
	for _, id := range ids {
		ref := Resource{CanonicalID: id, State: "observed"}
		var retired bool
		err := tx.QueryRow(ctx, `SELECT namespace,name,kind,deleted_at IS NOT NULL,observed_at FROM platform.resource_entities WHERE tenant_id=$1 AND canonical_id=$2`, actor.TenantID, id).Scan(&ref.Namespace, &ref.Name, &ref.Kind, &retired, &ref.LastObservedAt)
		index := slices.IndexFunc(previous, func(v Resource) bool { return v.CanonicalID == id })
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && retired) {
			if index < 0 {
				return nil, ErrForbidden
			}
			ref = previous[index]
		} else if err != nil {
			return nil, err
		}
		if !scope.Allows(id, ref.Namespace) {
			return nil, ErrForbidden
		}
		out = append(out, ref)
	}
	return out, nil
}

func (r Repository) Candidates(ctx context.Context, actor auth.RequestContext, cluster string, ids []string, serviceID, after uuid.UUID, limit int) ([]Member, *uuid.UUID, error) {
	out := []Member{}
	var next *uuid.UUID
	if !label(cluster, 512) || (len(ids) < 1 && serviceID == uuid.Nil) || len(ids) > MaxResources {
		return out, next, ErrInvalid
	}
	seen := map[string]bool{}
	for _, raw := range ids {
		id, err := resource.ParseCanonicalID(raw)
		if err != nil || id.Tenant != actor.TenantID.String() || id.Scope != cluster || seen[raw] {
			return out, next, ErrInvalid
		}
		seen[raw] = true
	}
	err := persistence.WithTenantTx(ctx, r.Pool, actor.TenantID, func(tx pgx.Tx) error {
		var previous []Resource
		var previousScope []string
		if serviceID != uuid.Nil {
			old, err := load(ctx, tx, actor, serviceID, false)
			if err != nil {
				return err
			}
			if old.ClusterUID != cluster {
				return ErrInvalid
			}
			previous = old.Resources
			previousScope = old.NamespaceScope
		}
		refs, err := resourceRefs(ctx, tx, actor, cluster, ids, previous)
		if err != nil {
			return err
		}
		ns := namespaces(refs)
		if len(ns) == 0 {
			ns = previousScope
		}
		out, next, err = members(ctx, tx, actor.TenantID, cluster, ns, nil, after, limit)
		return err
	})
	return out, next, err
}

// Save shares the HTTP ledger's transaction, so version, references, immutable
// revision, audit and the replay response either all commit or all roll back.
func (r Repository) Save(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, id uuid.UUID, input Input) (Service, error) {
	if err := input.Validate(actor.TenantID, id != uuid.Nil); err != nil {
		return Service{}, err
	}
	if _, err := Scope(ctx, tx, actor, input.ClusterUID); err != nil {
		return Service{}, err
	}
	var previous Service
	var err error
	if id != uuid.Nil {
		previous, err = load(ctx, tx, actor, id, true)
		if err != nil {
			return Service{}, err
		}
		if previous.ClusterUID != input.ClusterUID {
			return Service{}, ErrInvalid
		}
		if previous.Revision != *input.ExpectedRevision {
			return Service{}, ErrConflict
		}
	}
	refs, err := resourceRefs(ctx, tx, actor, input.ClusterUID, input.ResourceCanonicalIDs, previous.Resources)
	if err != nil {
		return Service{}, err
	}
	ns := namespaces(refs)
	if len(ns) == 0 {
		ns = previous.NamespaceScope
	}
	eligible, _, err := members(ctx, tx, actor.TenantID, input.ClusterUID, ns, input.ResponsibleUserIDs, uuid.Nil, 100)
	if err != nil {
		return Service{}, err
	}
	if len(eligible) != len(input.ResponsibleUserIDs) {
		return Service{}, ErrMember
	}
	creating := id == uuid.Nil
	if creating {
		id = uuid.Must(uuid.NewV7())
		_, err = tx.Exec(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`, actor.TenantID, id, input.ClusterUID, ns, input.Name, input.Environment, input.Team, actor.Subject)
	} else {
		_, err = tx.Exec(ctx, `UPDATE platform.business_services SET name=$3,environment=$4,team=$5,revision=revision+1,updated_by=$6,namespace_scope=$7,updated_at=clock_timestamp() WHERE tenant_id=$1 AND service_id=$2`, actor.TenantID, id, input.Name, input.Environment, input.Team, actor.Subject, ns)
	}
	if err != nil {
		return Service{}, err
	}
	for _, table := range []string{"business_service_resources", "business_service_members"} {
		if _, err = tx.Exec(ctx, "DELETE FROM platform."+table+" WHERE tenant_id=$1 AND service_id=$2", actor.TenantID, id); err != nil {
			return Service{}, err
		}
	}
	for _, ref := range refs {
		if _, err = tx.Exec(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) VALUES($1,$2,$3,$4,$5,$6)`, actor.TenantID, id, ref.CanonicalID, ref.Namespace, ref.Name, ref.Kind); err != nil {
			return Service{}, err
		}
	}
	for _, member := range eligible {
		if _, err = tx.Exec(ctx, `INSERT INTO platform.business_service_members(tenant_id,service_id,user_id,display_name) VALUES($1,$2,$3,$4)`, actor.TenantID, id, member.UserID, member.DisplayName); err != nil {
			return Service{}, err
		}
	}
	out, err := load(ctx, tx, actor, id, false)
	if err != nil {
		return Service{}, err
	}
	snapshot, err := json.Marshal(out)
	if err != nil {
		return Service{}, err
	}
	if len(snapshot) > 60<<10 {
		return Service{}, ErrInvalid
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.business_service_revisions(tenant_id,service_id,revision,snapshot,recorded_by) VALUES($1,$2,$3,$4,$5)`, actor.TenantID, id, out.Revision, snapshot, actor.Subject); err != nil {
		return Service{}, err
	}
	event := "business_service.updated"
	if creating {
		event = "business_service.created"
	}
	_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: event, EntityKind: "business_service", EntityID: id, Subject: actor.Subject, Payload: map[string]any{"revision": out.Revision, "previousRevision": previous.Revision, "resourceCanonicalIds": input.ResourceCanonicalIDs, "responsibleUserIds": input.ResponsibleUserIDs}})
	return out, err
}
