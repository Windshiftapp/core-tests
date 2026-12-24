//go:build test

package handlers

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"windshift/internal/jira"
)

type fakeWorklogClient struct {
	jira.Client
	page     *jira.JiraWorklogContainer
	requests []int
}

func (c *fakeWorklogClient) GetIssueWorklogs(_ context.Context, _ string, startAt, _ int) (*jira.JiraWorklogContainer, error) {
	c.requests = append(c.requests, startAt)
	return c.page, nil
}

func worklogRange(first, last int) []jira.JiraWorklog {
	worklogs := make([]jira.JiraWorklog, 0, last-first+1)
	for id := first; id <= last; id++ {
		worklogs = append(worklogs, jira.JiraWorklog{ID: fmt.Sprintf("%d", id)})
	}
	return worklogs
}

// TestCompleteIssueWorklogsDeduplicatesCompleteDataCenterList is the WI-2072
// regression: Data Center returns the complete worklog list regardless of
// startAt, so merging must not duplicate the rows already embedded on the
// issue.
func TestCompleteIssueWorklogsDeduplicatesCompleteDataCenterList(t *testing.T) {
	t.Parallel()

	embedded := worklogRange(1, 20)
	complete := worklogRange(1, 30)
	client := &fakeWorklogClient{page: &jira.JiraWorklogContainer{
		Worklogs: complete, StartAt: 0, MaxResults: len(complete), Total: len(complete),
	}}
	issue := &jira.JiraIssue{
		Key: "DC-1",
		Fields: jira.JiraIssueFields{
			Worklog: &jira.JiraWorklogContainer{Worklogs: embedded, MaxResults: 20, Total: 30},
		},
	}

	if err := (&JiraImportHandler{}).completeIssueWorklogs(t.Context(), issue, client); err != nil {
		t.Fatalf("completeIssueWorklogs: %v", err)
	}
	if !slices.Equal(client.requests, []int{0}) {
		t.Fatalf("worklog requests = %v, want only offset 0", client.requests)
	}

	got := issue.Fields.Worklog.Worklogs
	if len(got) != 30 {
		t.Fatalf("worklog count = %d, want 30 unique rows", len(got))
	}
	seen := make(map[string]bool, len(got))
	for _, worklog := range got {
		if seen[worklog.ID] {
			t.Fatalf("duplicate worklog id %q in %#v", worklog.ID, got)
		}
		seen[worklog.ID] = true
	}
	for id := 1; id <= 30; id++ {
		if !seen[fmt.Sprintf("%d", id)] {
			t.Fatalf("worklog id %d missing from merged result", id)
		}
	}
}

func TestCompleteIssueWorklogsLoadsCloudPagesFromZeroWhenNewestRowsAreEmbedded(t *testing.T) {
	t.Parallel()

	var requests []int
	client := &fakeJiraSubresourceClient{getWorklogs: func(startAt int) (*jira.JiraWorklogContainer, error) {
		requests = append(requests, startAt)
		if len(requests) > 2 || startAt < 0 || startAt >= 50 {
			t.Fatalf("unexpected worklog requests: %v", requests)
		}
		return &jira.JiraWorklogContainer{
			Worklogs: worklogRange(startAt+1, min(startAt+30, 50)), StartAt: startAt, MaxResults: 30, Total: 50,
		}, nil
	}}
	issue := &jira.JiraIssue{
		Key: "CLOUD-1",
		Fields: jira.JiraIssueFields{
			Worklog: &jira.JiraWorklogContainer{Worklogs: worklogRange(31, 50), MaxResults: 20, Total: 50},
		},
	}

	if err := (&JiraImportHandler{}).completeIssueWorklogs(t.Context(), issue, client); err != nil {
		t.Fatalf("completeIssueWorklogs: %v", err)
	}
	if !slices.Equal(requests, []int{0, 30}) {
		t.Fatalf("worklog requests = %v, want offsets 0 and 30", requests)
	}
	if got := len(issue.Fields.Worklog.Worklogs); got != 50 {
		t.Fatalf("worklog count = %d, want 50", got)
	}
	for i, row := range issue.Fields.Worklog.Worklogs {
		if row.ID != fmt.Sprint(i+1) {
			t.Fatalf("worklog at index %d = %q, want ID %d", i, row.ID, i+1)
		}
	}
}

func TestMergeJiraRowsPreservesFirstWorklogOccurrence(t *testing.T) {
	t.Parallel()

	existing := []jira.JiraWorklog{{ID: "1", TimeSpentSeconds: 60}, {ID: "2", TimeSpentSeconds: 120}}
	incoming := []jira.JiraWorklog{{ID: "2", TimeSpentSeconds: 999}, {ID: "3", TimeSpentSeconds: 30}}
	merged := mergeJiraRows(existing, incoming, func(row jira.JiraWorklog) string { return row.ID })

	if len(merged) != 3 {
		t.Fatalf("merged count = %d, want 3", len(merged))
	}
	if merged[1].TimeSpentSeconds != 120 {
		t.Fatalf("duplicate worklog replaced the first occurrence: %#v", merged)
	}
	if merged[2].ID != "3" {
		t.Fatalf("merged = %#v, want id 3 appended", merged)
	}
}
