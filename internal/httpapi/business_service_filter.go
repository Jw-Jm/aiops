package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/auth"
	"ops-platform/internal/businessservice"
	"ops-platform/internal/finding"
)

type businessServiceFilterKey struct{}

// This filter is derived only from a fully authorized persisted service. An
// empty resource slice means no results, never an unrestricted query.
type businessServiceFilter struct {
	ID           uuid.UUID
	Revision     int64
	CanonicalIDs []string
}

func (h *SP05Handlers) serviceFilter(ctx context.Context, actor auth.RequestContext, r *http.Request, cluster string) (*businessServiceFilter, error) {
	if !r.URL.Query().Has("businessServiceId") {
		return nil, nil
	}
	if len(r.URL.Query()["businessServiceId"]) != 1 {
		return nil, finding.ErrInvalid
	}
	id, err := uuid.Parse(r.URL.Query().Get("businessServiceId"))
	if err != nil || id == uuid.Nil {
		return nil, finding.ErrInvalid
	}
	view, err := (businessservice.Repository{Pool: h.Pool}).Get(ctx, actor, id)
	if errors.Is(err, businessservice.ErrNotFound) || errors.Is(err, businessservice.ErrForbidden) {
		return nil, pgx.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	if view.ClusterUID != cluster {
		return nil, pgx.ErrNoRows
	}
	out := &businessServiceFilter{ID: id, Revision: view.Revision, CanonicalIDs: []string{}}
	for _, ref := range view.Resources {
		out.CanonicalIDs = append(out.CanonicalIDs, ref.CanonicalID)
	}
	return out, nil
}
