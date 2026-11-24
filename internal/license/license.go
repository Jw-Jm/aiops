// Package license fixes the customer-side cluster license contract
// (cluster-license/v1) from docs/plans/cluster-license-and-auto-unseal-20261124.md.
//
// Token bytes: base64url(header) "." base64url(payload) "." base64url(sig).
// Segments are unpadded canonical base64url (re-encoding must reproduce the
// segment); the whole token is capped at 16 KiB. The signature input is the
// raw ASCII bytes of the first two segments joined by a single dot; the
// algorithm is Ed25519 and the signature is exactly 64 bytes. The protected
// header is {"alg":"EdDSA","typ":"ops-license-v1","kid":...} with alg and typ
// fixed and kid resolved only against the built-in trust set — the token never
// carries or names a fetchable public key. The payload carries exactly the
// eight contract fields; schemaVersion, product, entitlement and validity are
// fixed values, clusterUID is the licensed kube-system Namespace UUID and
// issuedAt is an RFC3339 UTC timestamp recorded for audit only. Parsing
// rejects duplicate JSON keys, unknown fields, missing fields, malformed or
// non-canonical encodings and trailing data; every rejection maps to one
// fixed Code.
package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"ops-platform/internal/strictjson"
)

const (
	SchemaVersion     = "cluster-license/v1"
	TokenType         = "ops-license-v1"
	Product           = "ops-platform"
	EntitlementAll    = "all"
	ValidityPerpetual = "perpetual"
	Algorithm         = "EdDSA"
	MaxTokenBytes     = 16 * 1024
)

type Header struct {
	Alg   string `json:"alg"`
	Typ   string `json:"typ"`
	KeyID string `json:"kid"`
}

type Payload struct {
	SchemaVersion string `json:"schemaVersion"`
	Product       string `json:"product"`
	LicenseID     string `json:"licenseId"`
	Issuer        string `json:"issuer"`
	ClusterUID    string `json:"clusterUID"`
	Entitlement   string `json:"entitlement"`
	Validity      string `json:"validity"`
	IssuedAt      string `json:"issuedAt"`
}

var (
	headerFields  = map[string]struct{}{"alg": {}, "typ": {}, "kid": {}}
	payloadFields = map[string]struct{}{
		"schemaVersion": {}, "product": {}, "licenseId": {}, "issuer": {},
		"clusterUID": {}, "entitlement": {}, "validity": {}, "issuedAt": {},
	}
	licenseIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// TrustEntry binds one issuer key id to one Ed25519 public key. Entries come
// from the built-in trust set shipped with the program (work packages 2 and 6
// provision it); they are never read from licenses or editable configuration.
type TrustEntry struct {
	Issuer    string
	KeyID     string
	PublicKey ed25519.PublicKey
}

// TrustSet is the built-in issuer key set. Key ids are unique across the set.
type TrustSet struct {
	byKeyID map[string]TrustEntry
}

func NewTrustSet(entries ...TrustEntry) (*TrustSet, error) {
	byKeyID := make(map[string]TrustEntry, len(entries))
	for _, e := range entries {
		if e.Issuer == "" || e.KeyID == "" {
			return nil, errors.New("trust entry issuer and key id are required")
		}
		if len(e.PublicKey) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("trust entry %q: public key must be an Ed25519 public key", e.KeyID)
		}
		if _, dup := byKeyID[e.KeyID]; dup {
			return nil, fmt.Errorf("duplicate trust key id %q", e.KeyID)
		}
		byKeyID[e.KeyID] = e
	}
	return &TrustSet{byKeyID: byKeyID}, nil
}

func (t *TrustSet) Lookup(keyID string) (TrustEntry, bool) {
	e, ok := t.byKeyID[keyID]
	return e, ok
}

// SignToken encodes and signs one payload with an issuer key. It exists for
// the issuer-side adapter and tests; customer code must never call it.
func SignToken(priv ed25519.PrivateKey, keyID string, p Payload) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("Ed25519 private key of full size is required")
	}
	if keyID == "" {
		return "", errors.New("key id is required")
	}
	if perr := validatePayload(&p); perr != nil {
		return "", perr
	}
	headerJSON, err := json.Marshal(Header{Alg: Algorithm, Typ: TokenType, KeyID: keyID})
	if err != nil {
		return "", err
	}
	payloadJSON, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	h := base64.RawURLEncoding.EncodeToString(headerJSON)
	b := base64.RawURLEncoding.EncodeToString(payloadJSON)
	sig := ed25519.Sign(priv, []byte(h+"."+b))
	return h + "." + b + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// Parse verifies a token byte-for-byte against the trust set and returns the
