package notification

import (
	"context"
	"net"
	"net/http"
	"ops-platform/internal/egress"
)

func restrictDeliveryClient(original *http.Client, allowed func(string) bool) (*http.Client, error) {
	return egress.GuardClient(original, allowed)
}
func dialAllowed(ctx context.Context, network, address string, allowed func(string) bool, lookup func(context.Context, string) ([]net.IPAddr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	return egress.DialAllowed(ctx, network, address, allowed, lookup, dial)
}
