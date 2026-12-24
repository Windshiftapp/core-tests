//go:build test

package jira

import "testing"

func TestIssueURLRewriterPreservesMarkdownAndUnresolvedLinks(t *testing.T) {
	t.Parallel()
	const issue = "https://jira.example.org/tools/jira/browse/APP-7"
	const path = "/workspaces/2/items/34"
	const link = "[NEW-3](" + path + ")"
	r := NewIssueURLRewriter("https://jira.example.org/tools/jira/")
	resolve := func(key string) (ItemReference, bool) {
		return ItemReference{Key: "NEW-3", Path: path}, key == "APP-7"
	}
	for _, tc := range []struct{ input, want string }{
		{"See " + issue + "?focusedCommentId=42.", "See " + link + "."},
		{"[" + issue + "](" + issue + "#icft=APP-7)", link},
		{"[details](" + issue + ` "Title")`, "[details](" + path + ` "Title")`},
		{"<" + issue + ">", link},
		{"`" + issue + "` " + issue, "`" + issue + "` " + link},
		{"```\n" + issue + "\n```", "```\n" + issue + "\n```"},
		{issue + "9", issue + "9"},
		{"https://other.example.org/tools/jira/browse/APP-7", "https://other.example.org/tools/jira/browse/APP-7"},
		{"https://jira.example.org/browse/APP-7", "https://jira.example.org/browse/APP-7"},
	} {
		if got := r.Rewrite(tc.input, resolve); got != tc.want {
			t.Errorf("rewrite %q = %q, want %q", tc.input, got, tc.want)
		}
	}
}
