package openbao

import (
	"context"
	"fmt"
	"net/http"
)

func (c *Client) sourcePolicies(ctx context.Context) (map[string]string, error) {
	if c.sourceKey == "" {
		return nil, nil
	}
	var key dataResponse
	if err := c.request(ctx, http.MethodGet, "/v1/transit/keys/"+c.sourceKey, nil, &key); err != nil {
		return nil, asDriftIfNotFound(err, "source Transit key missing")
	}
	if key.Data["type"] != "aes256-gcm96" || key.Data["exportable"] != false || key.Data["allow_plaintext_backup"] != false {
		return nil, fmt.Errorf("%w: source key must be nonexportable aes256-gcm96", ErrConfigurationDrift)
	}
	decrypt := fmt.Sprintf("path %q { capabilities = [\"update\"] }", "transit/decrypt/"+c.sourceKey)
	return map[string]string{
		"ops-sources-" + c.sourceKey + "-ops-api-workload":    fmt.Sprintf("path %q { capabilities = [\"update\"] }", "transit/encrypt/"+c.sourceKey),
		"ops-sources-" + c.sourceKey + "-ops-worker-workload": decrypt,
	}, nil
}
func (c *Client) configureSources(ctx context.Context) error {
	policies, err := c.sourcePolicies(ctx)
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
func (c *Client) verifySources(ctx context.Context) error {
	policies, err := c.sourcePolicies(ctx)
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
			return fmt.Errorf("%w: source ACL changed", ErrConfigurationDrift)
		}
	}
	return nil
}
