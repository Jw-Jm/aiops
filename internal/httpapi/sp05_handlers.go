package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"ops-platform/internal/auth"
	"ops-platform/internal/finding"
	"ops-platform/internal/graph"
	"ops-platform/internal/incident"
	"ops-platform/internal/persistence"
	"ops-platform/internal/rca"
	"ops-platform/internal/source"
	"strconv"
	"strings"
)

type IngestionBinding struct {
	Tenant, Subject, SourceID                string
	RegistrationRevision, CredentialRevision int64
}
type SP05Handlers struct {
	GraphAPI *SP04Handlers
	Pool     persistence.TxBeginner
	Enabled  bool
	Bindings []IngestionBinding
}

func (h *SP05Handlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Authorization")
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeSP04Error(w, 401, "UNAUTHENTICATED", "verified identity required", false, "")
		return
	}
	fail := func(err error) {
		code, status := "SOURCE_DEGRADED", 503
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			code, status = "NOT_FOUND", 404
		case errors.Is(err, graph.ErrScope), errors.Is(err, finding.ErrUnauthorized):
			code, status = "FORBIDDEN", 403
		case errors.Is(err, finding.ErrConflict):
			code, status = "IDEMPOTENCY_CONFLICT", 409
		case errors.Is(err, incident.ErrRevision), errors.Is(err, rca.ErrStale):
			code, status = "STALE_CONTEXT", 409
		case errors.Is(err, incident.ErrAssigned):
			code, status = "ASSIGNMENT_CONFLICT", 409
		case errors.Is(err, incident.ErrTransition), errors.Is(err, finding.ErrInvalid):
			code, status = "INVALID_ARGUMENT", 400
		}
		writeSP04Error(w, status, code, "SP05 request failed", status == 503, request.RequestID)
	}
	if !h.Enabled {
		writeSP04Error(w, 409, "CAPABILITY_DISABLED", "SP05 runtime is disabled", false, request.RequestID)
		return
	}
	if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/v1/incidents") {
		if _, ok := TransactionFromContext(r.Context()); !ok {
			h.serveMutation(w, r)
			return
		}
	}
	if r.URL.Path == "/api/v1/findings:ingest" && r.Method == "POST" {
		writeSP04Error(w, 409, "CAPABILITY_DISABLED", "historical ingestion contract is unverified; explicitly bound publishers require finding-envelope/v2 and /api/v2/findings:ingest", false, request.RequestID)
		return
	}
	if r.URL.Path == "/api/v2/findings:ingest" && r.Method == "POST" {
		var b *IngestionBinding
		for index := range h.Bindings {
			v := &h.Bindings[index]
			if v.Tenant == request.TenantID.String() && v.Subject == request.Subject {
				if b != nil {
					fail(finding.ErrUnauthorized)
					return
				}
				b = v
			}
		}
		if b == nil {
			fail(finding.ErrUnauthorized)
			return
		}
		var e finding.Envelope
		if decodeSP05(r, &e) != nil || r.Header.Get("Idempotency-Key") == "" || r.Header.Get("Idempotency-Key") != e.IdempotencyKey {
			fail(finding.ErrInvalid)
			return
		}
		bound := source.BoundSourceContext{TenantID: request.TenantID, SourceID: uuid.MustParse(b.SourceID), RegistrationRevision: b.RegistrationRevision, CredentialRevision: b.CredentialRevision}
		err := persistence.WithTenantTx(r.Context(), h.Pool, request.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(r.Context(), `SELECT s.cluster_id,c.cluster_uid FROM platform.source_registrations s JOIN platform.cluster_registrations c USING(tenant_id,cluster_id) WHERE s.tenant_id=$1 AND s.source_id=$2`, request.TenantID, b.SourceID).Scan(&bound.ClusterID, &bound.ClusterUID)
		})
		if err != nil {
			fail(err)
			return
		}
		scope, err := (graph.Authorization{Pool: h.Pool}).Effective(r.Context(), request.TenantID.String(), request.Subject, bound.ClusterUID)
		if err != nil || !scope.Allows(e.ResourceCanonicalID, e.Namespace) {
			fail(graph.ErrScope)
			return
		}
		f, d, err := (finding.Service{Pool: h.Pool}).Ingest(r.Context(), bound, e)
		if err != nil {
			fail(err)
			return
		}
		current, err := (graph.Authorization{Pool: h.Pool}).Effective(r.Context(), scope.Tenant, request.Subject, scope.Cluster)
		if err != nil || graph.ScopeDigest(scope) != graph.ScopeDigest(current) {
			fail(graph.ErrScope)
			return
		}
		writeJSON(w, 200, map[string]any{"data": map[string]any{"finding": f, "disposition": d}, "requestId": request.RequestID})
		return
	}
	if r.Method == "GET" {
		data, next, err := h.read(r.Context(), request, r)
		if err != nil {
			fail(err)
			return
		}
		if next != "" {
			writeJSON(w, 200, map[string]any{"data": data, "meta": map[string]any{"nextCursor": next}, "requestId": request.RequestID})
		} else {
			writeJSON(w, 200, map[string]any{"data": data, "meta": map[string]any{}, "requestId": request.RequestID})
		}
		return
	}
	// Mutation replay must still execute current authorization. The service CAS
	// and timeline are business semantics; the common ledger stores transport replay.
	path := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/incidents/"), "/")
	if path[0] == "" || r.Method != "POST" || len(path) < 2 || len(path) > 3 {
		fail(pgx.ErrNoRows)
		return
	}
	if len(path) == 3 && !(path[1] == "follow-ups" && (strings.HasSuffix(path[2], ":complete") || strings.HasSuffix(path[2], ":reopen"))) {
		fail(pgx.ErrNoRows)
		return
	}
	var i incident.Incident
	err := persistence.WithTenantTx(r.Context(), h.Pool, request.TenantID, func(tx pgx.Tx) error {
		var err error
		i, err = incident.Load(r.Context(), tx, request.TenantID, path[0], false)
		return err
	})
	if err != nil {
		fail(err)
		return
	}
	scope, err := (graph.Authorization{Pool: h.Pool}).Effective(r.Context(), request.TenantID.String(), request.Subject, i.ClusterUID)
	if err != nil || !scope.Allows(i.ResourceCanonicalID, i.Namespace) {
		fail(graph.ErrScope)
		return
	}
	mutationPool := h.Pool
	if tx, ok := TransactionFromContext(r.Context()); ok {
		mutationPool = tx
	}
	service := incident.Service{Pool: mutationPool}
	adminOverride := auth.HasRole(r.Context(), auth.PlatformAdmin)
	var out incident.Incident
	var comment map[string]any
	var followUp incident.FollowUp
	switch {
	case len(path) == 2 && path[1] == "transition":
		var c incident.Change
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.Change(r.Context(), scope, request.Subject, i.IncidentID, c)
	case len(path) == 2 && path[1] == "merge":
		var c struct {
			SourceID         string `json:"sourceIncidentId"`
			TargetID         string `json:"targetIncidentId"`
			TargetRevision   int64  `json:"targetRevision"`
			ExpectedRevision int64  `json:"expectedRevision"`
			Reason           string `json:"reason"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.Merge(r.Context(), scope, request.Subject, c.TargetID, i.IncidentID, c.Reason, c.TargetRevision, c.ExpectedRevision)
	case len(path) == 2 && path[1] == "split":
		var c struct {
			ExpectedRevision int64    `json:"expectedRevision"`
			FindingIDs       []string `json:"findingIds"`
			Reason           string   `json:"reason"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.Split(r.Context(), scope, request.Subject, i.IncidentID, c.Reason, c.ExpectedRevision, c.FindingIDs)
	case len(path) == 2 && path[1] == "claim":
		var c struct {
			ExpectedRevision int64  `json:"expectedRevision"`
			Note             string `json:"note"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.Claim(r.Context(), scope, request.Subject, i.IncidentID, c.ExpectedRevision, c.Note)
	case len(path) == 2 && path[1] == "transfer":
		var c struct {
			ExpectedRevision int64  `json:"expectedRevision"`
			ToSubject        string `json:"toSubject"`
			Reason           string `json:"reason"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.Transfer(r.Context(), scope, request.Subject, i.IncidentID, c.ToSubject, c.Reason, c.ExpectedRevision, adminOverride)
	case len(path) == 2 && path[1] == "comments":
		var c struct {
			Body   string `json:"body"`
			Impact string `json:"impact"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		comment, err = service.Comment(r.Context(), scope, request.Subject, i.IncidentID, c.Body, c.Impact)
	case len(path) == 2 && path[1] == "follow-ups":
		var c struct {
			Title        string `json:"title"`
			Detail       string `json:"detail"`
			OwnerSubject string `json:"ownerSubject"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		followUp, err = service.CreateFollowUp(r.Context(), scope, request.Subject, i.IncidentID, c.Title, c.Detail, c.OwnerSubject)
	case len(path) == 3 && path[1] == "follow-ups" && strings.HasSuffix(path[2], ":complete"):
		var c struct {
			Note string `json:"note"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		followUp, err = service.CompleteFollowUp(r.Context(), scope, request.Subject, i.IncidentID, strings.TrimSuffix(path[2], ":complete"), c.Note, adminOverride)
	case len(path) == 3 && path[1] == "follow-ups" && strings.HasSuffix(path[2], ":reopen"):
		var c struct {
			Note string `json:"note"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		followUp, err = service.ReopenFollowUp(r.Context(), scope, request.Subject, i.IncidentID, strings.TrimSuffix(path[2], ":reopen"), adminOverride)
	case len(path) == 2 && path[1] == "alert-links":
		var c struct {
			ExpectedRevision int64    `json:"expectedRevision"`
			FindingIDs       []string `json:"findingIds"`
			Action           string   `json:"action"`
			Reason           string   `json:"reason"`
		}
		if decodeSP05(r, &c) != nil {
			fail(finding.ErrInvalid)
			return
		}
		out, err = service.AlertLinks(r.Context(), scope, request.Subject, i.IncidentID, c.Action, c.FindingIDs, c.Reason, c.ExpectedRevision)
	default:
		err = pgx.ErrNoRows
	}
	if err != nil {
		fail(err)
		return
	}
	if comment != nil {
		writeJSON(w, 200, map[string]any{"data": comment, "requestId": request.RequestID})
		return
	}
	if followUp.FollowUpID != "" {
		writeJSON(w, 200, map[string]any{"data": followUp, "requestId": request.RequestID})
		return
	}
	writeJSON(w, 200, map[string]any{"data": out, "requestId": request.RequestID})
}
func decodeSP05(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, (64<<10)+1))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return finding.ErrInvalid
	}
	return nil
}

