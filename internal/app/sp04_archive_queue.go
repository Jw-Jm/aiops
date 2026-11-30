package app

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"log/slog"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"sync"
	"time"
)

// One bounded queue per cluster holds durable intent IDs or transient snapshots
// whose Prepare must be retried. Only a committed intent is acknowledged to the
// collector; backpressure and failed preparation remain visible in Graph health.
type projectionArchiveQueue struct {
	ctx       context.Context
	cluster   SP04Cluster
	graph     *graph.Graph
	archive   *evidence.ArchiveService
	jobs      chan projectionJob
	mu        sync.Mutex
	pending   map[string]bool
	failed    map[string]bool
	conflicts map[string]bool
	preparing map[string]bool
	prepare   func(context.Context, unstructured.Unstructured) (uuid.UUID, error)
}
type projectionJob struct {
	key    string
	id     uuid.UUID
	object *unstructured.Unstructured
}

var errProjectionArchivePreparing = errors.New("projection archive preparation pending")

func newProjectionArchiveQueue(ctx context.Context, cluster SP04Cluster, g *graph.Graph, archive *evidence.ArchiveService, group *sync.WaitGroup) *projectionArchiveQueue {
	q := &projectionArchiveQueue{ctx: ctx, cluster: cluster, graph: g, archive: archive, jobs: make(chan projectionJob, 256), pending: map[string]bool{}, failed: map[string]bool{}, preparing: map[string]bool{}}
	q.prepare = func(ctx context.Context, object unstructured.Unstructured) (uuid.UUID, error) {
		return prepareProjection(ctx, cluster, object, archive)
	}
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() { defer group.Done(); q.run() }()
	}
	return q
}
func (q *projectionArchiveQueue) healthLocked() {
	reason := ""
	if len(q.pending) > 0 {
		reason = "archive_pending"
	}
	if len(q.failed) > 0 {
		reason = "archive_backpressure_or_unavailable"
	}
	if len(q.conflicts) > 0 {
		reason = "projection_archive_identity_conflict"
	}
	q.graph.SetSourceDegraded(q.cluster.SourceID+"/archive", reason)
}
func (q *projectionArchiveQueue) enqueue(o unstructured.Unstructured) error {
	key := string(o.GetUID()) + "/" + o.GetResourceVersion()
	q.mu.Lock()
	if q.pending[key] {
		q.mu.Unlock()
		return nil
	}
	if q.preparing[key] {
		q.mu.Unlock()
		return errProjectionArchivePreparing
	}
	q.mu.Unlock()
	id, err := q.prepare(q.ctx, o)
	if err != nil {
		q.mu.Lock()
		if errors.Is(err, errProjectionArchiveConflict) {
			if q.conflicts == nil {
				q.conflicts = map[string]bool{}
			}
			q.conflicts[key] = true
			q.failed[key] = true
		} else if errors.Is(err, evidence.ErrBudget) {
			q.failed[key] = true
		} else if !q.preparing[key] {
			// Preserve this exact observation when the next watch snapshot has
			// already advanced its RV. Never acknowledge it before Prepare commits.
			select {
			case q.jobs <- projectionJob{key: key, object: o.DeepCopy()}:
				q.preparing[key] = true
				q.failed[key] = true
			default:
				q.failed["backpressure"] = true
			}
		}
		q.healthLocked()
		q.mu.Unlock()
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending[key] {
		return nil
	}
	delete(q.conflicts, key)
	if id == uuid.Nil {
		delete(q.failed, key)
		q.healthLocked()
		return nil
	}
	select {
	case q.jobs <- projectionJob{key: key, id: id}:
		q.pending[key] = true
		delete(q.failed, "backpressure")
		q.healthLocked()
	default:
		q.failed["backpressure"] = true
		q.healthLocked()
		return evidence.ErrBudget
	}
	return nil
}
func (q *projectionArchiveQueue) run() {
	for {
		var job projectionJob
		select {
		case <-q.ctx.Done():
			return
		case job = <-q.jobs:
		}
		reported := false
		for q.ctx.Err() == nil {
			bounded, cancel := context.WithTimeout(q.ctx, projectionArchiveTimeout)
			var err error
			if job.object != nil {
				job.id, err = q.prepare(bounded, *job.object)
				if err == nil {
					q.mu.Lock()
					delete(q.preparing, job.key)
					if job.id != uuid.Nil {
						q.pending[job.key] = true
					}
					q.mu.Unlock()
					job.object = nil
				}
			}
			if err == nil && job.id != uuid.Nil {
				err = q.archive.Recover(bounded, uuid.MustParse(q.cluster.Tenant), job.id)
			}
			cancel()
			q.mu.Lock()
			if err == nil {
				delete(q.pending, job.key)
				delete(q.failed, job.key)
				if len(q.jobs) < cap(q.jobs) {
					delete(q.failed, "backpressure")
				}
			}
			if err != nil {
				q.failed[job.key] = true
				if errors.Is(err, errProjectionArchiveConflict) {
					if q.conflicts == nil {
						q.conflicts = map[string]bool{}
					}
					q.conflicts[job.key] = true
					delete(q.preparing, job.key)
				}
				if !reported {
					slog.Warn("Projection archive recovery unavailable", "evidenceId", job.id, "error", evidence.Redact(err.Error()))
					reported = true
				}
			}
			q.healthLocked()
			q.mu.Unlock()
			if err == nil || errors.Is(err, errProjectionArchiveConflict) {
				break
			}
			select {
			case <-q.ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}
