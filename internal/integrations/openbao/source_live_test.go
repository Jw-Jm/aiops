package openbao

import (
	"context"
	"os"
	"testing"
)

func TestSourceProjectedTransitLive(t *testing.T) {
	if os.Getenv("OPS_MANAGED_SOURCE_LIVE") != "1" {
		t.Skip("owned managed-source OpenBao harness required")
	}
	ca, err := os.ReadFile(os.Getenv("OPENBAO_CA_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(os.Getenv("OPS_SOURCE_BAO_ROOT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := NewClient(ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), ServerName: "localhost", CACertBundle: ca, Token: string(root), ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN"), SourceKey: "source-review"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := admin.configureSources(ctx); err != nil {
		t.Fatal(err)
	}
	for _, sa := range []string{"ops-api", "ops-worker"} {
		role := sa + "-workload"
		if err := admin.ensurePolicy(ctx, role, runtimePolicies[role]); err != nil {
			t.Fatal(err)
		}
		admin.sourceKey = ""
		if err := admin.ensureKubernetesWorkloadRole(ctx, role, sa); err != nil {
			t.Fatal(err)
		}
		admin.sourceKey = "source-review"
		if err := admin.ensureKubernetesWorkloadRole(ctx, role, sa); err != nil {
			t.Fatal(err)
		}
	}
	if err := admin.verifySources(ctx); err != nil {
		t.Fatal(err)
	}
	client := func(account, path string) *ProjectedTransit {
		base, err := NewClient(ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), ServerName: "localhost", CACertBundle: ca, ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN")})
		if err != nil {
			t.Fatal(err)
		}
		projected, err := NewProjectedTransit(base, os.Getenv(path), account)
		if err != nil {
			t.Fatal(err)
		}
		return projected
	}
	api := client("ops-api", "OPS_SOURCE_API_TOKEN_FILE")
	worker := client("ops-worker", "OPS_SOURCE_WORKER_TOKEN_FILE")
	encrypted, err := api.TransitEncrypt(ctx, "source-review", []byte("fixture-source-secret"), []byte("tenant/source/version"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := worker.TransitDecrypt(ctx, "source-review", encrypted.Ciphertext, []byte("tenant/source/version"))
	if err != nil || string(plain) != "fixture-source-secret" {
		t.Fatal("source worker open failed", err)
	}
	if _, err := api.TransitDecrypt(ctx, "source-review", encrypted.Ciphertext, []byte("tenant/source/version")); err == nil {
		t.Fatal("API obtained source decrypt privilege")
	}
	if _, err := worker.TransitEncrypt(ctx, "source-review", []byte("forbidden"), nil); err == nil {
		t.Fatal("Worker obtained source encrypt privilege")
	}
	if _, err := worker.TransitDecrypt(ctx, "source-review", encrypted.Ciphertext, []byte("foreign/tenant/source")); err == nil {
		t.Fatal("source AAD boundary bypassed")
	}
	if _, err := worker.TransitDecrypt(ctx, "source-review-mfa", encrypted.Ciphertext, nil); err == nil {
		t.Fatal("Worker obtained unrelated key privilege")
	}
	t.Log("real TLS OpenBao + Kubernetes TokenReview: API encrypt only, Worker decrypt only, foreign AAD/key denied; exact base-role upgrade verified")
}
