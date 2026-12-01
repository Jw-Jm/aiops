package openbao

import (
	"context"
	"fmt"
	"net/http"
)

func priorWorkloadPolicies(raw any, role string, expected []any) bool {
	values, ok := raw.([]any)
	if !ok || len(values) == 0 {
		return false
	}
	allowed := map[any]bool{}
	for _, value := range expected {
		allowed[value] = true
	}
	seen := map[string]bool{}
	for _, value := range values {
		name, ok := value.(string)
		if !ok || !allowed[name] || seen[name] {
			return false
		}
		seen[name] = true
	}
	return seen[role]
}

func (c *Client) notificationPolicies(ctx context.Context) (map[string]string, error) {
	if c.notificationKey == "" {
		return nil, nil
	}
	var key dataResponse
	if err := c.request(ctx, http.MethodGet, "/v1/transit/keys/"+c.notificationKey, nil, &key); err != nil {
		return nil, asDriftIfNotFound(err, "notification Transit key missing")
	}
	if key.Data["type"] != "aes256-gcm96" || key.Data["exportable"] != false || key.Data["allow_plaintext_backup"] != false {
		return nil, fmt.Errorf("%w: notification key must be nonexportable aes256-gcm96", ErrConfigurationDrift)
	}
	decrypt := fmt.Sprintf("path %q { capabilities = [\"update\"] }", "transit/decrypt/"+c.notificationKey)
	return map[string]string{
		"ops-notifications-" + c.notificationKey + "-ops-api-workload":    fmt.Sprintf("path %q { capabilities = [\"update\"] }\n%s", "transit/encrypt/"+c.notificationKey, decrypt),
		"ops-notifications-" + c.notificationKey + "-ops-worker-workload": decrypt,
	}, nil
}
func (c *Client) configureNotifications(ctx context.Context) error {
	policies, err := c.notificationPolicies(ctx)
	if err != nil {
		return err
	}
	for name, policy := range policies {
		if err := c.ensurePolicy(ctx, name, policy); err != nil {
			return err
		}
	}
	return nil
}
func (c *Client) verifyNotifications(ctx context.Context) error {
	policies, err := c.notificationPolicies(ctx)
	if err != nil {
		return err
	}
	for name, policy := range policies {
		var existing dataResponse
		if err := c.request(ctx, http.MethodGet, "/v1/sys/policies/acl/"+name, nil, &existing); err != nil {
			return err
		}
		current, _ := existing.Data["policy"].(string)
		if !allowsCommandPolicy(name, current, policy) {
			return fmt.Errorf("%w: notification ACL changed", ErrConfigurationDrift)
		}
	}
	return nil
}
