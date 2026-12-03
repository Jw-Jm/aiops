// Package jobtemplate stores controlled job templates: operator-authored
// command families with literal parameters. Templates never store or execute
// shell text — the server composes the preview command from the enumerated
// kind, and the operator still enters and confirms the actual command through
// the normal controlled execution flow (ADR-0003).
package jobtemplate

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	ErrInvalid  = errors.New("job template input is invalid")
	ErrDenied   = errors.New("job template request is not authorized")
	ErrConflict = errors.New("job template revision or identity conflicts with current state")
	ErrNotFound = errors.New("job template or version was not found")
)

// The controlled command families. Adding a family means adding a server-side
// spec and composer here; templates cannot carry arbitrary commands.
const (
	KindLogs     = "logs"
	KindDescribe = "describe"
)

const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// DNS-1123 subdomain/label rules keep every parameter a plain literal: the
// allowed characters cannot form shell syntax.
var (
	namePattern      = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	namespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
)

// ParamSpec declares one literal parameter of a command family. The spec is
// server-owned; templates and callers cannot widen it.
type ParamSpec struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Min      *int   `json:"min,omitempty"`
	Max      *int   `json:"max,omitempty"`
	MaxLeng  *int   `json:"maxLength,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
}

func intPtr(v int) *int { return &v }

func specsForKind(kind string) ([]ParamSpec, bool) {
	switch kind {
	case KindLogs:
		return []ParamSpec{
			{Name: "name", Type: "string", Required: true, MaxLeng: intPtr(253), Pattern: namePattern.String()},
			{Name: "lines", Type: "integer", Required: true, Min: intPtr(10), Max: intPtr(500)},
		}, true
	case KindDescribe:
		return []ParamSpec{
			{Name: "name", Type: "string", Required: true, MaxLeng: intPtr(253), Pattern: namePattern.String()},
		}, true
	}
	return nil, false
}

// Parameters returns the literal-parameter contract of a kind. Unknown kinds
// have no parameters and cannot exist.
func Parameters(kind string) ([]ParamSpec, bool) {
	return specsForKind(kind)
}

// ValidateParams checks literal parameter values against the family spec:
// presence, type, bounds and character set. Everything else is rejected.
func ValidateParams(kind string, params map[string]any) (map[string]any, error) {
	specs, ok := specsForKind(kind)
	if !ok {
		return nil, ErrInvalid
	}
	clean := map[string]any{}
	for _, spec := range specs {
		raw, present := params[spec.Name]
		if !present || raw == nil {
			if spec.Required {
				return nil, fmt.Errorf("%w: parameter %s is required", ErrInvalid, spec.Name)
			}
			continue
		}
		switch spec.Type {
		case "integer":
			number, ok := raw.(float64)
			if !ok || number != float64(int(number)) {
				return nil, fmt.Errorf("%w: parameter %s must be an integer", ErrInvalid, spec.Name)
			}
			if spec.Min != nil && int(number) < *spec.Min || spec.Max != nil && int(number) > *spec.Max {
				return nil, fmt.Errorf("%w: parameter %s must be between %d and %d", ErrInvalid, spec.Name, *spec.Min, *spec.Max)
			}
			clean[spec.Name] = int(number)
		case "string":
			value, ok := raw.(string)
			if !ok || len(value) == 0 || spec.MaxLeng != nil && len(value) > *spec.MaxLeng || spec.Pattern != "" && !regexp.MustCompile(spec.Pattern).MatchString(value) {
				return nil, fmt.Errorf("%w: parameter %s is not a valid literal", ErrInvalid, spec.Name)
			}
			clean[spec.Name] = value
		}
	}
	for name := range params {
		if _, known := clean[name]; !known {
			return nil, fmt.Errorf("%w: parameter %s is not part of this template", ErrInvalid, name)
		}
	}
	return clean, nil
}

// ValidateNamespace enforces DNS-1123 labels for the template scope.
func ValidateNamespace(namespace string) error {
	if namespace == "" || len(namespace) > 63 || !namespacePattern.MatchString(namespace) {
		return fmt.Errorf("%w: namespace is not a valid DNS label", ErrInvalid)
	}
	return nil
}

// ValidateName enforces the operator-facing template name.
func ValidateName(name string) error {
	trimmed := strings.TrimSpace(name)
	if name == "" || trimmed != name || len(name) > 128 {
		return fmt.Errorf("%w: template name is invalid", ErrInvalid)
	}
	return nil
}

// Compose renders the fixed command of a family. The format strings live only
// here; no caller input reaches them unvalidated.
func Compose(kind string, params map[string]any, namespace string) (string, error) {
	clean, err := ValidateParams(kind, params)
	if err != nil {
		return "", err
	}
	name := clean["name"].(string)
	switch kind {
	case KindLogs:
		return fmt.Sprintf("kubectl logs %s -n %s --tail %d", name, namespace, clean["lines"].(int)), nil
	case KindDescribe:
		return fmt.Sprintf("kubectl describe pod %s -n %s", name, namespace), nil
	}
	return "", ErrInvalid
}
