package app

import (
	"errors"
	"os"

	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/integrations/openbao"
	"ops-platform/internal/modelconnection"
)

// modelCredentialSealerFromEnv mirrors the native MFA backend: an OpenBao
// Transit key reached through the projected service-account identity. A
// dedicated model key is preferred; the existing native secret key is reused
// otherwise because Transit envelopes are bound per (tenant, connection) AAD,
// so model keys never mix with MFA material. No key configured means the
// feature fails closed instead of storing plaintext.
func modelCredentialSealerFromEnv() (modelconnection.CredentialSealer, error) {
	key := os.Getenv("OPENBAO_MODEL_TRANSIT_KEY")
	if key == "" {
		key = os.Getenv("OPENBAO_MFA_TRANSIT_KEY")
	}
	if key == "" {
		return modelconnection.UnavailableSealer{}, nil
	}
	ca, err := os.ReadFile(os.Getenv("OPENBAO_CA_FILE"))
	if err != nil {
		return nil, errors.New("model credential OpenBao CA is unavailable")
	}
	client, err := openbao.NewClient(openbao.ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), ServerName: os.Getenv("OPENBAO_SERVER_NAME"), CACertBundle: ca, ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN")})
	if err != nil {
		return nil, errors.New("model credential OpenBao configuration is invalid")
	}
	transit, err := openbao.NewProjectedTransit(client, os.Getenv("OPENBAO_PROJECTED_TOKEN_FILE"), "ops-api")
	if err != nil {
		return nil, errors.New("model credential projected identity is unavailable")
	}
	protector, err := platformcrypto.NewTransitProtector(transit, key)
	if err != nil {
		return nil, err
	}
	return modelconnection.SealerFromProtector(protector), nil
}
