//go:build test

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestCompleteRejectsInvalidStructuredOutputAcrossProtocols(t *testing.T) {
	for _, protocol := range []string{APIContractAnthropic, APIContractChatCompletions, APIContractResponses} {
		for _, tc := range []struct{ name, content string }{
			{"plain text", "ok"},
			{"missing required field", "{}"},
		} {
			t.Run(protocol+"/"+tc.name, func(t *testing.T) {
				client := structuredResponseClient(protocol, tc.content, false)
				reply, err := client.Complete(context.Background(), structuredCompletionRequest())
				if !errors.Is(err, ErrInvalidStructuredOutput) || reply != nil {
					t.Fatalf("Complete() = %+v, %v; want a structured output error", reply, err)
				}
			})
		}
	}
}

func TestCompleteRejectsAnthropicStructuredToolInputMissingRequiredField(t *testing.T) {
	client := structuredResponseClient(APIContractAnthropic, "{}", true)
	reply, err := client.Complete(context.Background(), structuredCompletionRequest())
	if !errors.Is(err, ErrInvalidStructuredOutput) || reply != nil {
		t.Fatalf("Complete() = %+v, %v; want a structured output error", reply, err)
	}
}

func TestCompleteReturnsValidStructuredOutputAcrossProtocols(t *testing.T) {
	for _, protocol := range []string{APIContractAnthropic, APIContractChatCompletions, APIContractResponses} {
		t.Run(protocol, func(t *testing.T) {
			const content = `{"summary":"No similar items."}`
			client := structuredResponseClient(protocol, content, protocol == APIContractAnthropic)
			reply, err := client.Complete(context.Background(), structuredCompletionRequest())
			if err != nil || len(reply.Choices) != 1 || reply.Choices[0].Message.Content != content {
				t.Fatalf("Complete() = %+v, %v; want one choice with %s", reply, err, content)
			}
		})
	}
}

func TestCompleteValidatesFinalResponsesWhenToolsAreOffered(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		tool, invalid bool
	}{
		{name: "missing required field", content: "{}", invalid: true},
		{name: "valid final answer", content: `{"summary":"No matches"}`},
		{name: "intermediate tool call", tool: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := structuredCompletionRequest()
			req.Tools = []ToolDefinition{{Type: "function", Function: FunctionDef{
				Name: "lookup_item", Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
			}}}
			client := structuredResponseClient(APIContractResponses, tc.content, tc.tool)
			reply, err := client.Complete(context.Background(), req)
			if tc.invalid {
				if !errors.Is(err, ErrInvalidStructuredOutput) || reply != nil {
					t.Fatalf("Complete() = %+v, %v; want invalid structured output", reply, err)
				}
				return
			}
			if err != nil || reply == nil || len(reply.Choices) != 1 {
				t.Fatalf("Complete() = %+v, %v; want one choice", reply, err)
			}
			choice := reply.Choices[0]
			if tc.tool {
				if len(choice.Message.ToolCalls) != 1 || choice.Message.ToolCalls[0].Function.Name != "lookup_item" || choice.FinishReason != "tool_calls" {
					t.Fatalf("intermediate tool call not preserved: %+v", choice)
				}
			} else if choice.Message.Content != tc.content || len(choice.Message.ToolCalls) != 0 {
				t.Fatalf("final result was not preserved: %+v", choice)
			}
		})
	}
}

func TestStructuredValidationOnlyResolvesBundledReferences(t *testing.T) {
	internal := []byte(`{"$defs":{"result":{"type":"string"}},"$ref":"#/$defs/result"}`)
	if err := validateStructuredJSON(internal, []byte(`"ok"`)); err != nil {
		t.Fatalf("internal reference rejected: %v", err)
	}
	path := filepath.Join(t.TempDir(), "external.json")
	if err := os.WriteFile(path, []byte(`{"type":"string"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	location := (&url.URL{Scheme: "file", Path: path}).String()
	schema := []byte(fmt.Sprintf(`{"$ref":%q}`, location))
	if err := validateStructuredJSON(schema, []byte(`"ok"`)); err == nil {
		t.Fatal("external schema reference resolved")
	}
}

func structuredCompletionRequest() CompletionRequest {
	return CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Find similar items."}},
		StructuredOutput: &StructuredOutputConfig{
			SchemaName: "find_similar",
			Strict:     true,
			Schema:     json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"],"additionalProperties":false}`),
		},
	}
}

func structuredResponseClient(protocol, content string, tool bool) *fantasyClient {
	return newFantasyClientWithHTTPClient(fantasyClientOptions{
		baseURL:  "https://provider.example.test",
		model:    "test-model",
		apiKey:   "test-key",
		protocol: protocol,
	}, &http.Client{Transport: anthropicTestTransport(func(_ *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		switch protocol {
		case APIContractAnthropic:
			rec.Header().Set("Content-Type", "text/event-stream")
			writeEvent := func(name, data string) {
				_, _ = fmt.Fprintf(rec, "event: %s\ndata: %s\n\n", name, data)
			}
			writeEvent("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"test-model","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`)
			stop := "end_turn"
			if tool {
				stop = "tool_use"
				writeEvent("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"find_similar","input":{}}}`)
				writeEvent("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":%q}}`, content))
			} else {
				writeEvent("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
				writeEvent("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%q}}`, content))
			}
			writeEvent("content_block_stop", `{"type":"content_block_stop","index":0}`)
			writeEvent("message_delta", fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":2}}`, stop))
			writeEvent("message_stop", `{"type":"message_stop"}`)
		case APIContractChatCompletions:
			rec.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(rec, `{"id":"chatcmpl_1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, content)
		case APIContractResponses:
			rec.Header().Set("Content-Type", "application/json")
			if tool {
				_, _ = rec.WriteString(`{"id":"resp_1","object":"response","status":"completed","output":[{"id":"fc_1","type":"function_call","call_id":"call_1","name":"lookup_item","arguments":"{}"}]}`)
				break
			}
			_, _ = fmt.Fprintf(rec, `{"id":"resp_1","object":"response","status":"completed","output":[{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]}`, content)
		}
		return rec.Result(), nil
	})})
}
