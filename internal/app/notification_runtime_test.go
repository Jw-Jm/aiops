package app

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
)

func TestNotificationSealerNeverFallsBackToMFAOrModelKeys(t *testing.T) {
	t.Setenv("OPENBAO_NOTIFICATION_TRANSIT_KEY", "")
	t.Setenv("OPENBAO_MFA_TRANSIT_KEY", "mfa-private")
	t.Setenv("OPENBAO_MODEL_TRANSIT_KEY", "model-private")
	sealer, err := notificationCredentialSealerFromEnv("ops-worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sealer.Seal(context.Background(), uuid.New(), uuid.New(), []byte("endpoint")); err == nil {
		t.Fatal("missing dedicated key fell back to another key")
	}
}

func TestNotificationSealersActualProjectedIdentities(t *testing.T) {
	if os.Getenv("OPS_NOTIFICATION_NATIVE_OPENBAO") != "1" {
		t.Skip("owned isolated OpenBao harness required")
	}
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_NOTIFICATION_API_TOKEN_FILE"))
	api, err := notificationCredentialSealerFromEnv("ops-api")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_NOTIFICATION_WORKER_TOKEN_FILE"))
	worker, err := notificationCredentialSealerFromEnv("ops-worker")
	if err != nil {
		t.Fatal(err)
	}
	tenant, object := uuid.New(), uuid.New()
	envelope, err := api.Seal(context.Background(), tenant, object, []byte("https://receiver.example/private-hook"))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := worker.Open(context.Background(), tenant, object, envelope)
	if err != nil || string(opened) != "https://receiver.example/private-hook" {
		t.Fatalf("worker endpoint open failed: %v", err)
	}
	if _, err := worker.Open(context.Background(), uuid.New(), object, envelope); err == nil {
		t.Fatal("cross-tenant envelope opened")
	}
	t.Log("actual production sealer factories: API seals, Worker opens, foreign tenant rejected")
}
