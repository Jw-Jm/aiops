package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

const (
	testIssuer    = "ops-issuer-proto"
	testKeyID     = "k1"
	testClusterID = "d1c5d94c-0eb3-6e8b-bf48-a688311abbcf"
)

func mustKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return pub, priv
}

func mustTrust(t *testing.T, pub ed25519.PublicKey) *TrustSet {
	t.Helper()
	trust, err := NewTrustSet(TrustEntry{Issuer: testIssuer, KeyID: testKeyID, PublicKey: pub})
	if err != nil {
		t.Fatalf("trust set: %v", err)
	}
	return trust
}

func validPayload() Payload {
	return Payload{
		SchemaVersion: SchemaVersion,
		Product:       Product,
		LicenseID:     "lic-20261124-a",
		Issuer:        testIssuer,
		ClusterUID:    testClusterID,
		Entitlement:   EntitlementAll,
		Validity:      ValidityPerpetual,
		IssuedAt:      "2026-11-24T00:00:00Z",
	}
}

func mustSign(t *testing.T, priv ed25519.PrivateKey, kid string, p Payload) string {
	t.Helper()
	token, err := SignToken(priv, kid, p)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return token
}

// craftToken signs arbitrary header and payload bytes so structural rejection
// tests can mutate fields; the signature will not verify, which is fine
// because the checks under test run before signature verification.
func craftToken(t *testing.T, priv ed25519.PrivateKey, headerJSON, payloadJSON []byte) string {
	t.Helper()
	h := base64.RawURLEncoding.EncodeToString(headerJSON)
	b := base64.RawURLEncoding.EncodeToString(payloadJSON)
	sig := ed25519.Sign(priv, []byte(h+"."+b))
	return h + "." + b + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// nonCanonicalVariant finds an alternative base64url spelling of seg that
// decodes to the same bytes (requires leftover bits in the final quantum).
func nonCanonicalVariant(seg string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil || len(raw)%3 == 0 {
		return "", false
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	for _, ch := range alphabet {
		candidate := seg[:len(seg)-1] + string(ch)
		if candidate == seg {
			continue
		}
		if dec, err := base64.RawURLEncoding.DecodeString(candidate); err == nil && string(dec) == string(raw) {
			return candidate, true
		}
	}
	return "", false
}

func wantCode(t *testing.T, perr *Error, code string) {
	t.Helper()
	if perr == nil {
		t.Fatalf("want code %s, got no error", code)
	}
	if perr.Code != code {
		t.Fatalf("want code %s, got %s (%s)", code, perr.Code, perr.Detail)
	}
}

func TestSignParseVerifyActive(t *testing.T) {
	pub, priv := mustKeyPair(t)
	trust := mustTrust(t, pub)
	token := mustSign(t, priv, testKeyID, validPayload())

	p, perr := Parse(trust, token)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	if p.LicenseID != "lic-20261124-a" || p.ClusterUID != testClusterID {
		t.Fatalf("payload roundtrip mismatch: %+v", p)
	}
	status, _, evalErr := Evaluate(trust, token, testClusterID, true)
	if status != StatusActive || evalErr != nil {
		t.Fatalf("want ACTIVE, got %s (%v)", status, evalErr)
	}
}

func TestEvaluateStates(t *testing.T) {
	pub, priv := mustKeyPair(t)
	trust := mustTrust(t, pub)
	token := mustSign(t, priv, testKeyID, validPayload())

	status, _, _ := Evaluate(trust, "", testClusterID, true)
	if status != StatusMissing {
		t.Fatalf("empty token: want MISSING, got %s", status)
	}
	status, _, evalErr := Evaluate(trust, token, testClusterID, false)
	if status != StatusIdentityUnavailable || evalErr == nil || evalErr.Code != CodeIdentityUnavailable {
		t.Fatalf("unconfirmed identity: want IDENTITY_UNAVAILABLE, got %s (%v)", status, evalErr)
	}
	status, _, evalErr = Evaluate(trust, token, "11111111-1111-4111-8111-111111111111", true)
	if status != StatusClusterMismatch || evalErr == nil || evalErr.Code != CodeClusterMismatch {
		t.Fatalf("wrong cluster: want CLUSTER_MISMATCH, got %s (%v)", status, evalErr)
	}
	status, _, evalErr = Evaluate(trust, "garbage.token.here", testClusterID, true)
	if status != StatusInvalid || evalErr == nil {
		t.Fatalf("garbage token: want INVALID, got %s (%v)", status, evalErr)
	}
}

func TestPayloadRejections(t *testing.T) {
	pub, priv := mustKeyPair(t)
	trust := mustTrust(t, pub)
	base := mustSign(t, priv, testKeyID, validPayload())

	cases := []struct {
		name  string
		field string
		value string
		code  string
	}{
		{"product", "product", "ops-suite", CodeFieldFixed},
		{"entitlement", "entitlement", "basic", CodeFieldFixed},
		{"validity", "validity", "trial-1y", CodeFieldFixed},
		{"schema", "schemaVersion", "cluster-license/v2", CodeSchemaUnsupported},
		{"license id", "licenseId", "bad id!", CodeIDInvalid},
		{"issuer", "issuer", "other-issuer", CodeIssuerMismatch},
		{"cluster uid", "clusterUID", "not-a-uuid", CodeClusterInvalid},
		{"issued at offset", "issuedAt", "2026-11-24T08:00:00+08:00", CodeTimestampInvalid},
	}
	for _, c := range cases {
		parts := strings.Split(base, ".")
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatalf("payload json: %v", err)
		}
		fields[c.field] = c.value
		mutated, _ := json.Marshal(fields)
		token := parts[0] + "." + base64.RawURLEncoding.EncodeToString(mutated) + "." + parts[2]
		_, perr := Parse(trust, token)
		wantCode(t, perr, c.code)
	}
}

func TestStructuralRejections(t *testing.T) {
	pub, priv := mustKeyPair(t)
	trust := mustTrust(t, pub)
	base := mustSign(t, priv, testKeyID, validPayload())
	parts := strings.Split(base, ".")
	payloadJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])

	t.Run("alg confusion", func(t *testing.T) {
		for _, alg := range []string{"none", "HS256", "ES256"} {
			h, _ := json.Marshal(Header{Alg: alg, Typ: TokenType, KeyID: testKeyID})
			_, perr := Parse(trust, craftToken(t, priv, h, payloadJSON))
			wantCode(t, perr, CodeAlgUnsupported)
		}
	})
	t.Run("typ mismatch", func(t *testing.T) {
		h, _ := json.Marshal(Header{Alg: Algorithm, Typ: "JWT", KeyID: testKeyID})
		_, perr := Parse(trust, craftToken(t, priv, h, payloadJSON))
		wantCode(t, perr, CodeTypeMismatch)
	})
	t.Run("unknown kid", func(t *testing.T) {
		h, _ := json.Marshal(Header{Alg: Algorithm, Typ: TokenType, KeyID: "ghost"})
		_, perr := Parse(trust, craftToken(t, priv, h, payloadJSON))
		wantCode(t, perr, CodeKeyUnknown)
	})
	t.Run("unknown header field", func(t *testing.T) {
		_, perr := Parse(trust, craftToken(t, priv, []byte(`{"alg":"EdDSA","typ":"ops-license-v1","kid":"k1","jku":"https://x/jwks"}`), payloadJSON))
		wantCode(t, perr, CodeFieldUnknown)
	})
	t.Run("unknown payload field", func(t *testing.T) {
		_, perr := Parse(trust, craftToken(t, priv, []byte(`{"alg":"EdDSA","typ":"ops-license-v1","kid":"k1"}`), []byte(`{"schemaVersion":"cluster-license/v1","product":"ops-platform","licenseId":"x","issuer":"ops-issuer-proto","clusterUID":"`+testClusterID+`","entitlement":"all","validity":"perpetual","issuedAt":"2026-11-24T00:00:00Z","tier":"gold"}`)))
		wantCode(t, perr, CodeFieldUnknown)
	})
	t.Run("missing payload field", func(t *testing.T) {
		_, perr := Parse(trust, craftToken(t, priv, []byte(`{"alg":"EdDSA","typ":"ops-license-v1","kid":"k1"}`), []byte(`{"schemaVersion":"cluster-license/v1","product":"ops-platform","licenseId":"x","issuer":"ops-issuer-proto","clusterUID":"`+testClusterID+`","entitlement":"all","validity":"perpetual"}`)))
		wantCode(t, perr, CodeFieldMissing)
	})
	t.Run("duplicate payload key", func(t *testing.T) {
		dup := `{"schemaVersion":"cluster-license/v2","schemaVersion":"cluster-license/v1","product":"ops-platform","licenseId":"x","issuer":"ops-issuer-proto","clusterUID":"` + testClusterID + `","entitlement":"all","validity":"perpetual","issuedAt":"2026-11-24T00:00:00Z"}`
		_, perr := Parse(trust, craftToken(t, priv, []byte(`{"alg":"EdDSA","typ":"ops-license-v1","kid":"k1"}`), []byte(dup)))
		wantCode(t, perr, CodeFieldDuplicate)
	})
	t.Run("header not an object", func(t *testing.T) {
		_, perr := Parse(trust, craftToken(t, priv, []byte(`[1]`), payloadJSON))
		wantCode(t, perr, CodeHeaderInvalid)
	})
	t.Run("segment count", func(t *testing.T) {
		_, perr := Parse(trust, base+"."+parts[2])
		wantCode(t, perr, CodeEncodingInvalid)
	})
	t.Run("padded base64", func(t *testing.T) {
		_, perr := Parse(trust, parts[0]+"."+parts[1]+"="+parts[2])
		wantCode(t, perr, CodeEncodingInvalid)
	})
	t.Run("non-canonical base64", func(t *testing.T) {
		variant, ok := nonCanonicalVariant(parts[0])
		if !ok {
			t.Skip("header segment carries no leftover bits")
		}
		_, perr := Parse(trust, variant+"."+parts[1]+"."+parts[2])
		wantCode(t, perr, CodeEncodingInvalid)
	})
	t.Run("oversized token", func(t *testing.T) {
		_, perr := Parse(trust, strings.Repeat("eC", 9000)+"."+parts[1]+"."+parts[2])
		wantCode(t, perr, CodeTooLarge)
	})
	t.Run("flipped signature", func(t *testing.T) {
		sig := []byte(parts[2])
		sig[0] ^= 0x01
		_, perr := Parse(trust, parts[0]+"."+parts[1]+"."+string(sig))
		wantCode(t, perr, CodeSignatureInvalid)
	})
	t.Run("untrusted signer", func(t *testing.T) {
		_, other := mustKeyPair(t)
		token := mustSign(t, other, testKeyID, validPayload())
		_, perr := Parse(trust, token)
		wantCode(t, perr, CodeSignatureInvalid)
	})
}

func TestTrustSetValidation(t *testing.T) {
	pub, _ := mustKeyPair(t)
	if _, err := NewTrustSet(
		TrustEntry{Issuer: testIssuer, KeyID: testKeyID, PublicKey: pub},
		TrustEntry{Issuer: testIssuer, KeyID: testKeyID, PublicKey: pub},
	); err == nil {
		t.Fatal("duplicate kid accepted")
	}
	short := pub[:16]
	if _, err := NewTrustSet(TrustEntry{Issuer: testIssuer, KeyID: testKeyID, PublicKey: short}); err == nil {
		t.Fatal("short public key accepted")
	}
	if _, err := NewTrustSet(TrustEntry{Issuer: "", KeyID: testKeyID, PublicKey: pub}); err == nil {
		t.Fatal("empty issuer accepted")
	}
}
