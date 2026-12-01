package openbao

import (
	"context"
	"os"
	"testing"
	"time"
)

// The harness owns a separate TLS OpenBao and temporary Kubernetes identities.
// It never configures the main environment's OpenBao or its keys.
func TestNotificationProjectedTransitLive(t *testing.T) {
	if os.Getenv("OPS_NOTIFICATION_NATIVE_OPENBAO") != "1" {
		t.Skip("isolated OpenBao/TokenReview harness required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ca, err := os.ReadFile(os.Getenv("OPENBAO_CA_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(os.Getenv("OPS_NOTIFICATION_ROOT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := NewClient(ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), CACertBundle: ca, Token: string(root), ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN"), NotificationKey: "notification-review"})
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.configureNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	for _, sa := range []string{"ops-api", "ops-worker"} {
		role := sa + "-workload"
		if err := admin.ensurePolicy(ctx, role, runtimePolicies[role]); err != nil {
			t.Fatal(err)
		}
		admin.notificationKey = ""
		if err := admin.ensureKubernetesWorkloadRole(ctx, role, sa); err != nil {
			t.Fatal(err)
		}
		admin.notificationKey = "notification-review"
		if err := admin.ensureKubernetesWorkloadRole(ctx, role, sa); err != nil {
			t.Fatal(err)
		}
	}
	if err := admin.verifyNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	client := func(sa string) *ProjectedTransit {
		c, err := NewClient(ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), CACertBundle: ca, ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN")})
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewProjectedTransit(c, os.Getenv("OPS_NOTIFICATION_"+map[string]string{"ops-api": "API", "ops-worker": "WORKER"}[sa]+"_TOKEN_FILE"), sa)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	api, worker := client("ops-api"), client("ops-worker")
	aad := []byte("notification/tenant/object")
	encrypted, err := api.TransitEncrypt(ctx, "notification-review", []byte("private-endpoint"), aad)
	if err != nil {
		t.Fatal(err)
	}
	clear, err := worker.TransitDecrypt(ctx, "notification-review", encrypted.Ciphertext, aad)
	if err != nil || string(clear) != "private-endpoint" {
		t.Fatalf("worker decrypt failed: %v", err)
	}
	if _, err := worker.TransitEncrypt(ctx, "notification-review", []byte("forbidden"), aad); err == nil {
		t.Fatal("Worker obtained encryption permission")
	}
	if _, err := worker.TransitDecrypt(ctx, "notification-review", encrypted.Ciphertext, []byte("foreign/tenant")); err == nil {
		t.Fatal("AAD object binding bypassed")
	}
	if _, err := worker.TransitDecrypt(ctx, "native-review", encrypted.Ciphertext, aad); err == nil {
		t.Fatal("Worker obtained MFA-key access")
	}
	t.Log("real TLS OpenBao + Kubernetes TokenReview: API encrypts; Worker decrypts only its dedicated key; wrong AAD, encryption and MFA access denied")
}
