package app

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"strings"
	"testing"
	"time"

	"ops-platform/internal/graph"
	"ops-platform/internal/integrations/kubernetes"
)

func TestArchivePreparationRetriesOriginalObservationBeforeAcknowledgement(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	gvr := kubernetes.GVR{Version: "v1", Resource: "pods"}
	g := graph.New("tenant-a", "cluster-a", "instance", []kubernetes.GVR{gvr})
	g.SetOwner(1, time.Now().Add(time.Minute))
	if err := g.Replace(ctx, 1, kubernetes.Snapshot{GVR: gvr, State: kubernetes.GVRState{LastListCompletedAt: time.Now(), LastConnectivityProbeAt: time.Now(), WatchConnected: true, WatchContinuous: true}}); err != nil {
		t.Fatal(err)
	}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	attempts := 0
	q := &projectionArchiveQueue{ctx: ctx, graph: g, cluster: SP04Cluster{SourceID: "source-a"}, jobs: make(chan projectionJob, 1), pending: map[string]bool{}, preparing: map[string]bool{}, failed: map[string]bool{}}
	q.prepare = func(ctx context.Context, object unstructured.Unstructured) (uuid.UUID, error) {
		attempts++
		if attempts == 1 {
			return uuid.Nil, errors.New("Transit temporarily unavailable")
		}
		if object.GetUID() != "pod-uid" || object.GetResourceVersion() != "1" || object.GetName() != "original" {
			t.Error("retry lost the original immutable observation")
		}
		close(entered)
		select {
		case <-release:
			// Another Worker may already have verified this exact fact.
			return uuid.Nil, nil
		case <-ctx.Done():
			return uuid.Nil, ctx.Err()
		}
	}
	object := unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"uid": "pod-uid", "resourceVersion": "1", "name": "original"}}}
	if err := q.enqueue(object); err == nil {
		t.Fatal("failed preparation was acknowledged")
	}
	// A subsequent watch update must not mutate the retained retry snapshot.
	object.SetResourceVersion("2")
	object.SetName("changed")
	go func() { defer close(done); q.run() }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("failed preparation was not retried")
	}
	original := object.DeepCopy()
	original.SetResourceVersion("1")
	if err := q.enqueue(*original); !errors.Is(err, errProjectionArchivePreparing) {
		t.Fatalf("uncommitted retry was acknowledged: %v", err)
	}
	q.mu.Lock()
	if q.pending["pod-uid/1"] || !q.failed["pod-uid/1"] {
		t.Error("preparation marked durable before commit")
	}
	q.mu.Unlock()
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		q.mu.Lock()
		complete := len(q.failed) == 0 && len(q.pending) == 0 && len(q.preparing) == 0
		q.mu.Unlock()
		if complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("successful retry left a permanent degradation")
		}
		time.Sleep(time.Millisecond)
	}
	result, err := g.Query(ctx, graph.Query{QueryKind: "list", MaxDepth: 1, MaxNodes: 10, MaxEdges: 10, ExpectedOwnerEpoch: 1, Scope: graph.Scope{Tenant: "tenant-a", Cluster: "cluster-a", Namespaces: []string{"apps"}}})
	if err != nil || len(result.DegradedSources) != 0 {
		t.Fatalf("recovered archive remained degraded: %+v %v", result, err)
	}
	cancel()
	<-done
}

func TestArchivePreparationBackpressureDoesNotAcknowledge(t *testing.T) {
	g := graph.New("tenant-a", "cluster-a", "instance", nil)
	q := &projectionArchiveQueue{ctx: t.Context(), graph: g, cluster: SP04Cluster{SourceID: "source-a"}, jobs: make(chan projectionJob, 1), pending: map[string]bool{}, preparing: map[string]bool{}, failed: map[string]bool{}}
	q.prepare = func(context.Context, unstructured.Unstructured) (uuid.UUID, error) {
		return uuid.Nil, errors.New("Transit temporarily unavailable")
	}
	q.jobs <- projectionJob{key: "other", id: uuid.New()}
	object := unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"uid": "pod-uid", "resourceVersion": "1"}}}
	if err := q.enqueue(object); err == nil {
		t.Fatal("full preparation retry queue acknowledged an uncommitted observation")
	}
	if len(q.jobs) != 1 || len(q.preparing) != 0 || len(q.pending) != 0 || !q.failed["backpressure"] || q.failed["pod-uid/1"] {
		t.Fatalf("unbounded or unowned retry state: %+v", q)
	}
}

func TestArchiveConflictSurvivesUnrelatedQueueCompletion(t *testing.T) {
	gvr := kubernetes.GVR{Version: "v1", Resource: "pods"}
	g := graph.New("tenant-a", "cluster-a", "instance", []kubernetes.GVR{gvr})
	g.SetOwner(1, time.Now().Add(time.Minute))
	if err := g.Replace(t.Context(), 1, kubernetes.Snapshot{GVR: gvr, State: kubernetes.GVRState{LastListCompletedAt: time.Now(), LastConnectivityProbeAt: time.Now(), WatchConnected: true, WatchContinuous: true}}); err != nil {
		t.Fatal(err)
	}
	q := &projectionArchiveQueue{graph: g, cluster: SP04Cluster{SourceID: "source-a"}, pending: map[string]bool{"new-resource/2": true}, failed: map[string]bool{}, conflicts: map[string]bool{"old-resource/1": true}}
	check := func() {
		t.Helper()
		q.healthLocked()
		result, err := g.Query(t.Context(), graph.Query{QueryKind: "list", MaxDepth: 1, MaxNodes: 10, MaxEdges: 10, ExpectedOwnerEpoch: 1, Scope: graph.Scope{Tenant: "tenant-a", Cluster: "cluster-a", Namespaces: []string{"apps"}}})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Partial || !strings.Contains(strings.Join(result.Warnings, ","), "projection_archive_identity_conflict") || len(result.DegradedSources) != 1 || result.DegradedSources[0] != "source-a/archive" {
			t.Fatalf("conflict disappeared from resource response: %+v", result)
		}
	}
	check()
	delete(q.pending, "new-resource/2")
	check()
}
