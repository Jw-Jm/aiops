package app

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/observability"
)

// Runtime mounts are directory projections, so kubelet updates are observed
// without reinstalling. Pin the process's path and identity, not mutable env.
func StartSP04Worker(ctx context.Context, pool *pgxpool.Pool, archive *evidence.ArchiveService, runtime *observability.Runtime, auditVerifier ...AuditRangeVerifier) (func(), error) {
	path, owner := os.Getenv("SP04_RUNTIME_FILE"), os.Getenv("SP04_OWNER_ENDPOINT")
	initial, err := loadSP04File(path, owner)
	if err != nil {
		return nil, err
	}
	if initial == nil {
		return func() {}, nil
	}
	if pool == nil {
		return nil, errors.New("source runtime persistence required")
	}
	managed, err := newManagedSourceLoader(pool)
	if err != nil {
		return nil, err
	}
	failed := true
	defer func() {
		if failed {
			managed.Close()
		}
	}()
	if err = managed.Apply(ctx, initial); err != nil {
		return nil, err
	}
	if err = reconcileSP04Registrations(ctx, pool, initial); err != nil {
		return nil, err
	}
	run, cancel := context.WithCancel(ctx)
	start := func(config *SP04Config) (func(), error) {
		stop, err := startSP04Worker(run, pool, archive, runtime, config, auditVerifier...)
		if err == nil {
			managed.Prune(config)
		}
		return stop, err
	}
	stop, err := start(initial)
	if err != nil {
		cancel()
		return nil, err
	}
	key := "source-runtime/" + strings.TrimPrefix(graph.ScopeDigest(initial.ListenAddress), "sha256:")
	if !runtime.Metrics.RegisterBusinessComponent(key) {
		stop()
		cancel()
		return nil, errors.New("source runtime health registration unavailable")
	}
	ticker := time.NewTicker(5 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer ticker.Stop()
		defer runtime.Metrics.UnregisterBusinessComponent(key)
		superviseSP04(run, initial, stop, ticker.C, func() (*SP04Config, error) {
			current, err := loadSP04File(path, owner)
			if err == nil && !sameSP04RuntimeBoundary(initial, current) {
				err = errors.New("source runtime boundary changed")
			}
			if err == nil {
				err = managed.Apply(run, current)
			}
			if err == nil {
				err = reconcileSP04Registrations(run, pool, current)
			}
			return current, err
		}, start, func() (func(), error) {
			// Keep audit and stored-evidence routes available while all source work is disabled.
			fallback := *initial
			fallback.Clusters, fallback.Sources, fallback.SP05 = nil, nil, nil
			return start(&fallback)
		}, func(failed bool) {
			runtime.Metrics.SetBusinessDegraded(key, failed)
			if failed {
				runtime.Logger.WarnContext(run, "Source runtime reconfiguration unavailable; retry scheduled", "failure_code", "source_configuration_rejected")
			}
		})
	}()
	var once sync.Once
	failed = false
	return func() { once.Do(cancel); <-done; managed.Close() }, nil
}

// Source bindings may change; the service's identity, route, archive and phase
// configuration require a coordinated deployment, not a source edit.
func sameSP04RuntimeBoundary(initial, current *SP04Config) bool {
	if initial == nil || current == nil {
		return false
	}
	a, b := *initial, *current
	a.Clusters, a.Sources = nil, nil
	b.Clusters, b.Sources = nil, nil
	return reflect.DeepEqual(a, b)
}

func superviseSP04(ctx context.Context, applied *SP04Config, stop func(), ticks <-chan time.Time, load func() (*SP04Config, error), start func(*SP04Config) (func(), error), fallback func() (func(), error), degraded func(bool)) {
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		if ctx.Err() != nil {
			return
		}
		current, err := load()
		if err == nil && !failed && stop != nil && reflect.DeepEqual(applied, current) {
			continue
		}
		if err != nil && failed && stop != nil {
			continue
		} // Retain the source-free control routes while retrying.
		// Cancel and join all old collectors before replacing listener/lease owners.
		if stop != nil {
			stop()
			stop = nil
		}
		if err == nil {
			stop, err = start(current)
			if err != nil {
				stop = nil
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if fallback != nil {
				stop, _ = fallback()
			}
			if !failed {
				degraded(true)
				failed = true
			}
			continue
		}
		applied = current
		if failed {
			degraded(false)
			failed = false
		}
	}
}
