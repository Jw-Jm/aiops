package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/app"
	"ops-platform/internal/license"
	"ops-platform/internal/licensegate"
)

type assistantFixtureClusterIdentity struct{ uid string }

func (f assistantFixtureClusterIdentity) ConfirmIdentity(context.Context) (string, error) {
	return f.uid, nil
}

// Fixture identity and issuer are local to this process. Production built-in
// trust, Kubernetes identity verification and customer licenses are unchanged.
func assistantLicensedFixture(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := license.NewTrustSet(license.TrustEntry{Issuer: "isolated-assistant-evaluation", KeyID: "isolated-test", PublicKey: pub})
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.NewString()
	token, err := license.SignToken(priv, "isolated-test", license.Payload{SchemaVersion: license.SchemaVersion, Product: license.Product, LicenseID: "isolated-evaluation", Issuer: "isolated-assistant-evaluation", ClusterUID: uid, Entitlement: license.EntitlementAll, Validity: license.ValidityPerpetual, IssuedAt: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	gate := licensegate.NewGate(trust, func() string { return token }, assistantFixtureClusterIdentity{uid})
	gate.Refresh(ctx)
	if gate.Snapshot().Status != license.StatusActive {
		t.Fatal("signed fixture license did not verify")
	}
	child, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	go gate.Run(child, licensegate.RefreshInterval)
	return app.WithRuntimeLicenseGate(child, gate)
}
