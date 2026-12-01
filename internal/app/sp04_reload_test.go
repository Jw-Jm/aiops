package app

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSP04ReloadStopsBeforeReplaceAndRetriesFailedConfiguration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := func(revision int64) *SP04Config {
		return &SP04Config{Clusters: []SP04Cluster{{SourceRevision: revision}}}
	}
	initial, next, last := config(1), config(2), config(3)
	ticks := make(chan time.Time, 8)
	for range 8 {
		ticks <- time.Now()
	}
	events := []string{}
	active := 1
	loadCount := 0
	lastAttempts := 0
	stop := func() { events = append(events, "stop-1"); active-- }
	superviseSP04(ctx, initial, stop, ticks, func() (*SP04Config, error) {
		loadCount++
		switch loadCount {
		case 1:
			return initial, nil
		case 2:
			return next, nil
		case 3:
			return nil, errors.New("bad file")
		case 4, 5:
			return last, nil
		default:
			cancel()
			return last, nil
		}
	}, func(c *SP04Config) (func(), error) {
		if active != 0 {
			t.Fatal("old collector still active")
		}
		if c == last {
			lastAttempts++
			if lastAttempts == 1 {
				events = append(events, "failed-3")
				return nil, errors.New("probe rejected")
			}
		}
		revision := c.Clusters[0].SourceRevision
		label := map[int64]string{2: "2", 3: "3"}[revision]
		events = append(events, "start-"+label)
		active++
		return func() { events = append(events, "stop-"+label); active-- }, nil
	}, nil, func(bad bool) {
		if bad {
			events = append(events, "degraded")
		} else {
			events = append(events, "recovered")
		}
	})
	want := []string{"stop-1", "start-2", "stop-2", "degraded", "failed-3", "start-3", "recovered", "stop-3"}
	if !reflect.DeepEqual(events, want) || active != 0 {
		t.Fatalf("events=%v active=%d", events, active)
	}
}

func TestSP04ReloadDoesNotChangeServiceBoundary(t *testing.T) {
	original := SP04Config{Namespace: "owned", ListenAddress: ":8082", OwnerEndpoint: "https://worker:8082", ArchiveBackendLogicalID: "archive", SP05: &SP05Config{Enabled: true}}
	changed := original
	changed.Clusters = []SP04Cluster{{SourceRevision: 2}}
	changed.Sources = []SP04Source{{Name: "victoriametrics"}}
	if !sameSP04RuntimeBoundary(&original, &changed) {
		t.Fatal("source binding update blocked")
	}
	for _, change := range []func(*SP04Config){func(c *SP04Config) { c.Namespace = "other" }, func(c *SP04Config) { c.ListenAddress = ":8083" }, func(c *SP04Config) { c.ArchiveBackendLogicalID = "other" }, func(c *SP04Config) { c.SP05 = &SP05Config{Enabled: false} }} {
		copy := changed
		change(&copy)
		if sameSP04RuntimeBoundary(&original, &copy) {
			t.Fatal("service boundary changed through source reload")
		}
	}
	if sameSP04RuntimeBoundary(&original, nil) {
		t.Fatal("missing file accepted")
	}
}

func TestSP04ReloadRetainsSourceFreeControlRoutesUntilRepair(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	initial := &SP04Config{}
	ticks := make(chan time.Time, 5)
	for range 5 {
		ticks <- time.Now()
	}
	events := []string{}
	loads := 0
	superviseSP04(ctx, initial, func() { events = append(events, "stop-source") }, ticks, func() (*SP04Config, error) {
		loads++
		if loads <= 2 {
			return nil, errors.New("invalid configuration")
		}
		if loads == 4 {
			cancel()
		}
		return initial, nil
	}, func(*SP04Config) (func(), error) {
		events = append(events, "restore-source")
		return func() { events = append(events, "stop-restored") }, nil
	}, func() (func(), error) {
		events = append(events, "start-control")
		return func() { events = append(events, "stop-control") }, nil
	}, func(bad bool) {
		if bad {
			events = append(events, "degraded")
		} else {
			events = append(events, "recovered")
		}
	})
	want := []string{"stop-source", "start-control", "degraded", "stop-control", "restore-source", "recovered", "stop-restored"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("control route lifecycle=%v", events)
	}
}
