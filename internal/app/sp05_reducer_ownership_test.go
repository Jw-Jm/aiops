package app

import (
	"context"
	"errors"
	"testing"

	"ops-platform/internal/configregistry"
	"ops-platform/internal/graph"
)

func TestRuntimeRCAReducerDoesNotTouchDatabaseWithoutOwnedGraph(t *testing.T) {
	// A nil pool deliberately makes an accidental reducer/database call fail.
	if err := sp05RCAPass(context.Background(), nil, nil, SP04Cluster{}, graph.InternalHandler{}, nil, configregistry.Ed25519TrustStore{}); !errors.Is(err, graph.ErrNotReady) {
		t.Fatalf("missing authority was accepted: %v", err)
	}
	standby := graph.InternalHandler{Graph: &graph.Graph{}, Lease: &graph.Lease{}}
	if err := sp05RCAPass(context.Background(), nil, nil, SP04Cluster{}, standby, nil, configregistry.Ed25519TrustStore{}); err != nil {
		t.Fatalf("standby must skip reduction: %v", err)
	}
}
