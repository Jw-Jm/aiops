package app

import (
	"ops-platform/internal/datascope"
	"testing"
)

func TestAutomaticRuntimeRebindNeverWidensFrozenScope(t *testing.T) {
	ceiling := datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps", "ops"}}, RequiredLabels: map[string]string{"tenant": "tenant-a"}}
	for _, tc := range []struct {
		name    string
		current datascope.Mapping
		allowed bool
	}{
		{"narrow", datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps"}}, RequiredLabels: map[string]string{"tenant": "tenant-a", "app": "api"}}, true},
		{"extra namespace", datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps", "private"}}, RequiredLabels: ceiling.RequiredLabels}, false},
		{"removed dimension", datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}}, RequiredLabels: ceiling.RequiredLabels}, false},
		{"removed predicate", datascope.Mapping{Scopes: ceiling.Scopes}, false},
		{"changed tenant", datascope.Mapping{NativeTenant: "other", Scopes: ceiling.Scopes, RequiredLabels: ceiling.RequiredLabels}, false},
		{"new dimension", datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps"}, "project": {"unknown"}}, RequiredLabels: ceiling.RequiredLabels}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if withinRuntimeScope(ceiling, tc.current) != tc.allowed {
				t.Fatal("unexpected scope expansion decision")
			}
		})
	}
}
