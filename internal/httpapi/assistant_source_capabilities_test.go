package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/graph"
	"ops-platform/internal/investigation"
	"ops-platform/internal/investigation/tools"
)

// A capability read that consumes its owning tool's whole deadline turns a
// degradable auxiliary failure into a failed follow-up turn. The page run of
// 2026-10-18 showed the context step killed at 3007ms while the worker was
// fenced by a lease renewal, so the nested bound must stay strictly below the
// tool bound.
func TestCapabilityDetailDeadlineFitsContextTool(t *testing.T) {
	tool := tools.DeadlineFor("get_assistant_context")
	if capabilityDetailDeadline >= tool {
		t.Fatalf("capability deadline %s leaves no room inside %s", capabilityDetailDeadline, tool)
	}
	if tools.DeadlineFor("query_deepflow") != 9*time.Second {
		t.Fatalf("deepflow identity fence lost its bounded allowance: %s", tools.DeadlineFor("query_deepflow"))
	}
	if tools.DeadlineFor("get_dependencies") != 3*time.Second {
		t.Fatalf("unrelated tool deadline changed: %s", tools.DeadlineFor("get_dependencies"))
	}
}

type blockedCapabilityPool struct{}

func (blockedCapabilityPool) Begin(ctx context.Context) (pgx.Tx, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCapabilityDeadlineIncludesRouteRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), tools.DeadlineFor("get_assistant_context"))
	defer cancel()
	h := &SP04Handlers{Pool: blockedCapabilityPool{}, Client: http.DefaultClient, EndpointAllowed: func(string) bool { return true }}
	job := investigation.Job{TenantID: uuid.New(), Scope: graph.Scope{Cluster: "cluster"}, Assistant: &investigation.AssistantTask{}}
	started := time.Now()
	_, err := h.AssistantCapabilityDetails(ctx, job)
	if !errors.Is(err, graph.ErrNotReady) || time.Since(started) > 2500*time.Millisecond || ctx.Err() != nil {
		t.Fatalf("auxiliary route read consumed the context tool deadline: elapsed=%s err=%v parent=%v", time.Since(started), err, ctx.Err())
	}
}

func TestAssistantReadDistinguishesUnconfiguredTransportFromScopeDenial(t *testing.T) {
	scope := graph.Scope{Tenant: uuid.NewString(), Cluster: "owned-cluster", Namespaces: []string{"apps"}, AuthorizationRevision: "fixture"}
	job := investigation.Job{Scope: scope, Assistant: &investigation.AssistantTask{}}
	h := &SP04Handlers{}
	if _, err := h.AssistantCapabilityDetails(t.Context(), job); !errors.Is(err, graph.ErrNotReady) {
		t.Fatalf("missing transport misclassified: %v", err)
	}
	if _, err := (assistantGraphReader{h, job}).Query(t.Context(), graph.Query{Scope: scope}); !errors.Is(err, graph.ErrNotReady) {
		t.Fatalf("missing graph transport misclassified: %v", err)
	}
	outside := scope
	outside.Namespaces = []string{"outside"}
	if _, err := (assistantGraphReader{h, job}).Query(t.Context(), graph.Query{Scope: outside}); !errors.Is(err, investigation.ErrDenied) {
		t.Fatalf("scope expansion did not fail closed: %v", err)
	}
	job.Assistant = nil
	if _, err := h.AssistantCapabilityDetails(t.Context(), job); !errors.Is(err, investigation.ErrDenied) {
		t.Fatalf("missing task authority did not fail closed: %v", err)
	}
}

func TestAssistantCapabilityFailureCategoriesDoNotConflateEmptyAndDenied(t *testing.T) {
	configured := &SP04Handlers{Client: http.DefaultClient, EndpointAllowed: func(string) bool { return true }}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{investigation.ErrDenied, "FORBIDDEN"}, {graph.ErrNotReady, "GRAPH_NOT_READY"}, {context.DeadlineExceeded, "SOURCE_TIMEOUT"},
		{callError{Status: 403, Code: "FORBIDDEN"}, "FORBIDDEN"}, {callError{Status: 503, Code: "SOURCE_SCOPE_UNVERIFIED"}, "SOURCE_SCOPE_UNVERIFIED"},
		{errors.New("private endpoint/password details"), "SOURCE_CAPABILITY_UNAVAILABLE"},
	} {
		if got := configured.assistantCapabilityFailureCode(tc.err); got != tc.want {
			t.Fatalf("category=%s want %s", got, tc.want)
		}
	}
	if got := (&SP04Handlers{}).assistantCapabilityFailureCode(graph.ErrNotReady); got != "SOURCE_NOT_CONFIGURED" {
		t.Fatal(got)
	}
}