// payload only when every structural, trust and signature check passes.
func Parse(trust *TrustSet, token string) (*Payload, *Error) {
	if len(token) > MaxTokenBytes {
		return nil, errf(CodeTooLarge, "token is %d bytes, cap is %d", len(token), MaxTokenBytes)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errf(CodeEncodingInvalid, "token must have three dot-separated segments, got %d", len(parts))
	}
	headerRaw, herr := decodeSegment(parts[0])
	if herr != nil {
		return nil, herr
	}
	payloadRaw, perr := decodeSegment(parts[1])
	if perr != nil {
		return nil, perr
	}
	sig, serr := decodeSegment(parts[2])
	if serr != nil {
		return nil, errf(CodeSignatureInvalid, "signature segment: %s", serr.Detail)
	}
	if serr := strictjson.Scan(headerRaw); serr != nil {
		return nil, mapScan(serr, CodeHeaderInvalid)
	}
	if ferr := checkFields(headerRaw, headerFields); ferr != nil {
		return nil, ferr
	}
	var h Header
	if err := json.Unmarshal(headerRaw, &h); err != nil {
		return nil, errf(CodeHeaderInvalid, "header is not a valid JSON object: %v", err)
	}
	if h.Alg != Algorithm {
		return nil, errf(CodeAlgUnsupported, "alg must be %q, got %q", Algorithm, h.Alg)
	}
	if h.Typ != TokenType {
		return nil, errf(CodeTypeMismatch, "typ must be %q, got %q", TokenType, h.Typ)
	}
	if h.KeyID == "" {
		return nil, errf(CodeHeaderInvalid, "header kid is required")
	}
	entry, ok := trust.Lookup(h.KeyID)
	if !ok {
		return nil, errf(CodeKeyUnknown, "kid %q is not in the built-in trust set", h.KeyID)
	}
	if serr := strictjson.Scan(payloadRaw); serr != nil {
		return nil, mapScan(serr, CodePayloadInvalid)
	}
	if ferr := checkFields(payloadRaw, payloadFields); ferr != nil {
		return nil, ferr
	}
	var p Payload
	if err := json.Unmarshal(payloadRaw, &p); err != nil {
		return nil, errf(CodePayloadInvalid, "payload is not a valid JSON object: %v", err)
	}
	if perr := validatePayload(&p); perr != nil {
		return nil, perr
	}
	if p.Issuer != entry.Issuer {
		return nil, errf(CodeIssuerMismatch, "issuer %q does not match trust entry for kid %q", p.Issuer, h.KeyID)
	}
	if !ed25519.Verify(entry.PublicKey, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, errf(CodeSignatureInvalid, "Ed25519 signature does not verify against kid %q", h.KeyID)
	}
	return &p, nil
}

// Evaluate derives the runtime status from a live, freshly confirmed cluster
// identity and the license token. Identity confirmation always comes first:
// an unconfirmed cluster identity is never papered over by a cached value
// (plan §3.3).
func Evaluate(trust *TrustSet, token, actualClusterUID string, identityConfirmed bool) (Status, *Payload, *Error) {
	if !identityConfirmed {
		return StatusIdentityUnavailable, nil, errf(CodeIdentityUnavailable, "live cluster identity has not been confirmed this process start")
	}
	if token == "" {
		return StatusMissing, nil, errf(CodeMissing, "no license token is present")
	}
	p, perr := Parse(trust, token)
	if perr != nil {
		return StatusInvalid, nil, perr
	}
	if p.ClusterUID != actualClusterUID {
		return StatusClusterMismatch, p, errf(CodeClusterMismatch, "license is bound to cluster %s, running cluster is %s", p.ClusterUID, actualClusterUID)
	}
	return StatusActive, p, nil
}

func decodeSegment(part string) ([]byte, *Error) {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return nil, errf(CodeEncodingInvalid, "segment is not valid base64url: %v", err)
	}
	if base64.RawURLEncoding.EncodeToString(raw) != part {
		return nil, errf(CodeEncodingInvalid, "segment encoding is not canonical unpadded base64url")
	}
	return raw, nil
}

func checkFields(raw []byte, allowed map[string]struct{}) *Error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return errf(CodePayloadInvalid, "not a JSON object: %v", err)
	}
	for name := range fields {
		if _, ok := allowed[name]; !ok {
			return errf(CodeFieldUnknown, "unknown field %q", name)
		}
	}
	for name := range allowed {
		if _, ok := fields[name]; !ok {
			return errf(CodeFieldMissing, "missing field %q", name)
		}
	}
	return nil
}

func validatePayload(p *Payload) *Error {
	switch {
	case p.SchemaVersion != SchemaVersion:
		return errf(CodeSchemaUnsupported, "schemaVersion must be %q, got %q", SchemaVersion, p.SchemaVersion)
	case p.Product != Product:
		return errf(CodeFieldFixed, "product must be %q, got %q", Product, p.Product)
	case p.Entitlement != EntitlementAll:
		return errf(CodeFieldFixed, "entitlement must be %q, got %q", EntitlementAll, p.Entitlement)
	case p.Validity != ValidityPerpetual:
		return errf(CodeFieldFixed, "validity must be %q, got %q", ValidityPerpetual, p.Validity)
	}
	if !licenseIDPattern.MatchString(p.LicenseID) {
		return errf(CodeIDInvalid, "licenseId must match [A-Za-z0-9][A-Za-z0-9._-]{0,127}, got %q", p.LicenseID)
	}
	if p.Issuer == "" {
		return errf(CodeFieldMissing, "missing field %q", "issuer")
	}
	if _, err := uuid.Parse(p.ClusterUID); err != nil {
		return errf(CodeClusterInvalid, "clusterUID must be a UUID, got %q", p.ClusterUID)
	}
	if !strings.HasSuffix(p.IssuedAt, "Z") {
		return errf(CodeTimestampInvalid, "issuedAt must be UTC with Z suffix, got %q", p.IssuedAt)
	}
	if _, err := time.Parse(time.RFC3339, p.IssuedAt); err != nil {
		return errf(CodeTimestampInvalid, "issuedAt is not RFC3339: %v", err)
	}
	return nil
}

func mapScan(s *strictjson.Error, objectCode string) *Error {
	switch s.Kind {
	case strictjson.KindDuplicate:
		return errf(CodeFieldDuplicate, "%s", s.Error())
	case strictjson.KindNotObject:
		return errf(objectCode, "%s", s.Error())
	default:
		return errf(CodeEncodingInvalid, "%s", s.Error())
	}
}
