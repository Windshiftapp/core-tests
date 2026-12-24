//go:build test

package llm

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
)

func TestCollectFantasyStreamRetainsReasoningOnlyWhenRequested(t *testing.T) {
	metadata := fantasy.ProviderMetadata{
		anthropic.Name: &anthropic.ReasoningOptionMetadata{Signature: "continuation-signature"},
	}
	usage := fantasy.Usage{InputTokens: 7, OutputTokens: 11}
	parts := []fantasy.StreamPart{
		{Type: fantasy.StreamPartTypeReasoningStart, ID: "0", Delta: "think"},
		{Type: fantasy.StreamPartTypeReasoningDelta, ID: "0", Delta: "ing"},
		{Type: fantasy.StreamPartTypeReasoningEnd, ID: "0", ProviderMetadata: metadata},
		{Type: fantasy.StreamPartTypeReasoningStart, ID: "1"},
		{Type: fantasy.StreamPartTypeReasoningEnd, ID: "1", ProviderMetadata: metadata},
		{Type: fantasy.StreamPartTypeTextStart, ID: "2", Delta: "final "},
		{Type: fantasy.StreamPartTypeTextDelta, ID: "2", Delta: "answer"},
		{Type: fantasy.StreamPartTypeTextEnd, ID: "2"},
		{Type: fantasy.StreamPartTypeFinish, Usage: usage, FinishReason: fantasy.FinishReasonStop},
	}
	stream := func(yield func(fantasy.StreamPart) bool) {
		for _, part := range parts {
			if !yield(part) {
				return
			}
		}
	}
	for _, tc := range []struct {
		name      string
		reasoning bool
		want      fantasy.ResponseContent
	}{
		{"chat", true, fantasy.ResponseContent{
			fantasy.ReasoningContent{Text: "thinking", ProviderMetadata: metadata},
			fantasy.ReasoningContent{ProviderMetadata: metadata},
			fantasy.TextContent{Text: "final answer"},
		}},
		{"structured", false, fantasy.ResponseContent{fantasy.TextContent{Text: "final answer"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := collectFantasyStream(stream, tc.reasoning)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Content, tc.want) || !reflect.DeepEqual(got.Usage, usage) || got.FinishReason != fantasy.FinishReasonStop {
				t.Fatalf("response = %+v, want content=%+v usage=%+v stop", got, tc.want, usage)
			}
		})
	}
}

func BenchmarkCollectFantasyStreamReasoning(b *testing.B) {
	delta := fantasy.StreamPart{Type: fantasy.StreamPartTypeReasoningDelta, ID: "0", Delta: strings.Repeat("a", 32)}
	stream := func(yield func(fantasy.StreamPart) bool) {
		if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeReasoningStart, ID: "0"}) {
			return
		}
		for range 4096 {
			if !yield(delta) {
				return
			}
		}
		yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeReasoningEnd, ID: "0"})
	}
	b.Run("retained", func(b *testing.B) {
		for b.Loop() {
			if _, err := collectFantasyStream(stream, true); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("discarded", func(b *testing.B) {
		for b.Loop() {
			if _, err := collectFantasyStream(stream, false); err != nil {
				b.Fatal(err)
			}
		}
	})
}
