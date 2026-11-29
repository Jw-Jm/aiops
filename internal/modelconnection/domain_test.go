package modelconnection

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/modelprofile"
)

func connection(baseURL, modelID string, context *int) Connection {
	return Connection{BaseURL: baseURL, ModelID: modelID, ContextValue: context}
}

func TestValidateBaseURLMatchesFrozenAddressRules(t *testing.T) {
	for _, valid := range []string{
		"http://127.0.0.1:18081/v1", "https://10.1.2.3/v1", "http://192.168.0.63:8080/v1",
		"https://ops-investigator.ops-system.svc.cluster.local/v1",
		"https://api.deepseek.com/v1",
	} {
		if err := ValidateBaseURL(valid); err != nil {
			t.Errorf("%q should be valid: %v", valid, err)
		}
	}
	for _, invalid := range []string{
		"", "https://api.openai.com/v1", "http://127.0.0.1:18081/v1?x=1",
		"http://user:pass@127.0.0.1:18081/v1", "http://127.0.0.1:18081/api",
		"http://127.0.0.1:18081/v1/models", "ftp://127.0.0.1/v1",
		"https://example.internal/v1",
		"http://api.deepseek.com/v1", "https://api.deepseek.com:443/v1",
		"https://api.deepseek.com.evil.test/v1", "https://api.deepseek.com/v1?x=1",
		"https://api.deepseek.com/v1#", "https://key@api.deepseek.com/v1",
	} {
		if err := ValidateBaseURL(invalid); err == nil {
			t.Errorf("%q should be rejected", invalid)
		}
	}
}

func TestHostedRouteStaysBoundToTheApprovedModel(t *testing.T) {
	if err := ValidateRoute("https://api.deepseek.com/v1", "deepseek-flash"); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"other-model", "deepseek-v4-pro", ""} {
		if err := ValidateRoute("https://api.deepseek.com/v1", model); err == nil {
			t.Fatalf("unapproved hosted model accepted: %q", model)
		}
	}
}

func TestAdmissionStaysUnknownWithoutFrozenMaterial(t *testing.T) {
	context := 32768
	c := connection("http://127.0.0.1:18081/v1", "Qwen3-32B", &context)
	c.EvaluateAdmission(nil, time.Now())
	if c.AdmissionState != "unknown" || c.AdmissionProfileReference != nil || c.AdmissionEvidenceDigest != nil {
		t.Fatalf("nil frozen material must keep the row unrunnable-looking: %+v", c)
	}
}

func admittedFixtureProfile() *modelprofile.Profile {
	return &modelprofile.Profile{
		SchemaVersion: "assistant-model-profile/v1", Version: "fixture-v1",
		ModelID: "Qwen3-32B", BaseURL: "http://127.0.0.1:18081/v1",
		ContextWindow: 32768, OutputTokenLimit: 4096, AdmissionState: "admitted",
		AdmissionEvidenceDigest: "sha256:" + repeat("a", 64), TaskKinds: []string{"data_query"},
	}
}

func repeat(char string, n int) string {
	out := make([]byte, 0, n)
	for len(out) < n {
		out = append(out, char[0])
	}
	return string(out)
}

func TestAdoptionMatchCarriesTheFrozenReference(t *testing.T) {
	frozen := admittedFixtureProfile()
	context := 16384
	c := connection(frozen.BaseURL, frozen.ModelID, &context)
	c.EvaluateAdmission(frozen, time.Now())
	if c.AdmissionState != "admitted" {
		t.Fatalf("matching endpoint and model should be admitted: %+v", c)
	}
	if c.AdmissionProfileReference == nil || *c.AdmissionProfileReference != frozen.Reference() {
		t.Fatalf("profile reference must come from the frozen material, got %v", c.AdmissionProfileReference)
	}
}

func TestOverclaimingContextOrEndpointStaysUnknown(t *testing.T) {
	frozen := admittedFixtureProfile()
	over := frozen.ContextWindow + 1
	for _, c := range []Connection{
		connection(frozen.BaseURL, "Other-Model", nil),
		connection("http://127.0.0.1:18082/v1", frozen.ModelID, nil),
		connection(frozen.BaseURL, frozen.ModelID, &over),
	} {
		c.EvaluateAdmission(frozen, time.Now())
		if c.AdmissionState != "unknown" || c.AdmissionProfileReference != nil {
			t.Fatalf("non-matching connection must stay unknown without a reference: %+v", c)
		}
	}
}

func TestUnavailableSealerFailsClosed(t *testing.T) {
	if _, err := (UnavailableSealer{}).Seal(t.Context(), uuid.New(), uuid.New(), []byte("k")); !errors.Is(err, ErrSealedCredential) {
		t.Fatalf("expected sealed-credential error, got %v", err)
	}
	if _, err := (UnavailableSealer{}).Open(t.Context(), uuid.New(), uuid.New(), platformcrypto.Envelope{}); !errors.Is(err, ErrSealedCredential) {
		t.Fatalf("expected sealed-credential error, got %v", err)
	}
}
