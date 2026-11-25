package license

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
)

//go:embed trust.json
var builtinTrustJSON []byte

// BuiltinTrust never reads trust roots from deployment configuration or tokens.
func BuiltinTrust() (*TrustSet, error) {
	var entries []struct {
		Issuer    string `json:"issuer"`
		KeyID     string `json:"keyId"`
		PublicKey string `json:"publicKey"`
	}
	if json.Unmarshal(builtinTrustJSON, &entries) != nil {
		return nil, errors.New("built-in license trust invalid")
	}
	var trust []TrustEntry
	for _, e := range entries {
		raw, err := base64.StdEncoding.DecodeString(e.PublicKey)
		if err != nil {
			return nil, errors.New("built-in license public key invalid")
		}
		trust = append(trust, TrustEntry{Issuer: e.Issuer, KeyID: e.KeyID, PublicKey: ed25519.PublicKey(raw)})
	}
	return NewTrustSet(trust...)
}
