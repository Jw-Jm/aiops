package notification

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestDeliveryDialUsesOnlyTheValidatedLiteralAddress(t *testing.T) {
	allow, _ := AllowedCIDRs("192.0.2.0/24")
	lookups, dials := 0, 0
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		lookups++
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}, {IP: net.ParseIP("192.0.2.7")}}, nil
	}
	var peer net.Conn
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		dials++
		if address != "192.0.2.7:443" {
			t.Fatalf("unapproved dial %s", address)
		}
		a, b := net.Pipe()
		peer = b
		return a, nil
	}
	connection, err := dialAllowed(context.Background(), "tcp", "receiver.example:443", allow, lookup, dial)
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
	peer.Close()
	if lookups != 1 || dials != 1 {
		t.Fatalf("lookups=%d dials=%d", lookups, dials)
	}
	for _, target := range []string{"127.0.0.1:443", "[::1]:443"} {
		if _, err := dialAllowed(context.Background(), "tcp", target, allow, lookup, dial); err == nil {
			t.Fatal("forbidden IP connected")
		}
	}
	if dials != 1 {
		t.Fatal("forbidden addresses reached dialer")
	}
}

func TestReceiptNeverRetainsReceiverBody(t *testing.T) {
	for _, status := range []int{200, 404, 500} {
		outcome := classify(&http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("secret-webhook-path /hooks/private-secret"))}, nil)
		if strings.Contains(outcome.ResponseSummary, "secret") {
			t.Fatal("receiver echoed a secret into receipt")
		}
	}
}

func TestGuardedDeliveryPreservesTLSAndDisablesProxyAndRedirects(t *testing.T) {
	client, err := restrictDeliveryClient(http.DefaultClient, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.DialTLSContext != nil || transport.DialTLS != nil {
		t.Fatal("transport bypasses guarded dialing")
	}
	if transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("TLS verification disabled")
	}
	if client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("redirect allowed")
	}
}
