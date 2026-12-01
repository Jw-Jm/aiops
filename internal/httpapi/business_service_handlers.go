package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/auth"
	"ops-platform/internal/businessservice"
	"ops-platform/internal/contract"
	"ops-platform/internal/persistence"
)

const businessServicesPath = "/api/v1/business-services"

type BusinessServiceHandlers struct{ Pool persistence.TxBeginner }

func businessServiceError(w http.ResponseWriter, actor auth.RequestContext, err error) {
	status, code, message := 503, "SOURCE_DEGRADED", "业务归属暂时不可用"
	switch {
	case errors.Is(err, businessservice.ErrInvalid):
		status, code, message = 400, "INVALID_ARGUMENT", "请核对服务、环境、团队及有效资源和负责人"
	case errors.Is(err, businessservice.ErrMember):
		status, code, message = 400, "INVALID_ARGUMENT", "负责人当前不具备全部关联资源的处理权限，请重新选择"
	case errors.Is(err, businessservice.ErrConflict):
		status, code, message = 409, "STALE_CONTEXT", "服务版本已变化，请刷新后重新核对"
	case errors.Is(err, businessservice.ErrForbidden), errors.Is(err, businessservice.ErrNotFound):
		status, code, message = 404, "NOT_FOUND", "服务不存在或不在当前授权范围内"
	}
	writeSP04Error(w, status, code, message, status == 503, actor.RequestID)
}

func (h BusinessServiceHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeSP04Error(w, 401, "UNAUTHENTICATED", "verified identity required", false, "")
		return
	}
	if !auth.HasRole(r.Context(), auth.Operator) {
		writeSP04Error(w, 403, "FORBIDDEN", "operator access required", false, actor.RequestID)
		return
	}
	if h.Pool == nil {
		businessServiceError(w, actor, errors.New("pool unavailable"))
		return
	}
	repo := businessservice.Repository{Pool: h.Pool}
	var id uuid.UUID
	if r.URL.Path != businessServicesPath && r.URL.Path != businessServicesPath+"/member-candidates" {
		var err error
		id, err = uuid.Parse(strings.TrimPrefix(r.URL.Path, businessServicesPath+"/"))
		if err != nil || id == uuid.Nil {
			businessServiceError(w, actor, businessservice.ErrNotFound)
			return
		}
	}
	if r.Method == http.MethodGet {
		if id != uuid.Nil {
			item, err := repo.Get(r.Context(), actor, id)
			if err != nil {
				businessServiceError(w, actor, err)
				return
			}
			writeJSON(w, 200, map[string]any{"data": item, "requestId": actor.RequestID})
			return
		}
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > 100 {
				businessServiceError(w, actor, businessservice.ErrInvalid)
				return
			}
			limit = v
		}
		after := uuid.Nil
		if raw := r.URL.Query().Get("cursor"); raw != "" {
			v, err := uuid.Parse(raw)
			if err != nil || v == uuid.Nil {
				businessServiceError(w, actor, businessservice.ErrInvalid)
				return
			}
			after = v
		}
		cluster := r.URL.Query().Get("clusterUid")
		var data any
		var next *uuid.UUID
		var err error
		if r.URL.Path == businessServicesPath+"/member-candidates" {
			serviceID := uuid.Nil
			if raw := r.URL.Query().Get("serviceId"); raw != "" {
				serviceID, err = uuid.Parse(raw)
				if err != nil || serviceID == uuid.Nil {
					businessServiceError(w, actor, businessservice.ErrInvalid)
					return
				}
			}
			data, next, err = repo.Candidates(r.Context(), actor, cluster, r.URL.Query()["canonicalIds"], serviceID, after, limit)
		} else {
			data, next, err = repo.List(r.Context(), actor, cluster, r.URL.Query().Get("canonicalId"), after, limit)
		}
		if err != nil {
			businessServiceError(w, actor, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": data, "meta": map[string]any{"nextCursor": next}, "requestId": actor.RequestID})
		return
	}
	if (r.Method != http.MethodPost || r.URL.Path != businessServicesPath) && (r.Method != http.MethodPatch || id == uuid.Nil) {
		writeSP04Error(w, 405, "INVALID_ARGUMENT", "method is unavailable", false, actor.RequestID)
		return
	}
	if r.URL.RawQuery != "" {
		businessServiceError(w, actor, businessservice.ErrInvalid)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	fragment := "create"
	if id != uuid.Nil {
		fragment = "update"
	}
	if err != nil || len(raw) > 64<<10 || contract.Validate("https://ops.local/schemas/business-service/v1#/$defs/"+fragment, raw) != nil {
		businessServiceError(w, actor, businessservice.ErrInvalid)
		return
	}
	var input businessservice.Input
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err != nil || len(raw) > 64<<10 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Validate(actor.TenantID, id != uuid.Nil) != nil {
		businessServiceError(w, actor, businessservice.ErrInvalid)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	ledger := IdempotencyMiddleware{Pool: h.Pool,
		Resolve: func(*http.Request) (persistence.Scope, error) {
			return persistence.Scope{TenantID: actor.TenantID, Subject: actor.Subject, Operation: r.Method + " " + r.URL.Path}, nil
		},
		Authorize: func(req *http.Request, _ persistence.Scope) error {
			if !auth.HasRole(req.Context(), auth.Operator) {
				return auth.ErrForbidden
			}
			return nil
		},
		AuthorizeTx: func(req *http.Request, tx pgx.Tx, _ persistence.Scope) error {
			return repo.AuthorizeWrite(req.Context(), tx, actor, id, input)
		},
	}
	ledger.Wrap(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		tx, ok := TransactionFromContext(req.Context())
		if !ok {
			businessServiceError(w, actor, errors.New("transaction missing"))
			return
		}
		item, err := repo.Save(req.Context(), tx, actor, id, input)
		if err != nil {
			businessServiceError(w, actor, err)
			return
		}
		status := 200
		if id == uuid.Nil {
			status = 201
		}
		writeJSON(w, status, map[string]any{"data": item, "requestId": actor.RequestID})
	})).ServeHTTP(w, r)
}
