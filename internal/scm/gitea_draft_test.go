//go:build test

package scm

import "testing"

// Gitea exposes a `draft` flag on pull requests. Treating a draft as ready
// would fire a review on a PR the author has not opened for review.
func TestGiteaPullRequestDraftState(t *testing.T) {
	draft := giteaPullRequest{Number: 7, Title: "draft", State: "open", Draft: true}
	if pr := draft.toPullRequest(); !pr.IsDraft {
		t.Fatal("draft Gitea PR decoded as ready")
	}
	ready := giteaPullRequest{Number: 7, Title: "ready", State: "open", Draft: false}
	if pr := ready.toPullRequest(); pr.IsDraft {
		t.Fatal("ready Gitea PR decoded as draft")
	}
}
