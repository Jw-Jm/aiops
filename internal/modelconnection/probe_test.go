package modelconnection

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func checkState(outcome ProbeOutcome, name string) (string, bool) {
	for _, item := range outcome.Checks {
		if item.Name == name {
			return item.State, true
		}
	}
	return "", false
}

func TestProbePassesWithModelsListingAndTools(t *testing.T) {
	requested := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer fixture-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"id": "Qwen3-32B", "max_model_len": 32768},
			}})
		case "/v1/chat/completions":
			requested++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, hasTools := body["tools"]; !hasTools {
				t.Errorf("the first attempt must probe tool calling, got plain request")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "fixture-key", nil)
	if outcome.State != "passed" {
		t.Fatalf("expected passed, got %+v", outcome)
	}
	if outcome.ProviderContextMax == nil || *outcome.ProviderContextMax != 32768 {
		t.Fatalf("provider max not measured: %+v", outcome.ProviderContextMax)
	}
	if outcome.TaskProtocolSupported == nil || !*outcome.TaskProtocolSupported {
		t.Fatalf("task protocol should be supported: %+v", outcome.TaskProtocolSupported)
	}
	if state, ok := checkState(outcome, "authentication"); !ok || state != "passed" {
		t.Fatalf("authentication check missing or not passed: %+v", outcome.Checks)
	}
}

func TestProbeReportsAuthenticationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "wrong-key", nil)
	if outcome.State != "failed" || outcome.FailureCode == nil || *outcome.FailureCode != "authentication_failed" {
		t.Fatalf("expected authentication failure, got %+v", outcome)
	}
}

func TestProbeReportsUnreachableServer(t *testing.T) {
	outcome := Probe(context.Background(), "http://127.0.0.1:1/v1", "Qwen3-32B", "fixture-key", nil)
	if outcome.State != "failed" || outcome.FailureCode == nil || *outcome.FailureCode != "unreachable" {
		t.Fatalf("expected unreachable failure, got %+v", outcome)
	}
}

func TestProbeReportsMissingModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "other-model"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "fixture-key", nil)
	if outcome.State != "failed" || outcome.FailureCode == nil || *outcome.FailureCode != "model_missing" {
		t.Fatalf("expected model_missing failure, got %+v", outcome)
	}
}

func TestProbeRejectsManualContextBeyondMeasuredCapability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"id": "Qwen3-32B", "max_model_len": 32768},
			}})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
		}
	}))
	defer server.Close()
	requested := 65536
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "fixture-key", &requested)
	if outcome.State != "failed" || outcome.FailureCode == nil || *outcome.FailureCode != "context_exceeded" {
		t.Fatalf("expected context_exceeded failure, got %+v", outcome)
	}
	if state, ok := checkState(outcome, "context_measurement"); !ok || state != "failed" {
		t.Fatalf("context check should fail explicitly: %+v", outcome.Checks)
	}
}

func TestProbeFallsBackToPlainChatWhenToolsRejected(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		attempts++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, hasTools := body["tools"]; hasTools {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"tools are not supported"}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
	}))
	defer server.Close()
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "fixture-key", nil)
	if outcome.State != "passed" {
		t.Fatalf("plain compatibility should still pass the connection: %+v", outcome)
	}
	if attempts != 2 {
		t.Fatalf("expected the bounded two-attempt budget, got %d attempts", attempts)
	}
	if outcome.TaskProtocolSupported == nil || *outcome.TaskProtocolSupported {
		t.Fatalf("tool-less server must be reported honestly: %+v", outcome.TaskProtocolSupported)
	}
}

func TestProbeTimesOutBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("bounded timeout wait")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(probeTimeout + 2*time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	start := time.Now()
	outcome := Probe(context.Background(), server.URL+"/v1", "Qwen3-32B", "fixture-key", nil)
	if outcome.State != "failed" || outcome.FailureCode == nil || *outcome.FailureCode != "timeout" {
		t.Fatalf("expected timeout failure, got %+v", outcome)
	}
	if elapsed := time.Since(start); elapsed > probeTimeout+5*time.Second {
		t.Fatalf("probe exceeded its bound: %s", elapsed)
	}
}
