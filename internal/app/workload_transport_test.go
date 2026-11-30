package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkloadTransportRotatesPooledClientIdentity(t *testing.T) {
	for _, rotating := range []bool{false, true} {
		t.Run(fmt.Sprint("rotating=", rotating), func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			caTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "transport test CA"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
			caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &key.PublicKey, key)
			if err != nil {
				t.Fatal(err)
			}
			ca, err := x509.ParseCertificate(caDER)
			if err != nil {
				t.Fatal(err)
			}
			issue := func(serial int64, lifetime time.Duration) *tls.Certificate {
				private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				leaf := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(lifetime), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
				der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &private.PublicKey, key)
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := x509.ParseCertificate(der)
				if err != nil {
					t.Fatal(err)
				}
				return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private, Leaf: parsed}
			}
			first, second := issue(2, 10*time.Minute), issue(3, 20*time.Minute)
			var active atomic.Pointer[tls.Certificate]
			active.Store(first)
			var clock atomic.Int64
			clock.Store(now.Unix())
			var unavailable atomic.Bool
			var requests atomic.Int64
			var mu sync.Mutex
			addresses := []string{}
			roots := x509.NewCertPool()
			roots.AddCert(ca)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				mu.Lock()
				addresses = append(addresses, r.RemoteAddr)
				mu.Unlock()
				peer := r.TLS.PeerCertificates[0]
				if _, err := peer.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: time.Unix(clock.Load(), 0), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
					w.WriteHeader(http.StatusForbidden)
				}
				fmt.Fprint(w, peer.SerialNumber)
			}))
			server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
			closed := make(chan string, 8)
			server.Config.ConnState = func(connection net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					closed <- connection.RemoteAddr().String()
				}
			}
			server.StartTLS()
			defer server.Close()
			serverRoots := x509.NewCertPool()
			serverRoots.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
			config := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: serverRoots, GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				if unavailable.Load() {
					return nil, errors.New("current identity unavailable")
				}
				return active.Load(), nil
			}}
			var transport http.RoundTripper = &http.Transport{TLSClientConfig: config}
			if rotating {
				transport = newWorkloadTransport(config)
			}
			client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
			defer client.CloseIdleConnections()
			read := func(want int, serial string) {
				response, err := client.Get(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil || response.StatusCode != want || string(body) != serial {
					t.Fatalf("status=%d serial=%s error=%v", response.StatusCode, body, err)
				}
			}
			read(200, "2")
			read(200, "2")
			mu.Lock()
			reused := addresses[0] == addresses[1]
			mu.Unlock()
			if !reused {
				t.Fatal("test did not exercise an actually reused TLS connection")
			}
			var inFlight *http.Response
			if rotating {
				inFlight, err = client.Get(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer inFlight.Body.Close()
			}
			active.Store(second)
			clock.Store(now.Add(11 * time.Minute).Unix())
			if !rotating {
				read(403, "2")
				return
			}
			read(200, "3")
			read(200, "3")
			mu.Lock()
			reusedNew := addresses[3] == addresses[4] && addresses[1] != addresses[3]
			oldAddress := addresses[2]
			mu.Unlock()
			if !reusedNew {
				t.Fatal("rotation did not replace the old pool while preserving new keepalive reuse")
			}
			body, err := io.ReadAll(inFlight.Body)
			inFlight.Body.Close()
			if err != nil || inFlight.StatusCode != 200 || string(body) != "2" {
				t.Fatal("rotation interrupted an already admitted response")
			}
			select {
			case address := <-closed:
				if address != oldAddress {
					t.Fatal("closed the current connection instead of the retired pool")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("retired connection remained open after its last response closed")
			}
			before := requests.Load()
			unavailable.Store(true)
			if response, err := client.Get(server.URL); err == nil {
				response.Body.Close()
				t.Fatal("unavailable current identity reused a previously authenticated connection")
			}
			if requests.Load() != before {
				t.Fatal("failed identity validation still reached the service")
			}
			unavailable.Store(false)
			active.Store(nil)
			if response, err := client.Get(server.URL); err == nil {
				response.Body.Close()
				t.Fatal("missing current certificate reused an old connection")
			}
		})
	}
}
