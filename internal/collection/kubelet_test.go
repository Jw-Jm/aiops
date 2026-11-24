package collection

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNativeUIDSamplesNeverJoinByNameOrInventMissingData(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	raw := []byte(fmt.Sprintf(`{"pods":[{"podRef":{"name":"p","namespace":"apps","uid":"11111111-1111-4111-8111-111111111111"},"containers":[{"name":"main","cpu":{"time":%q,"usageCoreNanoSeconds":1500000000},"memory":{"time":%q,"workingSetBytes":1234}}]}]}`, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)))
	out, err := Samples(raw, "apps", now)
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{`uid="11111111-1111-4111-8111-111111111111"`, `1.500000000`, `1234`, fmt.Sprint(now.UnixMilli())} {
		if !strings.Contains(string(out), needle) {
			t.Fatalf("missing native value: %s", needle)
		}
	}
	for _, v := range []struct {
		raw []byte
		ns  string
		now time.Time
	}{{raw, "other", now}, {raw, "apps", now.Add(time.Minute)}, {raw, "apps", now.Add(-time.Minute)}, {[]byte(strings.ReplaceAll(string(raw), "11111111-1111-4111-8111-111111111111", "same-name")), "apps", now}, {[]byte(`{"pods":[]}`), "apps", now}, {[]byte(`invalid`), "apps", now}} {
		if _, err := Samples(v.raw, v.ns, v.now); err == nil {
			t.Fatal("invalid, stale or out-of-scope sample accepted")
		}
	}
}
