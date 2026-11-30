package app

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"sync"
)

// A pooled TLS connection keeps the certificate used at its handshake. Rotate
// the pool with the leaf so continuous traffic cannot reuse an expired identity.
func newWorkloadTransport(config *tls.Config) http.RoundTripper {
	if config.GetClientCertificate == nil {
		return &http.Transport{TLSClientConfig: config}
	}
	return &workloadTransport{config: config}
}

type workloadPool struct {
	transport *http.Transport
	leaf      []byte
	users     int
	retired   bool
}

type workloadTransport struct {
	mu      sync.Mutex
	config  *tls.Config
	current *workloadPool
}

func (t *workloadTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.mu.Lock()
	certificate, err := t.config.GetClientCertificate(&tls.CertificateRequestInfo{})
	if err != nil {
		t.mu.Unlock()
		return nil, err
	}
	if certificate == nil || len(certificate.Certificate) == 0 {
		t.mu.Unlock()
		return nil, errors.New("workload client certificate unavailable")
	}
	if t.current == nil || !bytes.Equal(t.current.leaf, certificate.Certificate[0]) {
		if old := t.current; old != nil {
			old.retired = true
			if old.users == 0 {
				old.transport.CloseIdleConnections()
			}
		}
		config := t.config.Clone()
		config.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return certificate, nil }
		t.current = &workloadPool{transport: &http.Transport{TLSClientConfig: config}, leaf: append([]byte(nil), certificate.Certificate[0]...)}
	}
	pool := t.current
	pool.users++
	t.mu.Unlock()
	response, err := pool.transport.RoundTrip(request)
	if err != nil {
		t.release(pool)
		return nil, err
	}
	response.Body = &workloadResponseBody{ReadCloser: response.Body, release: func() { t.release(pool) }}
	return response, nil
}

func (t *workloadTransport) release(pool *workloadPool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	pool.users--
	if pool.retired && pool.users == 0 {
		pool.transport.CloseIdleConnections()
	}
}

func (t *workloadTransport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current != nil {
		t.current.transport.CloseIdleConnections()
	}
}

type workloadResponseBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *workloadResponseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}
