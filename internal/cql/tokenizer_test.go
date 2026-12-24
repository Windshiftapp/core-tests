//go:build test

package cql

import (
	"slices"
	"testing"
)

func TestTokenizerUnicodeQuotedValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input string
		kind  TokenType
		value string
	}{
		{`"신규 온보딩"`, STRING, "신규 온보딩"},
		{`'l\'été 東京 🚀'`, STRING, "l'été 東京 🚀"},
		{`"مرحبا \"Привіт\""`, STRING, `مرحبا "Привіт"`},
		{"`담당 팀`", IDENTIFIER, "담당 팀"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := NewTokenizer(tc.input).Tokenize()
			if err != nil {
				t.Fatal(err)
			}
			want := []Token{{Type: tc.kind, Value: tc.value}, {Type: EOF, Pos: len(tc.input)}}
			if !slices.Equal(got, want) {
				t.Fatalf("tokens = %#v, want %#v", got, want)
			}
		})
	}
}

func TestTokenizerUnicodeBytePositions(t *testing.T) {
	t.Parallel()
	const query = "이름\u3000!= 'Zoë' AND id >= -2"
	got, err := NewTokenizer(query).Tokenize()
	if err != nil {
		t.Fatal(err)
	}
	want := []Token{
		{Type: IDENTIFIER, Value: "이름", Pos: 0},
		{Type: NotEquals, Value: "!=", Pos: 9},
		{Type: STRING, Value: "Zoë", Pos: 12},
		{Type: AND, Value: "AND", Pos: 19},
		{Type: IDENTIFIER, Value: "id", Pos: 23},
		{Type: GreaterEqual, Value: ">=", Pos: 26},
		{Type: NUMBER, Value: "-2", Pos: 29},
		{Type: EOF, Pos: len(query)},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tokens = %#v, want %#v", got, want)
	}
}

func TestTokenizerUnicodeKeywordBoundaries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		first      TokenType
		identifier string
	}{
		{IS, "NOT東京"},
		{NOT, "IN서울"},
	} {
		query := tc.first.String() + "\u00a0" + tc.identifier
		t.Run(query, func(t *testing.T) {
			got, err := NewTokenizer(query).Tokenize()
			if err != nil {
				t.Fatal(err)
			}
			want := []Token{
				{Type: tc.first, Value: tc.first.String()},
				{Type: IDENTIFIER, Value: tc.identifier, Pos: len(query) - len(tc.identifier)},
				{Type: EOF, Pos: len(query)},
			}
			if !slices.Equal(got, want) {
				t.Fatalf("tokens = %#v, want %#v", got, want)
			}
		})
	}
}
