//go:build test

package handlers

import "testing"

// A search where every configured source failed must be surfaced as an error,
// while a source that succeeded with no matches is a real empty result and one
// failed source among several still yields partial results (WI-2341).
func TestKnowledgeBaseSearchFailedDistinguishesFailureFromNoMatches(t *testing.T) {
	cases := []struct {
		name        string
		configured  int
		failed      int
		wantFailure bool
	}{
		{name: "no sources configured", configured: 0, failed: 0, wantFailure: false},
		{name: "sole source succeeded with no matches", configured: 1, failed: 0, wantFailure: false},
		{name: "sole source failed", configured: 1, failed: 1, wantFailure: true},
		{name: "one of two sources failed keeps partial results", configured: 2, failed: 1, wantFailure: false},
		{name: "all sources failed", configured: 2, failed: 2, wantFailure: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := knowledgeBaseSearchFailed(tc.configured, tc.failed); got != tc.wantFailure {
				t.Fatalf("knowledgeBaseSearchFailed(%d, %d) = %v, want %v", tc.configured, tc.failed, got, tc.wantFailure)
			}
		})
	}
}
