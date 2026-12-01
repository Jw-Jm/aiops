package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateEndpointAcceptsOnlySealedHTTPSForms(t *testing.T) {
	for raw, valid := range map[string]bool{
		"https://receiver.local/hook":           true,
		"https://receiver.local:8443/hook":      true,
		"http://receiver.local/hook":            false,
		"https://user:pass@receiver.local/hook": false,
		"https://receiver.local/hook?token=1":   false,
		"https://receiver.local/hook#fragment":  false,
		" https://receiver.local/hook":          false,
		"":                                      false,
		"https://127.0.0.1:9/hook":              true,
		"ftp://receiver.local/hook":             false,
	} {
		if got := ValidateEndpoint(raw) == nil; got != valid {
			t.Fatalf("ValidateEndpoint(%q)=%v want %v", raw, got, valid)
		}
	}
}

func TestAllowedCIDRsDeniesEverythingWhenUnset(t *testing.T) {
	allow, err := AllowedCIDRs("")
	if err != nil {
		t.Fatal(err)
	}
	if allow("127.0.0.1") || allow("10.0.0.1") {
		t.Fatal("empty range list must deny every endpoint")
	}
	allow, err = AllowedCIDRs("127.0.0.1/32,::1/128")
	if err != nil {
		t.Fatal(err)
	}
	if !allow("127.0.0.1") || !allow("::1") || allow("192.0.2.10") {
		t.Fatal("cidr policy must allow only the configured ranges")
	}
	if _, err := AllowedCIDRs("not-a-cidr"); err == nil {
		t.Fatal("invalid cidr input accepted")
	}
}

func TestClassifyKeepsTimeoutsUnknownAndNeverReportsSuccess(t *testing.T) {
	outcome := classify(nil, context.DeadlineExceeded)
	if outcome.State != "unknown" || outcome.ResponseStatus != nil {
		t.Fatalf("deadline must stay unknown: %+v", outcome)
	}
	outcome = classify(nil, errors.New("dial tcp refused"))
	if outcome.State != "failed" || outcome.ResponseSummary == "" {
		t.Fatalf("transport failure must be failed with a reason: %+v", outcome)
	}
	status := 503
	response := &http.Response{StatusCode: status, Body: http.NoBody}
	outcome = classify(response, nil)
	if outcome.State != "failed" || *outcome.ResponseStatus != 503 {
		t.Fatalf("5xx must be failed: %+v", outcome)
	}
	status = 204
	response = &http.Response{StatusCode: status, Body: http.NoBody}
	outcome = classify(response, nil)
	if outcome.State != "delivered" {
		t.Fatalf("2xx must be delivered: %+v", outcome)
	}
}

func TestClassifySanitizesReceiptText(t *testing.T) {
	response := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok\xc3(\x00\xff" + strings.Repeat("x", 300)))}
	outcome := classify(response, nil)
	for _, r := range outcome.ResponseSummary {
		if r < 0x20 || r == 0x7f {
			t.Fatalf("receipt summary keeps control bytes: %q", outcome.ResponseSummary)
		}
	}
	if len(outcome.ResponseSummary) > 160 {
		t.Fatalf("receipt summary too long: %d", len(outcome.ResponseSummary))
	}
}

func TestDeliveryClientNeverFollowsRedirects(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer target.Close()
	client := DeliveryClient()
	client.Transport = target.Client().Transport
	response, err := client.Post(target.URL+"/hook", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	original := target.URL[len("https://"):]
	if response.StatusCode != http.StatusFound || response.Request.URL.Host != original {
		t.Fatalf("redirect was followed to %v with status %d", response.Request.URL, response.StatusCode)
	}
}
