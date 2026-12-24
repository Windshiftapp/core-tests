package handlers

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"windshift/internal/jira"
)

type projectCountScopeClient struct {
	jira.Client
	err error
}

func (c *projectCountScopeClient) GetIssueCount(context.Context, string, bool) (int, error) {
	return 0, c.err
}

// TestFetchProjectCountsSurfacesScopeMismatch covers the project-count wizard
// path: a token whose scopes do not match must fail the request instead of
// returning HTTP 200 with silently missing counts.
func TestFetchProjectCountsSurfacesScopeMismatch(t *testing.T) {
	t.Parallel()

	scopeErr := fmt.Errorf("%w (jira said: Unauthorized; scope does not match)", jira.ErrInsufficientScope)
	_, upstreamErr := fetchProjectCounts(context.Background(), &projectCountScopeClient{err: scopeErr}, []string{"APP"}, false)
	if !errors.Is(upstreamErr, jira.ErrInsufficientScope) {
		t.Fatalf("upstream error = %v, want ErrInsufficientScope", upstreamErr)
	}
	if !isJiraUpstreamError(upstreamErr) {
		t.Fatal("scope mismatch is not classified as an upstream error")
	}
}
