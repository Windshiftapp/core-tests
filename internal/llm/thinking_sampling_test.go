//go:build test

package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/utils"
)

// WI-1798: Anthropic rejects temperature/top_p alongside thinking. Fantasy
// clears them only on its explicit-budget thinking path; the effort path, and
// an operator thinking override forwarded via ExtraBody, leave them set. The
// adapter must drop sampling parameters whenever thinking is enabled.

func completeAnthropicCapturingBody(t *testing.T, model, providerConfig string, req CompletionRequest) map[string]json.RawMessage {
	t.Helper()
	var body map[string]json.RawMessage
	server := reasoningAnthropicServer(t, &body)
	defer server.Close()

	client := NewProviderClient(ConnectionConfig{
		ProviderType:   ProviderType("anthropic"),
		BaseURL:        server.URL,
		Model:          model,
		ProviderConfig: providerConfig,
		Timeout:        time.Second,
	})
	if _, err := client.Complete(context.Background(), req); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	return body
}

func anthropicRequestWithTemperature() CompletionRequest {
	return CompletionRequest{
		Messages:    []Message{{Role: "user", Content: "hello"}},
		Temperature: 0.2,
	}
}

func TestAnthropicConfiguredEffortDropsSamplingParameters(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	body := completeAnthropicCapturingBody(t, "claude-sonnet-4-6", `{"reasoning_level":"high","top_p":0.9}`, anthropicRequestWithTemperature())
	if _, ok := body["temperature"]; ok {
		t.Fatalf("temperature leaked alongside effort thinking: %s", mustMarshalJSON(t, body))
	}
	if _, ok := body["top_p"]; ok {
		t.Fatalf("top_p leaked alongside effort thinking: %s", mustMarshalJSON(t, body))
	}
	var outputConfig map[string]json.RawMessage
	if err := json.Unmarshal(body["output_config"], &outputConfig); err != nil {
		t.Fatalf("output_config missing: %v (body=%s)", err, mustMarshalJSON(t, body))
	}
	if got := string(outputConfig["effort"]); got != `"high"` {
		t.Fatalf("output_config.effort = %s, want \"high\"", got)
	}
}

func TestAnthropicCodingAgentEffortDropsSamplingParameters(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	req := anthropicRequestWithTemperature()
	req.CodingAgent = true
	body := completeAnthropicCapturingBody(t, "claude-sonnet-4-6", "", req)
	if _, ok := body["temperature"]; ok {
		t.Fatalf("temperature leaked alongside coding-agent effort: %s", mustMarshalJSON(t, body))
	}
}

func TestAnthropicThinkingOverrideDropsSamplingParameters(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	body := completeAnthropicCapturingBody(t, "claude-sonnet-4-6", `{"thinking":{"type":"enabled","budget_tokens":2048}}`, anthropicRequestWithTemperature())
	if _, ok := body["temperature"]; ok {
		t.Fatalf("temperature leaked alongside operator thinking: %s", mustMarshalJSON(t, body))
	}
	var thinking map[string]json.RawMessage
	if err := json.Unmarshal(body["thinking"], &thinking); err != nil {
		t.Fatalf("thinking missing: %v (body=%s)", err, mustMarshalJSON(t, body))
	}
	if got := string(thinking["budget_tokens"]); got != "2048" {
		t.Fatalf("thinking.budget_tokens = %s, want 2048", got)
	}
}

func TestAnthropicThinkingDisabledPreservesTemperature(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	body := completeAnthropicCapturingBody(t, "claude-sonnet-4-6", "", anthropicRequestWithTemperature())
	if got := string(body["temperature"]); got != "0.2" {
		t.Fatalf("temperature = %s, want 0.2 when thinking is disabled (body=%s)", got, mustMarshalJSON(t, body))
	}
}

func TestAnthropicDisabledThinkingOverridePreservesTemperature(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	body := completeAnthropicCapturingBody(t, "claude-sonnet-4-6", `{"thinking":{"type":"disabled"}}`, anthropicRequestWithTemperature())
	if got := string(body["temperature"]); got != "0.2" {
		t.Fatalf("temperature = %s, want 0.2 when the thinking override is disabled (body=%s)", got, mustMarshalJSON(t, body))
	}
}

type anthropicTestTransport func(*http.Request) (*http.Response, error)

func (f anthropicTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAnthropicMessagesSamplingFollowsEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, model string
		sendsSampling         bool
	}{
		{"official older Claude", "https://api.anthropic.com", "claude-sonnet-4-6", false},
		{"official newer Claude", "https://api.anthropic.com", "claude-sonnet-5-5", false},
		{"gateway", "https://gateway.example.test", "claude-sonnet-5-5", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]json.RawMessage
			var version string
			client := newFantasyClientWithHTTPClient(fantasyClientOptions{
				baseURL:        tc.endpoint,
				model:          tc.model,
				apiKey:         "test-key",
				protocol:       APIContractAnthropic,
				providerConfig: `{"top_p":0.9}`,
			}, &http.Client{Transport: anthropicTestTransport(func(req *http.Request) (*http.Response, error) {
				version = req.Header.Get("anthropic-version")
				rec := httptest.NewRecorder()
				reasoningAnthropicHandler(t, &body).ServeHTTP(rec, req)
				return rec.Result(), nil
			})})
			if _, err := client.Complete(context.Background(), anthropicRequestWithTemperature()); err != nil {
				t.Fatalf("Complete() error = %v", err)
			}
			if version != "2023-06-01" {
				t.Errorf("Messages anthropic-version = %q, want the pinned SDK's version 2023-06-01", version)
			}
			for _, key := range []string{"temperature", "top_p"} {
				if _, ok := body[key]; ok != tc.sendsSampling {
					t.Errorf("%s presence = %t, want %t: %s", key, ok, tc.sendsSampling, mustMarshalJSON(t, body))
				}
			}
			if got := string(body["max_tokens"]); got != "4096" {
				t.Errorf("max_tokens = %s, want 4096 without configured thinking", got)
			}
		})
	}
}

