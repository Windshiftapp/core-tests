//go:build test

package scm

import "testing"

func TestSanitizeLinkURLRemovesCredentials(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "ordinary URL is unchanged",
			raw:  "https://github.com/org/repo/pull/42",
			want: "https://github.com/org/repo/pull/42",
		},
		{
			name: "query string is dropped",
			raw:  "https://github.com/org/repo/pull/42?tab=files&diff=split",
			want: "https://github.com/org/repo/pull/42",
		},
		{
			name: "user and password are dropped",
			raw:  "https://user:ghp_secret@github.com/org/repo.git",
			want: "https://github.com/org/repo.git",
		},
		{
			name: "token userinfo is dropped",
			raw:  "https://ghp_secret@gitlab.com/org/repo",
			want: "https://gitlab.com/org/repo",
		},
		{
			name: "provider-specific and signed query parameters are dropped",
			raw:  "https://gitlab.com/org/repo?private_token=abc&tab=files&X-Amz-Signature=def",
			want: "https://gitlab.com/org/repo",
		},
		{
			name: "case insensitive credential names are dropped",
			raw:  "https://example.test/repo?API_KEY=abc&Page=2",
			want: "https://example.test/repo",
		},
		{
			name: "fragment is dropped",
			raw:  "https://example.test/repo#access_token=abc",
			want: "https://example.test/repo",
		},
		{
			name: "non-HTTP scheme is omitted",
			raw:  "javascript:alert(1)",
			want: "",
		},
		{
			name: "relative URL is omitted",
			raw:  "/org/repo/pull/42",
			want: "",
		},
		{
			name: "malformed URL is omitted",
			raw:  "https://example.test/%zz",
			want: "",
		},
		{
			name: "blank value stays blank",
			raw:  "   ",
			want: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SanitizeLinkURL(test.raw); got != test.want {
				t.Fatalf("SanitizeLinkURL(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}
