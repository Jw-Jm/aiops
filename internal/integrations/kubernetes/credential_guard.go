package kubernetes

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

type CredentialIdentity struct {
	Digest    string
	ExpiresAt time.Time
}

// RequireCredentialCheck is construction-only. The callback receives a pinned
// client so its multi-request proof cannot mix credentials during rotation.
func (c *Client) RequireCredentialCheck(check func(context.Context, *Client, CredentialIdentity) (time.Time, error)) error {
	if c.credential == nil || check == nil {
		return ErrReadOnlyQualification
	}
	source := c.credential
	gate := make(chan struct{}, 1)
	lastDigest := ""
	validUntil := time.Time{}
	retryAt := time.Time{}
	c.credential = func(ctx context.Context) (string, error) {
		bounded, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		select {
		case gate <- struct{}{}:
		case <-bounded.Done():
			return "", ErrReadOnlyQualification
		}
		defer func() { <-gate }()
		token, err := source(bounded)
		if err != nil {
			token = ""
		} // The callback records an unknown check without a network probe.
		digest := sha256.Sum256([]byte(token))
		identity := CredentialIdentity{Digest: "sha256:" + hex.EncodeToString(digest[:])}
		now := time.Now()
		if identity.Digest == lastDigest && now.Before(validUntil) {
			return token, nil
		}
		if identity.Digest == lastDigest && now.Before(retryAt) {
			return "", ErrReadOnlyQualification
		}
		pinned := *c
		pinned.credential = func(context.Context) (string, error) { return token, nil }
		parts := strings.Split(token, ".")
		if len(parts) == 3 {
			raw, e := base64.RawURLEncoding.DecodeString(parts[1])
			var claims struct {
				Expires int64 `json:"exp"`
			}
			if e == nil && json.Unmarshal(raw, &claims) == nil {
				identity.ExpiresAt = time.Unix(claims.Expires, 0)
			}
		}
		lastDigest = identity.Digest
		validUntil = time.Time{}
		retryAt = now.Add(30 * time.Second)
		until, err := check(bounded, &pinned, identity)
		if err != nil || !identity.ExpiresAt.After(time.Now().Add(15*time.Second)) {
			return "", ErrReadOnlyQualification
		}
		maximum := identity.ExpiresAt.Add(-15 * time.Second)
		if until.After(maximum) {
			until = maximum
		}
		if !until.After(time.Now()) {
			return "", ErrReadOnlyQualification
		}
		validUntil = until
		retryAt = time.Time{}
		return token, nil
	}
	return nil
}
func (c *Client) CheckCredential(ctx context.Context) error {
	if c.credential == nil {
		return ErrReadOnlyQualification
	}
	_, err := c.credential(ctx)
	return err
}