func TestAnthropicThinkingHonorsExplicitOutputBudgets(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	const cfg = `{"thinking":{"type":"adaptive"},"max_output_tokens":8000}`
	req := anthropicRequestWithTemperature()
	body := completeAnthropicCapturingBody(t, "claude-opus-5", cfg, req)
	if got := string(body["max_tokens"]); got != "8000" {
		t.Errorf("max_tokens = %s, want connection default of 8000", got)
	}
	req.MaxTokens = 6000
	body = completeAnthropicCapturingBody(t, "claude-opus-5", cfg, req)
	if got := string(body["max_tokens"]); got != "6000" {
		t.Errorf("max_tokens = %s, want explicit request budget of 6000", got)
	}
}

func TestAnthropicThinkingWithoutOutputBudgetUsesConservativeFallback(t *testing.T) {
	LoadDefaultProviders()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(true) })

	body := completeAnthropicCapturingBody(t, "claude-3-5-haiku-20241022", `{"reasoning_level":"high"}`, anthropicRequestWithTemperature())
	if got := string(body["max_tokens"]); got != "4096" {
		t.Errorf("max_tokens = %s, want the conservative fallback of 4096", got)
	}
}

func TestOfficialAnthropicHonorsConnectionOutputBudgetWithoutConfiguredThinking(t *testing.T) {
	for _, tc := range []struct {
		name, config, want string
		requestBudget      int
	}{
		{name: "connection cap", config: `{"max_output_tokens":1000}`, want: "1000"},
		{name: "explicit request budget", config: `{"max_output_tokens":1000}`, requestBudget: 600, want: "600"},
		{name: "fallback", want: "4096"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]json.RawMessage
			client := newFantasyClientWithHTTPClient(fantasyClientOptions{
				baseURL:        "https://api.anthropic.com",
				model:          "claude-opus-5-5",
				apiKey:         "test-key",
				protocol:       APIContractAnthropic,
				providerConfig: tc.config,
			}, &http.Client{Transport: anthropicTestTransport(func(req *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				reasoningAnthropicHandler(t, &body).ServeHTTP(rec, req)
				return rec.Result(), nil
			})})
			req := anthropicRequestWithTemperature()
			req.MaxTokens = tc.requestBudget
			if _, err := client.Complete(context.Background(), req); err != nil {
				t.Fatalf("Complete() error = %v", err)
			}
			if got := string(body["max_tokens"]); got != tc.want {
				t.Errorf("max_tokens = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestAnthropicStructuredThinkingStreamsWithConnectionBudget(t *testing.T) {
	var body map[string]json.RawMessage
	client := newFantasyClientWithHTTPClient(fantasyClientOptions{
		baseURL:        "https://api.anthropic.com",
		model:          "claude-opus-5-5",
		apiKey:         "test-key",
		protocol:       APIContractAnthropic,
		providerConfig: `{"thinking":{"type":"adaptive"},"max_output_tokens":32000}`,
	}, &http.Client{Transport: anthropicTestTransport(func(req *http.Request) (*http.Response, error) {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []struct{ name, data string }{
			{"message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":12,"output_tokens":0}}}`},
			{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"find_similar","input":{}}}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"summary\":"}}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"No matches\"}"}}`},
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`},
			{"message_stop", `{"type":"message_stop"}`},
		} {
			_, _ = rec.WriteString("event: " + event.name + "\ndata: " + event.data + "\n\n")
		}
		return rec.Result(), nil
	})})

	req := anthropicRequestWithTemperature()
	req.Messages = append([]Message{{Role: "system", Content: "Find similar work items."}}, req.Messages...)
	req.StructuredOutput = &StructuredOutputConfig{
		SchemaName: "find_similar",
		Schema:     json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"]}`),
	}
	reply, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if len(reply.Choices) != 1 || reply.Choices[0].Message.Content != `{"summary":"No matches"}` || len(reply.Choices[0].Message.ToolCalls) != 0 {
		t.Fatalf("expected JSON content without a tool call, got %+v", reply.Choices)
	}
	if reply.Usage.PromptTokens != 12 || reply.Usage.CompletionTokens != 5 {
		t.Errorf("usage = %+v", reply.Usage)
	}
	if string(body["max_tokens"]) != "32000" || string(body["stream"]) != "true" {
		t.Errorf("expected the full budget on a streaming request: %s", mustMarshalJSON(t, body))
	}
	var choice struct{ Type string }
	if err := json.Unmarshal(body["tool_choice"], &choice); err != nil || choice.Type != "auto" {
		t.Errorf("thinking request should not force a tool call: %s", body["tool_choice"])
	}
	var system []struct{ Text string }
	if err := json.Unmarshal(body["system"], &system); err != nil || len(system) != 2 ||
		system[0].Text != "Return the structured result by calling the find_similar tool." ||
		system[1].Text != "Find similar work items." {
		t.Errorf("expected the tool instruction and original system prompt: %s", body["system"])
	}
}
