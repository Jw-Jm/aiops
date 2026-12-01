package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

// Source credentials are refreshed from their Secret projection on each call.
// Existing external bearer files retain their wire semantics; the explicit
// versioned Basic form supports the locked Victoria native HTTP servers. It is
// deliberately separate from Kubernetes projected ServiceAccount JWT handling.
// The /v2 envelope additionally declares which registered auth reference and
// credential revision the material belongs to, so the runtime can prove the
// file it reads is the credential the registration points at.
type httpSourceTransport struct {
	base http.RoundTripper
	file string
}

type sourceCredentialEnvelope struct {
	BindingNonce       string `json:"bindingNonce,omitempty"`
	SchemaVersion      string `json:"schemaVersion"`
	Mode               string `json:"mode"`
	Token              string `json:"token,omitempty"`
	Username           string `json:"username"`
	Password           string `json:"password"`
	AuthRef            string `json:"authRef"`
	CredentialRevision int64  `json:"credentialRevision"`
}

var authRefPattern = regexp.MustCompile(`^openbao://[A-Za-z0-9_./-]+$`)

func decodeSourceCredential(raw []byte) (sourceCredentialEnvelope, error) {
	var credential sourceCredentialEnvelope
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&credential) != nil || decoder.Decode(new(any)) != io.EOF {
		return credential, errors.New("source credential envelope invalid")
	}
	if credential.SchemaVersion != "ops-source-http-credentials/v1" && credential.SchemaVersion != "ops-source-http-credentials/v2" {
		return credential, errors.New("source credential envelope version unsupported")
	}
	if credential.SchemaVersion == "ops-source-http-credentials/v2" && (!authRefPattern.MatchString(credential.AuthRef) || credential.CredentialRevision < 1) {
		return credential, errors.New("source credential envelope binding invalid")
	}
	if credential.BindingNonce != "" {
		nonce, err := base64.RawStdEncoding.DecodeString(credential.BindingNonce)
		if err != nil || len(nonce) != 32 {
			return credential, errors.New("source credential binding nonce invalid")
		}
	}
	return credential, nil
}

func (t httpSourceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	raw, err := readCredentialFile(t.file)
	if err != nil {
		return nil, err
	}
	copy := request.Clone(request.Context())
	copy.Header = request.Header.Clone()
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		credential, err := decodeSourceCredential(raw)
		if err != nil || credential.Mode != "basic" || !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`).MatchString(credential.Username) || !regexp.MustCompile(`^[!-~]{24,256}$`).MatchString(credential.Password) || request.URL.Scheme != "https" {
			return nil, errors.New("source Basic credential requires its explicit version and TLS")
		}
		copy.SetBasicAuth(credential.Username, credential.Password)
	} else {
		token := strings.TrimSpace(string(raw))
		if token == "" || strings.ContainsAny(token, " \t\r\n") {
			return nil, errors.New("source bearer credential invalid")
		}
		copy.Header.Set("Authorization", "Bearer "+token)
	}
	return t.base.RoundTrip(copy)
}

func readCredentialFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("source credential unavailable")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	if err != nil || len(raw) == 0 || len(raw) > 64<<10 {
		return nil, errors.New("source credential invalid")
	}
	return raw, nil
}

// credentialBinding reports how a credential file declares the registration
// material it carries. Only the /v2 envelope declares a binding; opaque bearer
// files and /v1 envelopes declare none and stay unverifiable rather than
// trusted. The digest identifies the material without exposing it.
type credentialBinding struct {
	SchemaVersion string
	AuthRef       string
	Revision      int64
	Digest        string
}

func readCredentialBinding(path string) (credentialBinding, error) {
	raw, err := readCredentialFile(path)
	sum := sha256.Sum256(raw)
	binding := credentialBinding{Digest: "sha256:" + hex.EncodeToString(sum[:])}
	if err != nil {
		return binding, err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return binding, nil
	}
	credential, err := decodeSourceCredential(raw)
	if err != nil {
		return binding, err
	}
	binding.SchemaVersion = credential.SchemaVersion
	if credential.SchemaVersion == "ops-source-http-credentials/v2" {
		binding.AuthRef, binding.Revision = credential.AuthRef, credential.CredentialRevision
	}
	return binding, nil
}
