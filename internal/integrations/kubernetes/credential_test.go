package kubernetes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialRefreshDoesNotReserveCollectionPacingSlots(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-collector-token" {
			t.Error("missing collection credential")
		}
		calls.Add(1)
		w.WriteHeader(200)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, server.Client(), 20, 25)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	err = client.SetBearerCredential(func(ctx context.Context) (string, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return "fixture-collector-token", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var group sync.WaitGroup
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			res, err := client.Do(ctx, "GET", "/api/v1/pods", nil)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
		}()
	}
	for range 2 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("credential callback blocked on pacing")
		}
	}
	client.budget.mu.Lock()
	reserved := client.budget.next
	client.budget.mu.Unlock()
	if !reserved.IsZero() {
		t.Error("unready credential reserved collection pacing slots")
	}
	close(release)
	group.Wait()
	if calls.Load() != 2 {
		t.Fatal("collection did not resume after credential refresh")
	}
}

func TestMissingBearerCredentialDoesNotSendAnonymousRequests(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	for _, token := range []string{"", "bad\nheader"} {
		client, _ := NewClient(server.URL, server.Client(), 10, 25)
		if err := client.SetBearerCredential(func(context.Context) (string, error) { return token, nil }); err != nil {
			t.Fatal(err)
		}
		if res, err := client.Do(context.Background(), "GET", "/api/v1/pods", nil); err == nil || res != nil {
			t.Fatal("invalid credential sent")
		}
	}
	client, _ := NewClient(server.URL, server.Client(), 10, 25)
	client.SetBearerCredential(func(ctx context.Context) (string, error) { return "", context.DeadlineExceeded })
	if _, err := client.Do(context.Background(), "GET", "/api/v1/pods", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("credential cancellation was lost")
	}
	if calls.Load() != 0 {
		t.Fatal("missing credential fell back to anonymous collection")
	}
}
