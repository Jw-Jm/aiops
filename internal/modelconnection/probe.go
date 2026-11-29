package modelconnection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// ProbeOutcome is the bounded real test of one connection. It observes
// connectivity, authentication, model presence, the task protocol and the
// context capability; it carries no secret and no admission material.
type ProbeOutcome struct {
	State                 string
	Checks                []Check
	FailureCode           *string
	TaskProtocolSupported *bool
	ProviderContextMax    *int
}

const (
	probeTimeout      = 8 * time.Second
	probeBodyLimit    = 256 << 10
	chatAttemptBudget = 2
)

// probeClient refuses redirects so a validated endpoint cannot bounce a
// credential to another target.
func probeClient() *http.Client {
	return &http.Client{
		Timeout:       probeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (o *ProbeOutcome) check(name, state, detail string) {
	o.Checks = append(o.Checks, Check{Name: name, State: state, Detail: detail})
}

func (o *ProbeOutcome) fail(code, detail string) {
	if o.FailureCode == nil {
		o.FailureCode = &code
	}
	// Early returns skip the final state resolution, so every failure marks
	// the outcome explicitly.
	o.State = "failed"
}

func classifyTransport(err error) (code string) {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	return "unreachable"
}

func probeDo(ctx context.Context, client *http.Client, method, url, apiKey string, body []byte) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Accept", "application/json")
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, probeBodyLimit+1))
	if err != nil || len(payload) > probeBodyLimit {
		return response, nil, fmt.Errorf("response body unavailable")
	}
	return response, payload, nil
}

type modelsDocument struct {
	Data []map[string]any `json:"data"`
}

