package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"ops-platform/internal/action"
	"ops-platform/internal/integrations/kubernetes"
)

const collectorServiceAccount = "ops-collector"

// Only TokenRequest uses the Worker credential. Data requests receive the
// separate collector token; neither token is persisted or returned to the UI.
type collectorCredential struct {
	issuer    *action.KubernetesREST
	namespace string
	gate      chan struct{}
	token     string
	refreshAt time.Time
	now       func() time.Time
}

func newCollectorCredential(issuer *action.KubernetesREST, namespace string) *collectorCredential {
	return &collectorCredential{issuer: issuer, namespace: namespace, gate: make(chan struct{}, 1), now: time.Now}
}
func (c *collectorCredential) Token(ctx context.Context) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case c.gate <- struct{}{}:
	case <-bounded.Done():
		return "", errors.New("collector credential renewal unavailable")
	}
	defer func() { <-c.gate }()
	if c.token != "" && c.now().Before(c.refreshAt) {
		return c.token, nil
	}
	issued, err := c.issuer.ServiceAccountToken(bounded, c.namespace, collectorServiceAccount, 600)
	if err != nil || len(issued.Token) > 32<<10 || len(issued.Token) < 32 || strings.ContainsAny(issued.Token, " \t\r\n") || strings.Count(issued.Token, ".") != 2 {
		return "", errors.New("collector credential renewal unavailable")
	}
	raw, decodeErr := base64.RawURLEncoding.DecodeString(strings.Split(issued.Token, ".")[1])
	var claims struct {
		Subject string `json:"sub"`
		Expires int64  `json:"exp"`
	}
	if decodeErr != nil || json.Unmarshal(raw, &claims) != nil || claims.Subject != "system:serviceaccount:"+c.namespace+":"+collectorServiceAccount {
		return "", errors.New("collector credential renewal unavailable")
	}

	now := c.now()
	tokenExpiry := time.Unix(claims.Expires, 0)
	if claims.Expires <= 0 || !tokenExpiry.After(now) || tokenExpiry.Sub(issued.ExpiresAt) > 30*time.Second || issued.ExpiresAt.Sub(tokenExpiry) > 30*time.Second {
		return "", errors.New("collector credential renewal unavailable")
	}
	if !issued.ExpiresAt.After(now) {
		return "", errors.New("collector credential renewal unavailable")
	}
	c.token = issued.Token
	c.refreshAt = now.Add(issued.ExpiresAt.Sub(now) * 2 / 3)
	return c.token, nil
}

type collectorIssuerTransport struct {
	base   http.RoundTripper
	budget *kubernetes.RateBudget
}

func (t collectorIssuerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.budget.Wait(r.Context()); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(r)
}
func (t collectorIssuerTransport) CloseIdleConnections() {
	if close, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		close.CloseIdleConnections()
	}
}

type collectorDataTransport struct {
	base   http.RoundTripper
	issuer *http.Client
}

func (t collectorDataTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.base.RoundTrip(r)
}
func (t collectorDataTransport) CloseIdleConnections() {
	if close, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		close.CloseIdleConnections()
	}
	t.issuer.CloseIdleConnections()
}
