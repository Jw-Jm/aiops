package httpapi

import "testing"

func TestGraphCapabilitiesDistinguishScopeAndSourceHealth(t *testing.T) {
	for _, c := range []struct {
		name              string
		ok                bool
		freshness         string
		partial           bool
		sources, warnings []string
		ready, degraded   bool
	}{
		{"fresh", true, "fresh", false, nil, nil, true, false},
		{"authorized subset", true, "fresh", true, nil, []string{"scope_limited"}, true, false},
		{"source failure", true, "fresh", true, []string{"kubernetes"}, []string{"scope_limited"}, false, true},
		{"recovering", true, "stale", true, nil, []string{"scope_limited", "collection_recovering"}, false, true},
		{"unknown partial", true, "fresh", true, nil, nil, false, true},
		{"unknown warning", true, "fresh", true, nil, []string{"scope_limited", "unknown"}, false, true},
		{"stale", true, "stale", false, nil, nil, false, false},
		{"failed read", false, "", false, nil, nil, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ready, degraded := graphCapabilityState(c.ok, c.freshness, c.partial, c.sources, c.warnings)
			if ready != c.ready || degraded != c.degraded {
				t.Fatalf("got ready=%v degraded=%v", ready, degraded)
			}
		})
	}
}