func (h *SP05Handlers) read(ctx context.Context, actor auth.RequestContext, r *http.Request) (data any, next string, readErr error) {
	path := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	if len(path) == 0 || (path[0] != "findings" && path[0] != "incidents") {
		return nil, "", pgx.ErrNoRows
	}
	cluster := r.URL.Query().Get("clusterUid")
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return nil, "", finding.ErrInvalid
		}
		limit = n
	}
	var incidentItem incident.Incident
	var f finding.Finding
	if len(path) > 1 {
		if _, err := uuid.Parse(path[1]); err != nil {
			return nil, "", finding.ErrInvalid
		}
		err := persistence.WithTenantTx(ctx, h.Pool, actor.TenantID, func(tx pgx.Tx) error {
			var err error
			if path[0] == "findings" {
				f, err = finding.Load(ctx, tx, actor.TenantID, path[1])
				cluster = f.ClusterUID
			} else {
				incidentItem, err = incident.Load(ctx, tx, actor.TenantID, path[1], false)
				cluster = incidentItem.ClusterUID
			}
			return err
		})
		if err != nil {
			return nil, "", err
		}
	}
	scope, err := (graph.Authorization{Pool: h.Pool}).Effective(ctx, actor.TenantID.String(), actor.Subject, cluster)
	if err != nil {
		return nil, "", graph.ErrScope
	}
	grantScope := scope
	var service *businessServiceFilter
	if len(path) == 1 {
		dataset := "findings.occurrences"
		if path[0] == "incidents" {
			dataset = "incidents.records"
		}
		scope, r, err = assistantDrill(ctx, h.Pool, actor, r, dataset, scope)
		if err != nil {
			return nil, "", graph.ErrScope
		}
		service, err = h.serviceFilter(ctx, actor, r, cluster)
		if err != nil {
			return nil, "", err
		}
		if service != nil {
			r = r.WithContext(context.WithValue(r.Context(), businessServiceFilterKey{}, service))
		}
	}
	defer func() {
		if readErr == nil {
			current, err := (graph.Authorization{Pool: h.Pool}).Effective(ctx, scope.Tenant, actor.Subject, scope.Cluster)
			if err != nil || graph.ScopeDigest(current) != graph.ScopeDigest(grantScope) {
				data = nil
				next = ""
				readErr = graph.ErrScope
			}
			if readErr == nil && service != nil {
				latest, err := h.serviceFilter(ctx, actor, r, cluster)
				if err != nil {
					data = nil
					next = ""
					readErr = err
				} else if latest.Revision != service.Revision {
					data = nil
					next = ""
					readErr = rca.ErrStale
				}
			}
		}
	}()
	if len(path) > 1 {
		if path[0] == "findings" {
			if len(path) != 2 {
				return nil, "", pgx.ErrNoRows
			}
			if !scope.Allows(f.ResourceCanonicalID, f.Namespace) {
				return nil, "", graph.ErrScope
			}
			return f, "", nil
		}
		if !scope.Allows(incidentItem.ResourceCanonicalID, incidentItem.Namespace) {
			return nil, "", graph.ErrScope
		}
		if err := h.authorizeIncidentRead(ctx, actor, scope, incidentItem); err != nil {
			return nil, "", err
		}
		if len(path) == 2 {
			return incidentItem, "", nil
		}
		if len(path) == 3 && (path[2] == "timeline" || path[2] == "evidence" || path[2] == "follow-ups") {
			return h.incidentPage(ctx, actor, scope, incidentItem, r, path[2], limit)
		}
		if len(path) == 4 && path[2] == "rca" && path[3] == "revisions" {
			return h.incidentPage(ctx, actor, scope, incidentItem, r, "rca/revisions", limit)
		}
		if path[2] == "rca" {
			if len(path) != 3 && !(len(path) == 5 && path[3] == "revisions") {
				return nil, "", pgx.ErrNoRows
			}
			revision := incidentItem.CurrentRCARevision
			if len(path) == 5 && path[3] == "revisions" {
				revision, err = strconv.ParseInt(path[4], 10, 64)
				if err != nil || revision < 1 {
					return nil, "", finding.ErrInvalid
				}
			}
			if revision == 0 {
				return nil, "", pgx.ErrNoRows
			}
			rev, err := (rca.Repository{Pool: h.Pool}).Read(ctx, actor.TenantID, incidentItem.IncidentID, revision)
			if err != nil {
				return nil, "", err
			}
			if err := h.authorizeRCARead(ctx, actor, scope, rev); err != nil {
				return nil, "", err
			}
			if len(path) == 3 {
				view, err := h.currentRCAView(ctx, actor, scope, incidentItem, rev)
				return view, "", err
			}
			return rev, "", nil
		}

		return nil, "", pgx.ErrNoRows
	}
	query := r.URL.Query()
	query.Del("cursor")
	digest := graph.ScopeDigest(grantScope)
	queryHash := finding.Hash([]string{path[0], query.Encode()})
	cursorScope := graph.ScopeDigest([]any{actor.TenantID.String(), actor.Subject, scope})
	if service != nil {
		cursorScope = graph.ScopeDigest([]any{actor.TenantID.String(), actor.Subject, scope, service})
	}
	after := ""
	if token := r.URL.Query().Get("cursor"); token != "" {
		var cursor graphCursor
		if h.GraphAPI == nil || len(h.GraphAPI.SigningKey) != ed25519.PrivateKeySize || decodeCursor(h.GraphAPI.SigningKey.Public().(ed25519.PublicKey), token, &cursor) != nil || cursor.ScopeDigest != cursorScope || cursor.QueryDigest != queryHash {
			return nil, "", rca.ErrStale
		}
		after = cursor.After
	}
	items := []json.RawMessage{}
	ids := []string{}
	err = persistence.WithTenantTx(ctx, h.Pool, actor.TenantID, func(tx pgx.Tx) error {
		sql, args, err := sp05ListSQL(path[0], actor.TenantID, cluster, after, scope, limit, r)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sql, args...)

		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				return err
			}
			items = append(items, json.RawMessage(raw))
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	if path[0] == "incidents" {
		for index := 0; index < len(items) && index < limit; index++ {
			var item map[string]json.RawMessage
			if err := json.Unmarshal(items[index], &item); err != nil {
				return nil, "", err
			}
			var revision int64
			if err := json.Unmarshal(item["currentRcaRevision"], &revision); err != nil {
				return nil, "", err
			}
			if revision < 1 {
				continue
			}
			// Match overview disclosure: frozen inputs must still be authorized.
			rev, err := (rca.Repository{Pool: h.Pool}).Read(ctx, actor.TenantID, ids[index], revision)
			if err != nil || h.authorizeRCARead(ctx, actor, scope, rev) != nil {
				continue
			}
			item["rcaStatus"], err = json.Marshal(rev.Result.Status)
			if err != nil {
				return nil, "", err
			}
			items[index], err = json.Marshal(item)
			if err != nil {
				return nil, "", err
			}
		}
	}
	current, err := (graph.Authorization{Pool: h.Pool}).Effective(ctx, scope.Tenant, actor.Subject, scope.Cluster)
	if err != nil || graph.ScopeDigest(current) != digest {
		return nil, "", rca.ErrStale
	}
	next = ""
	if len(items) > limit {
		if h.GraphAPI == nil || len(h.GraphAPI.SigningKey) != ed25519.PrivateKeySize {
			return nil, "", errors.New("pagination signing unavailable")
		}
		next, err = encodeCursor(h.GraphAPI.SigningKey, graphCursor{After: ids[limit-1], ScopeDigest: cursorScope, QueryDigest: queryHash})
		if err != nil {
			return nil, "", err
		}
		items = items[:limit]
	}
	return items, next, nil
}
