//go:build test

package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"charm.land/fantasy"
)

func TestRunAgentSkipsToolsOnAbnormalFinish(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		finish fantasy.FinishReason
		want   StopReason
	}{
		{fantasy.FinishReasonLength, StopReasonMaxTokens},
		{fantasy.FinishReasonContentFilter, StopReasonContentFilter},
		{fantasy.FinishReasonError, StopReasonEmpty},
		{fantasy.FinishReasonUnknown, StopReasonEmpty},
	} {
		t.Run(string(tc.finish), func(t *testing.T) {
			resp, err := fromFantasyResponse(&fantasy.Response{
				FinishReason: tc.finish,
				Content: fantasy.ResponseContent{
					fantasy.ToolCallContent{ToolCallID: "call_1", ToolName: "get_item", Input: `{"item_id":`},
				},
				Usage: fantasy.Usage{InputTokens: 7, OutputTokens: 3},
			})
			if err != nil {
				t.Fatal(err)
			}
			client := &scriptedClient{responses: []*CompletionResponse{resp}}
			result, err := RunAgent(t.Context(), client, AgentConfig{Tools: getItemTool()}, "read", func(context.Context, string, string) (string, error) {
				t.Fatal("executed an incomplete tool call")
				return "", nil
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if result.StopReason != tc.want || len(result.ToolCalls) != 0 || len(client.requests) != 1 || result.Usage.TotalTokens != 10 {
				t.Fatalf("result = %+v, requests = %d; want %s after one billed request without tools", result, len(client.requests), tc.want)
			}
		})
	}
}

func TestRunAgentCancellationStopsToolBatchAndNextRequest(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resp := readCallResponse("call_1")
	resp.Choices[0].Message.ToolCalls = append(resp.Choices[0].Message.ToolCalls, ToolCall{
		ID: "call_2", Type: "function", Function: FunctionCall{Name: "get_item", Arguments: `{"item_id":2}`},
	})
	client := &scriptedClient{responses: []*CompletionResponse{resp}}
	executions := 0
	_, err := RunAgent(ctx, client, AgentConfig{Tools: getItemTool()}, "read", func(context.Context, string, string) (string, error) {
		executions++
		cancel()
		return "", ctx.Err()
	}, nil)
	if !errors.Is(err, context.Canceled) || executions != 1 || len(client.requests) != 1 {
		t.Fatalf("err = %v, executions = %d, requests = %d; want cancellation after one tool and one request", err, executions, len(client.requests))
	}
}

func TestRunAgentReportsToolFailureAndAccumulatesProviderCost(t *testing.T) {
	t.Parallel()
	requests := 0
	client := newFantasyClientWithHTTPClient(fantasyClientOptions{
		baseURL:  "https://provider.example.test",
		model:    "test-model",
		apiKey:   "test-key",
		protocol: APIContractChatCompletions,
	}, &http.Client{Transport: anthropicTestTransport(func(*http.Request) (*http.Response, error) {
		requests++
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		if requests == 1 {
			_, _ = rec.WriteString(`{
				"choices":[{"message":{"role":"assistant","tool_calls":[
					{"id":"call_1","type":"function","function":{"name":"get_item","arguments":"{}"}}
				]},"finish_reason":"tool_calls"}],
				"usage":{"prompt_tokens":7,"completion_tokens":3,"cost":0.125}
			}`)
		} else {
			_, _ = rec.WriteString(`{
				"choices":[{"message":{"role":"assistant","content":"Unavailable"},"finish_reason":"stop"}],
				"usage":{"prompt_tokens":9,"completion_tokens":2,"cost":0.25}
			}`)
		}
		return rec.Result(), nil
	})})
	result, err := RunAgent(t.Context(), client, AgentConfig{Tools: getItemTool()}, "read", func(context.Context, string, string) (string, error) {
		return "", errors.New("lookup failed")
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer != "Unavailable" || result.StopReason != StopReasonDone || len(result.ToolCalls) != 1 || result.ToolCalls[0].Result != `{"error": "lookup failed"}` {
		t.Fatalf("expected recovery after one failed tool, got %+v", result)
	}
	if requests != 2 || result.Calls != 2 || result.Usage.TotalTokens != 21 || result.Usage.ProviderCostUSD == nil || *result.Usage.ProviderCostUSD != 0.375 {
		t.Fatalf("expected 2 calls, 21 tokens and $0.375, got %+v", result)
	}
}
