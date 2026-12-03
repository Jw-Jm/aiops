package jobtemplate

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestValidateParamsRejectsNonLiteralAndOutOfBoundsInput(t *testing.T) {
	valid := map[string]any{"name": "web-7f9c", "lines": float64(100)}
	if _, err := ValidateParams(KindLogs, valid); err != nil {
		t.Fatalf("valid params rejected: %v", err)
	}
	for name, params := range map[string]map[string]any{
		"missing lines":      {"name": "web-7f9c"},
		"missing name":       {"lines": float64(100)},
		"lines too low":      {"name": "web-7f9c", "lines": float64(9)},
		"lines too high":     {"name": "web-7f9c", "lines": float64(501)},
		"lines fractional":   {"name": "web-7f9c", "lines": 10.5},
		"lines string":       {"name": "web-7f9c", "lines": "100"},
		"shell separator":    {"name": "web;rm -rf /", "lines": float64(100)},
		"shell substitution": {"name": "web$(id)", "lines": float64(100)},
		"backtick":           {"name": "`id`", "lines": float64(100)},
		"whitespace":         {"name": "web pod", "lines": float64(100)},
		"uppercase":          {"name": "WebPod", "lines": float64(100)},
		"leading dot":        {"name": ".web", "lines": float64(100)},
		"trailing dot":       {"name": "web.", "lines": float64(100)},
		"name too long":      {"name": strings.Repeat("a", 254), "lines": float64(100)},
		"unknown parameter":  {"name": "web-7f9c", "lines": float64(100), "extra": "x"},
	} {
		if _, err := ValidateParams(KindLogs, params); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s accepted: %v", name, err)
		}
	}
	describe := map[string]any{"name": "order-worker-b81c"}
	clean, err := ValidateParams(KindDescribe, describe)
	if err != nil || clean["name"] != "order-worker-b81c" {
		t.Fatalf("describe params: %v %v", clean, err)
	}
	if _, err := ValidateParams("freeform", map[string]any{"command": "rm -rf /"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown kind accepted")
	}
}

func TestComposeRendersOnlyFixedFamilies(t *testing.T) {
	logs, err := Compose(KindLogs, map[string]any{"name": "gateway-api-7f9c", "lines": float64(120)}, "commerce")
	if err != nil || logs != "kubectl logs gateway-api-7f9c -n commerce --tail 120" {
		t.Fatalf("logs compose: %q %v", logs, err)
	}
	describe, err := Compose(KindDescribe, map[string]any{"name": "order-worker-b81c"}, "payments")
	if err != nil || describe != "kubectl describe pod order-worker-b81c -n payments" {
		t.Fatalf("describe compose: %q %v", describe, err)
	}
	if _, err := Compose(KindLogs, map[string]any{"name": "gateway-api-7f9c", "lines": float64(1)}, "commerce"); !errors.Is(err, ErrInvalid) {
		t.Fatal("out-of-bounds lines accepted")
	}
}

func TestValidateNameAndNamespace(t *testing.T) {
	for _, name := range []string{"", " ", " lead", "trail ", strings.Repeat("a", 129)} {
		if ValidateName(name) == nil {
			t.Fatalf("invalid template name accepted: %q", name)
		}
	}
	if ValidateName("重启采集") != nil {
		t.Fatal("unicode template name must stay valid; only length and framing are constrained")
	}
	for _, ns := range []string{"", "Commerce", "bad_ns", strings.Repeat("a", 64), "-lead", "trail-"} {
		if ValidateNamespace(ns) == nil {
			t.Fatalf("invalid namespace accepted: %q", ns)
		}
	}
	if ValidateNamespace("commerce") != nil || ValidateNamespace("kube-system") != nil || ValidateNamespace("a") != nil {
		t.Fatal("valid namespace rejected")
	}
}

func TestPreviewRequestJSONDecodesParams(t *testing.T) {
	var in PreviewRequest
	if err := json.Unmarshal([]byte(`{"target":{"namespace":"commerce","name":"gw"},"params":{"name":"gw","lines":42}}`), &in); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, err := ValidateParams(KindLogs, in.Params); err != nil {
		t.Fatalf("decoded params invalid: %v", err)
	}
}
