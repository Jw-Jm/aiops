package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/auth"
	"ops-platform/internal/jobtemplate"
)

// JobTemplateHandlers serves the controlled job template contract: list,
// create, revise (append a new immutable version) and preview. Writes require
// an Idempotency-Key; no route here dispatches or acknowledges an execution.
type JobTemplateHandlers struct {
	Service jobtemplate.Service
}

func (h *JobTemplateHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Authorization")
	a, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		jobTemplateError(w, jobtemplate.ErrDenied, "")
		return
	}
	fail := func(err error) { jobTemplateError(w, err, a.RequestID) }
	key := r.Header.Get("Idempotency-Key")
	if r.Method != "GET" && (len(r.Header.Values("Idempotency-Key")) != 1 || !validIdempotencyKey(key)) {
		fail(jobtemplate.ErrInvalid)
		return
	}
	path := r.URL.Path
	if path == "/api/v1/job-templates" {
		switch r.Method {
		case http.MethodGet:
			h.list(w, r, a)
		case http.MethodPost:
			var in jobtemplate.CreateRequest
			if !decodeJobTemplateBody(r, &in, fail) {
				return
			}
			out, err := h.Service.Create(r.Context(), a, in, key)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"data": out, "requestId": a.RequestID})
		default:
			fail(jobtemplate.ErrInvalid)
		}
		return
	}
	if suffix, ok := strings.CutPrefix(path, "/api/v1/job-templates/"); ok {
		revision := strings.HasSuffix(suffix, "/previews")
		raw := strings.TrimSuffix(suffix, "/previews")
		templateID, err := uuid.Parse(raw)
		if err != nil || raw == "" {
			fail(jobtemplate.ErrInvalid)
			return
		}
		if revision && r.Method == http.MethodPost {
			var in jobtemplate.PreviewRequest
			if !decodeJobTemplateBody(r, &in, fail) {
				return
			}
			out, err := h.Service.Preview(r.Context(), a, templateID, in)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": out, "requestId": a.RequestID})
			return
		}
		if !revision && r.Method == http.MethodPatch {
			var in jobtemplate.ReviseRequest
			if !decodeJobTemplateBody(r, &in, fail) {
				return
			}
			out, err := h.Service.Revise(r.Context(), a, templateID, in, key)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": out, "requestId": a.RequestID})
			return
		}
	}
	fail(jobtemplate.ErrInvalid)
}

func decodeJobTemplateBody(r *http.Request, target any, fail func(error)) bool {
	d := json.NewDecoder(io.LimitReader(r.Body, maxIdempotentRequestBody))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		fail(jobtemplate.ErrInvalid)
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		fail(jobtemplate.ErrInvalid)
		return false
	}
	return true
}

func (h *JobTemplateHandlers) list(w http.ResponseWriter, r *http.Request, a auth.RequestContext) {
	clusterUID := r.URL.Query().Get("clusterUid")
	limit := 50
	for k, v := range r.URL.Query() {
		if (k != "clusterUid" && k != "cursor" && k != "limit") || len(v) != 1 {
			jobTemplateError(w, jobtemplate.ErrInvalid, a.RequestID)
			return
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			jobTemplateError(w, jobtemplate.ErrInvalid, a.RequestID)
			return
		}
		limit = parsed
	}
	cursor := r.URL.Query().Get("cursor")
	templates, err := h.Service.List(r.Context(), a, clusterUID)
	if err != nil {
		jobTemplateError(w, err, a.RequestID)
		return
	}
	page, next, err := paginateJobTemplates(templates, cursor, limit)
	if err != nil {
		jobTemplateError(w, err, a.RequestID)
		return
	}
	meta := map[string]any{}
	if next != nil {
		meta["nextCursor"] = *next
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": page, "meta": meta, "requestId": a.RequestID})
}

// Pagination follows authorization filtering, so a cursor cannot select a hidden template.
// shortcut: loads the tenant template catalog like the registry lists; use DB keyset paging when catalogs grow.
func paginateJobTemplates(items []jobtemplate.Template, cursor string, limit int) ([]jobtemplate.Template, *string, error) {
	if limit < 1 || limit > 100 || len(cursor) > 128 {
		return nil, nil, jobtemplate.ErrInvalid
	}
	start := 0
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return nil, nil, jobtemplate.ErrInvalid
		}
		id, err := uuid.Parse(string(raw))
		if err != nil {
			return nil, nil, jobtemplate.ErrInvalid
		}
		found := false
		for i, item := range items {
			if item.TemplateID == id {
				start, found = i+1, true
				break
			}
		}
		if !found {
			return nil, nil, jobtemplate.ErrInvalid
		}
	}
	end := min(start+limit, len(items))
	var next *string
	if end < len(items) {
		value := base64.RawURLEncoding.EncodeToString([]byte(items[end-1].TemplateID.String()))
		next = &value
	}
	return items[start:end], next, nil
}

func jobTemplateError(w http.ResponseWriter, err error, rid string) {
	status, code := 500, "INTERNAL"
	switch {
	case errors.Is(err, jobtemplate.ErrInvalid):
		status, code = 400, "INVALID_ARGUMENT"
	case errors.Is(err, jobtemplate.ErrDenied):
		status, code = 403, "FORBIDDEN"
	case errors.Is(err, jobtemplate.ErrConflict):
		status, code = 409, "CONFLICT"
	case errors.Is(err, jobtemplate.ErrNotFound), errors.Is(err, pgx.ErrNoRows):
		status, code = 404, "NOT_FOUND"
	}
	writeSP04Error(w, status, code, "job template request rejected", false, rid)
}
