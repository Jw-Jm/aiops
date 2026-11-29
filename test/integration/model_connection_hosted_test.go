package integration

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"ops-platform/internal/modelconnection"
)

// Explicitly opt in with a private repository-external credential file. This
// tests the product probe, without assigning admission or modifying a platform.
func TestModelConnectionHostedProbe(t *testing.T) {
	path := os.Getenv("OPS_MODEL_REAL_CONFIG_FILE")
	if path == "" {
		t.Skip("private real model configuration required")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		t.Fatal("private model configuration required")
	}
	raw, err := os.ReadFile(path)
	var config struct {
		BaseURL string `json:"baseURL"`
		Model   string `json:"model"`
		APIKey  string `json:"apiKey"`
	}
	if err != nil || json.Unmarshal(raw, &config) != nil || config.APIKey == "" {
		t.Fatal("model configuration unavailable")
	}
	if err := modelconnection.ValidateRoute(config.BaseURL, config.Model); err != nil {
		t.Fatal(err)
	}
	if config.BaseURL != "https://api.deepseek.com/v1" || config.Model != "deepseek-flash" {
		t.Fatal("this acceptance is limited to the authorized provider/model")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	limit := 16384
	result := modelconnection.Probe(ctx, config.BaseURL, config.Model, config.APIKey, &limit)
	evidence, _ := json.Marshal(result)
	t.Log("product real-provider probe", string(evidence))
	if result.State != "passed" || result.TaskProtocolSupported == nil || !*result.TaskProtocolSupported {
		t.Fatal("product probe did not accept the real provider task protocol")
	}
}
