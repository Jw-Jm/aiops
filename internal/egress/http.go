package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

var ErrDenied = errors.New("outbound egress policy denied the destination")

func GuardClient(original *http.Client, allowed func(string) bool, ports ...func(string) bool) (*http.Client, error) {
	if original == nil || allowed == nil {
		return nil, errors.New("outbound client and destination policy required")
	}
	base := original.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	transport, ok := base.(*http.Transport)
	if !ok {
		return nil, errors.New("outbound delivery requires a guarded HTTP transport")
	}
	guarded := transport.Clone()
	guarded.Proxy = nil
	guarded.DialTLSContext = nil
	guarded.DialTLS = nil
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	guarded.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if len(ports) > 0 && ports[0] != nil {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if !ports[0](port) {
				return nil, ErrDenied
			}
		}
		return DialAllowed(ctx, network, address, allowed, net.DefaultResolver.LookupIPAddr, dialer.DialContext)
	}
	client := *original
	client.Transport = guarded
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if client.Timeout <= 0 || client.Timeout > 8*time.Second {
		client.Timeout = 8 * time.Second
	}
	return &client, nil
}

// Resolve once and dial only the validated literal address; TLS still verifies
// the original hostname. Neither proxies nor a second DNS lookup can bypass it.
func DialAllowed(ctx context.Context, network, address string, allowed func(string) bool, lookup func(context.Context, string) ([]net.IPAddr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var addresses []net.IPAddr
	if ip := net.ParseIP(host); ip != nil {
		addresses = []net.IPAddr{{IP: ip}}
	} else {
		addresses, err = lookup(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	last := ErrDenied
	for _, address := range addresses {
		if address.Zone != "" || !allowed(address.IP.String()) {
			continue
		}
		connection, err := dial(ctx, network, net.JoinHostPort(address.IP.String(), port))
		if err == nil {
			return connection, nil
		}
		last = err
	}
	return nil, last
}
