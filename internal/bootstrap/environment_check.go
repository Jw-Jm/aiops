package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

type EnvironmentFinding struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
}

type EnvironmentCheck struct {
	State     string               `json:"state"`
	Context   string               `json:"context"`
	Namespace string               `json:"namespace"`
	Scope     string               `json:"scope"`
	Findings  []EnvironmentFinding `json:"findings"`
}

type environmentObject struct {
	Metadata struct {
		Name        string            `json:"name"`
		Namespace   string            `json:"namespace"`
		UID         string            `json:"uid"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		ClaimRef struct {
			Namespace string `json:"namespace"`
		} `json:"claimRef"`
	} `json:"spec"`
	Subjects []struct {
		Namespace string `json:"namespace"`
	} `json:"subjects"`
}

// A deleted namespace does not prove retained volumes or permissions disappeared.
// This check never deletes resources or prints resource contents.
func InspectEnvironment(ctx context.Context, contextName, namespace string, run func(context.Context, string, ...string) ([]byte, error)) (EnvironmentCheck, error) {
	report := EnvironmentCheck{State: "UNKNOWN", Context: contextName, Namespace: namespace, Scope: "kubernetes-installation; external data and host files are not inspected", Findings: []EnvironmentFinding{}}
	if contextName == "" || !environmentName.MatchString(namespace) || namespace == "default" || strings.HasPrefix(namespace, "kube-") || run == nil {
		return report, errors.New("environment check requires explicit context and dedicated namespace")
	}
	get := func(resource string, args ...string) ([]byte, error) {
		out, err := run(ctx, "kubectl", append([]string{"--context", contextName, "get", resource}, args...)...)
		if err != nil {
			return nil, errors.New("environment check could not inspect " + resource)
		}
		return out, nil
	}
	raw, err := get("namespace", namespace, "--ignore-not-found=true", "-o", "json")
	if err != nil {
		return report, err
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		var ns environmentObject
		if json.Unmarshal(raw, &ns) != nil || ns.Metadata.Name != namespace || ns.Metadata.UID == "" {
			return report, errors.New("environment check received invalid namespace metadata")
		}
		report.Findings = append(report.Findings, EnvironmentFinding{Kind: "Namespace", Name: namespace, Reason: "target namespace already exists; not a new environment"})
	}
	for _, query := range []struct {
		resource, kind string
		args           []string
	}{
		{"persistentvolumes", "PersistentVolume", nil},
		{"rolebindings", "RoleBinding", []string{"--all-namespaces"}},
		{"roles", "Role", []string{"--all-namespaces"}},
		{"clusterrolebindings", "ClusterRoleBinding", nil},
		{"clusterroles", "ClusterRole", nil},
	} {
		raw, err := get(query.resource, append(query.args, "-o", "json")...)
		if err != nil {
			return report, err
		}
		var list struct {
			Items *[]environmentObject `json:"items"`
		}
		if json.Unmarshal(raw, &list) != nil || list.Items == nil {
			return report, errors.New("environment check received invalid " + query.resource + " list")
		}
		for _, item := range *list.Items {
			if item.Metadata.Name == "" {
				return report, errors.New("environment check received unnamed resource")
			}
			reason := ""
			if item.Metadata.Annotations["meta.helm.sh/release-namespace"] == namespace {
				reason = "resource still belongs to a release in target namespace"
			}
			if query.kind == "PersistentVolume" && item.Spec.ClaimRef.Namespace == namespace {
				reason = "volume still refers to target namespace; historical data may remain"
			}
			for _, subject := range item.Subjects {
				if subject.Namespace == namespace {
					reason = "permission binding still refers to target namespace"
				}
			}
			if reason != "" {
				report.Findings = append(report.Findings, EnvironmentFinding{Kind: query.kind, Namespace: item.Metadata.Namespace, Name: item.Metadata.Name, Reason: reason})
			}
		}
	}
	sort.Slice(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		return a.Kind+"/"+a.Namespace+"/"+a.Name < b.Kind+"/"+b.Namespace+"/"+b.Name
	})
	report.State = "CLEAN"
	if len(report.Findings) != 0 {
		report.State = "RESIDUAL"
	}
	return report, nil
}
