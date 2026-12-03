package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/auth"
	"ops-platform/internal/jobtemplate"
)

func jobTemplateContext() context.Context {
	return auth.WithRequestContext(context.Background(), auth.RequestContext{TenantID: uuid.New(), Subject: "fixture", Roles: []auth.Role{auth.Operator}, TokenExpiresAt: time.Now().Add(time.Minute)})
}

func TestJobTemplateWritesRequireIdempotencyKey(t *testing.T) {
	ctx := jobTemplateContext()
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/v1/job-templates"},
		{"PATCH", "/api/v1/job-templates/" + uuid.NewString()},
		{"POST", "/api/v1/job-templates/" + uuid.NewString() + "/previews"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil).WithContext(ctx)
		w := httptest.NewRecorder()
		(&JobTemplateHandlers{}).ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s %s without key status=%d", tc.method, tc.path, w.Code)
		}
	}
}

// A nil pool keeps every mutating route fail-closed: the handler must map the
// denial to 403 rather than leaking an internal error.
func TestJobTemplateErrorsMapToContractStatuses(t *testing.T) {
	ctx := jobTemplateContext()
	h := &JobTemplateHandlers{}
	r := httptest.NewRequest("POST", "/api/v1/job-templates", strings.NewReader(`{"name":"t","kind":"logs","namespace":"commerce","clusterUid":"orbstack","status":"draft"}`)).WithContext(ctx)
	r.Header.Set("Idempotency-Key", "repeatable-key")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("denied create status=%d", w.Code)
	}
	r = httptest.NewRequest("GET", "/api/v1/job-templates", nil).WithContext(ctx)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("list without clusterUid status=%d", w.Code)
	}
	r = httptest.NewRequest("GET", "/api/v1/job-templates?clusterUid=orbstack", nil).WithContext(ctx)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("denied list status=%d", w.Code)
	}
	r = httptest.NewRequest("PATCH", "/api/v1/job-templates/not-a-uuid", nil).WithContext(ctx)
	r.Header.Set("Idempotency-Key", "repeatable-key")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("invalid template id status=%d", w.Code)
	}
}

func TestJobTemplatePaginationAnchors(t *testing.T) {
	id := uuid.New()
	items := []jobtemplate.Template{{TemplateID: id, Name: "a"}, {TemplateID: uuid.New(), Name: "b"}, {TemplateID: uuid.New(), Name: "c"}}
	first, next, err := paginateJobTemplates(items, "", 2)
	if err != nil || len(first) != 2 || next == nil {
		t.Fatalf("first page: %v %v", first, err)
	}
	rest, end, err := paginateJobTemplates(items, *next, 2)
	if err != nil || len(rest) != 1 || end != nil || rest[0].Name != "c" {
		t.Fatalf("last page: %v %v", rest, err)
	}
	if _, _, err := paginateJobTemplates(items[2:], *next, 2); err == nil {
		t.Fatal("hidden anchor accepted")
	}
	for _, limit := range []int{0, 101} {
		if _, _, err := paginateJobTemplates(items, "", limit); err == nil {
			t.Fatalf("invalid limit %d accepted", limit)
		}
	}
}