// Probe runs the bounded real checks. requestedContext is the manual value or
// nil for automatic detection; the outcome reports a measured provider
// maximum whenever the service exposes one.
func Probe(ctx context.Context, baseURL, modelID, apiKey string, requestedContext *int) ProbeOutcome {
	client := probeClient()
	outcome := ProbeOutcome{}

	// 1. Model listing covers reachability, authentication and presence for
	// OpenAI-compatible servers; failures here map to explicit codes.
	listed, presenceKnown := false, false
	response, body, err := probeDo(ctx, client, http.MethodGet, strings.TrimSuffix(baseURL, "/")+"/models", apiKey, nil)
	switch {
	case err != nil:
		code := classifyTransport(err)
		outcome.check("reachability", "failed", "服务连接失败")
		outcome.fail(code, "服务连接失败")
		return outcome
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		outcome.check("reachability", "passed", "")
		outcome.check("authentication", "failed", fmt.Sprintf("服务返回 HTTP %d，鉴权未通过", response.StatusCode))
		outcome.fail("authentication_failed", "鉴权未通过")
		return outcome
	case response.StatusCode >= 200 && response.StatusCode < 300:
		listed = true
		outcome.check("reachability", "passed", "")
		outcome.check("authentication", "passed", "")
	default:
		// Listing is optional on some compatible servers; keep reachability
		// and defer authentication and presence to the chat completion.
		outcome.check("reachability", "passed", fmt.Sprintf("/models 返回 HTTP %d，改用对话接口继续检查", response.StatusCode))
	}
	if listed {
		var document modelsDocument
		if json.Unmarshal(body, &document) == nil {
			found, providerMax := scanModelEntry(document.Data, modelID)
			if found {
				presenceKnown = true
				outcome.check("model_presence", "passed", "")
			} else if len(document.Data) > 0 {
				presenceKnown = true
				outcome.check("model_presence", "failed", "服务未提供该模型 ID")
				outcome.fail("model_missing", "服务未提供该模型 ID")
			}
			if providerMax != nil {
				outcome.ProviderContextMax = providerMax
			}
		}
	}

	// 2. A minimal chat completion proves the task protocol, authentication
	// when listing was unavailable, and model presence when unlisted. Tools are
	// probed first because assistant tasks depend on them; a server that
	// rejects tools is retried once without them and reported honestly.
	payloadWithTools, _ := json.Marshal(map[string]any{
		"model": modelID, "max_tokens": 1, "messages": []map[string]string{{"role": "user", "content": "ping"}},
		"tools": []map[string]any{{"type": "function", "function": map[string]any{
			"name": "ops_probe", "description": "connectivity probe", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}},
	})
	payloadPlain, _ := json.Marshal(map[string]any{
		"model": modelID, "max_tokens": 1, "messages": []map[string]string{{"role": "user", "content": "ping"}},
	})
	chatURL := strings.TrimSuffix(baseURL, "/") + "/chat/completions"
	supported := false
	for attempt := 0; attempt < chatAttemptBudget; attempt++ {
		payload := payloadWithTools
		if attempt > 0 {
			payload = payloadPlain
		}
		response, _, err = probeDo(ctx, client, http.MethodPost, chatURL, apiKey, payload)
		if err != nil {
			code := classifyTransport(err)
			outcome.check("task_protocol", "failed", "对话接口请求失败")
			outcome.fail(code, "对话接口请求失败")
			return outcome
		}
		switch {
		case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
			if !listed {
				outcome.check("authentication", "failed", fmt.Sprintf("对话接口返回 HTTP %d，鉴权未通过", response.StatusCode))
			}
			outcome.check("task_protocol", "failed", "鉴权未通过")
			outcome.fail("authentication_failed", "鉴权未通过")
			return outcome
		case isModelMissingStatus(response.StatusCode, attempt):
			if !presenceKnown {
				outcome.check("model_presence", "failed", "服务未提供该模型 ID")
			}
			outcome.check("task_protocol", "failed", "模型不可用")
			outcome.fail("model_missing", "服务未提供该模型 ID")
			return outcome
		case response.StatusCode >= 200 && response.StatusCode < 300:
			// Tools accepted directly means the assistant task protocol is
			// fully supported; a plain-only success stays honestly false.
			supported = attempt == 0
			if !listed {
				outcome.check("authentication", "passed", "")
			}
			if !presenceKnown {
				outcome.check("model_presence", "passed", "")
			}
			attempt = chatAttemptBudget // success ends the budget loop
		case attempt == chatAttemptBudget-1:
			if !listed {
				outcome.check("authentication", "unknown", fmt.Sprintf("对话接口返回 HTTP %d", response.StatusCode))
			}
			if !presenceKnown {
				outcome.check("model_presence", "unknown", "")
			}
			outcome.check("task_protocol", "failed", fmt.Sprintf("对话接口返回 HTTP %d", response.StatusCode))
			outcome.fail("protocol_unsupported", "对话接口不可用")
			return outcome
		}
	}
	protocolSupported := supported
	outcome.TaskProtocolSupported = &protocolSupported
	if supported {
		outcome.check("task_protocol", "passed", "对话与工具调用协议可用")
	}

	// 3. Context capability: a measured provider maximum is authoritative; a
	// manual value beyond it fails instead of overclaiming the real capability.
	switch {
	case outcome.ProviderContextMax != nil && requestedContext != nil && *requestedContext > *outcome.ProviderContextMax:
		detail := fmt.Sprintf("上下文长度超过该模型实际支持的 %d 词元", *outcome.ProviderContextMax)
		outcome.check("context_measurement", "failed", detail)
		outcome.fail("context_exceeded", detail)
	case outcome.ProviderContextMax != nil:
		outcome.check("context_measurement", "passed", fmt.Sprintf("服务报告上限 %d 词元", *outcome.ProviderContextMax))
	case requestedContext != nil:
		outcome.check("context_measurement", "unknown", "服务未报告上限，使用填写值")
	default:
		outcome.check("context_measurement", "unknown", "服务未报告上限，且未填写上下文长度")
	}

	for _, item := range outcome.Checks {
		if item.State == "failed" {
			outcome.State = "failed"
			return outcome
		}
	}
	outcome.State = "passed"
	return outcome
}

func isModelMissingStatus(status int, attempt int) bool {
	if status == http.StatusNotFound {
		return true
	}
	// Only treat a 400 as model-missing on the plain attempt: the tools probe
	// legitimately 400s on servers without tool support.
	return status == http.StatusBadRequest && attempt > 0
}

// scanModelEntry looks for the model and any provider-reported context limit.
// vLLM exposes max_model_len; other compatible servers expose context_length.
func scanModelEntry(entries []map[string]any, modelID string) (bool, *int) {
	found := false
	var measured *int
	for _, entry := range entries {
		id, _ := entry["id"].(string)
		if id != modelID {
			continue
		}
		found = true
		for _, field := range []string{"max_model_len", "context_length", "max_context_tokens"} {
			if value, ok := numericEntry(entry, field); ok && value >= 1024 && value <= 1000000 {
				measured = &value
			}
		}
	}
	return found, measured
}

func numericEntry(entry map[string]any, field string) (int, bool) {
	switch value := entry[field].(type) {
	case float64:
		return int(value), true
	case int:
		return value, true
	}
	return 0, false
}
