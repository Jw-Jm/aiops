package app

import (
	"context"
	"github.com/google/uuid"
	"os"
	"testing"
)

func TestSourceSealerRequiresDedicatedKey(t *testing.T) {
	t.Setenv("OPENBAO_SOURCE_TRANSIT_KEY", "")
	t.Setenv("OPENBAO_MFA_TRANSIT_KEY", "other-key")
	sealer, err := sourceCredentialSealerFromEnv("ops-api")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sealer.Seal(context.Background(), uuid.New(), uuid.New(), []byte("secret")); err == nil {
		t.Fatal("source key fell back to another key")
	}
	for _, key := range []string{"other-key", "evidence-archive", "../other"} {
		t.Setenv("OPENBAO_SOURCE_TRANSIT_KEY", key)
		if _, err := sourceCredentialSealerFromEnv("ops-worker"); err == nil {
			t.Fatal("unsafe source key accepted", key)
		}
	}
}
func TestSourceSealersActualProjectedIdentities(t *testing.T) {
	if os.Getenv("OPS_MANAGED_SOURCE_LIVE") != "1" {
		t.Skip("owned managed-source OpenBao harness required")
	}
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_API_TOKEN_FILE"))
	api, err := sourceCredentialSealerFromEnv("ops-api")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_WORKER_TOKEN_FILE"))
	worker, err := sourceCredentialSealerFromEnv("ops-worker")
	if err != nil {
		t.Fatal(err)
	}
	tenant, object := uuid.New(), uuid.New()
	envelope, err := api.Seal(context.Background(), tenant, object, []byte("fixture-source-material"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := worker.Open(context.Background(), tenant, object, envelope)
	if err != nil || string(plain) != "fixture-source-material" {
		t.Fatal("source factory failed", err)
	}
	if _, err := api.Open(context.Background(), tenant, object, envelope); err == nil {
		t.Fatal("API opened source credential")
	}
	if _, err := worker.Open(context.Background(), uuid.New(), object, envelope); err == nil {
		t.Fatal("wrong tenant opened source material")
	}
	t.Log("production source sealer factories use separate actual API/Worker Kubernetes roles and preserve object AAD")
}
