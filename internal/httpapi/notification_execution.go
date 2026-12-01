package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"ops-platform/internal/auth"
	"ops-platform/internal/persistence"
)

// External sends commit their authorization and one-shot claim before dispatch.
// A lost response cannot roll that claim back and cause another send for the key.
func notificationExecutionBoundary(pool persistence.TxBeginner, operation string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor, ok := auth.RequestContextFromContext(r.Context())
			if !ok {
				writeNotificationError(w, 401, "UNAUTHENTICATED", "verified context required", "")
				return
			}
			keys := r.Header.Values("Idempotency-Key")
			if len(keys) != 1 || !validIdempotencyKey(keys[0]) {
				writeNotificationError(w, 400, "INVALID_ARGUMENT", "one valid Idempotency-Key is required", actor.RequestID)
				return
			}
			body, err := readIdempotentRequestBody(r)
			if err != nil {
				writeNotificationError(w, 400, "INVALID_ARGUMENT", "request body unavailable", actor.RequestID)
				return
			}
			scope := persistence.Scope{TenantID: actor.TenantID, Subject: actor.Subject, Operation: operation, NoRedispatch: true}
			digest, err := canonicalRequestDigest(scope, r, body)
			if err != nil {
				writeNotificationError(w, 400, "INVALID_ARGUMENT", "request is invalid", actor.RequestID)
				return
			}
			if r.Context().Err() != nil {
				return
			}
			request := r.Clone(r.Context())
			request.Body = io.NopCloser(bytes.NewReader(body))
			decision, err := persistence.DispatchExecutionOnce(r.Context(), pool, scope, keys[0], digest, func(ctx context.Context) (persistence.StoredResponse, error) {
				if deadline, _ := ctx.Deadline(); time.Until(deadline) < 10*time.Second {
					return persistence.StoredResponse{}, errors.New("notification completion budget exhausted before dispatch")
				}
				capture := newCapturedResponse()
				next.ServeHTTP(capture, request.WithContext(ctx))
				if capture.status >= 500 || capture.overflow {
					return persistence.StoredResponse{}, errors.New("notification outcome could not be persisted")
				}
				return capture.storedResponse()
			}, func(ctx context.Context, tx pgx.Tx) error {
				return tenantAdminStepUpAuthorization(operation)(request, tx, scope)
			})
			if decision.ExecutionUnknown {
				writeNotificationError(w, 409, "EXECUTION_UNKNOWN", "result is uncertain; this key will not send again", actor.RequestID)
				return
			}
			if err != nil {
				if errors.Is(err, auth.ErrForbidden) || errors.Is(err, auth.ErrStepUpInvalid) || errors.Is(err, auth.ErrUnauthenticated) {
					writeNotificationError(w, 403, "FORBIDDEN", "operation verification failed", actor.RequestID)
				} else {
					writeNotificationError(w, 500, "INTERNAL", "notification claim could not be committed", actor.RequestID)
				}
				return
			}
			switch decision.Kind {
			case persistence.DecisionReplay:
				capturedFromStored(decision.Response).writeTo(w)
			case persistence.DecisionConflict:
				writeNotificationError(w, 409, "IDEMPOTENCY_CONFLICT", "key belongs to another request", actor.RequestID)
			default:
				writeNotificationError(w, 409, "IDEMPOTENCY_IN_PROGRESS", "request is already claimed", actor.RequestID)
			}
		})
	}
}
