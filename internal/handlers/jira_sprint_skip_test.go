//go:build test

package handlers

import (
	"context"
	"strings"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/jira"
	"windshift/internal/testutils"
)

type fakeJiraSprintClient struct {
	jira.Client
	boards  []jira.JiraBoard
	sprints map[int][]jira.JiraSprint
}

func (f *fakeJiraSprintClient) ListBoards(context.Context, string) (*jira.BoardListResult, error) {
	return &jira.BoardListResult{Values: f.boards}, nil
}

func (f *fakeJiraSprintClient) GetBoardSprints(_ context.Context, boardID int) (*jira.SprintListResult, error) {
	return &jira.SprintListResult{Values: f.sprints[boardID]}, nil
}

// WI-2200: a sprint skipped for missing dates must be reported in import
// results, not only logged, while dated sprints still import.
func TestEnsureJiraIterationsReportsSkippedSprint(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-sprint-skip")
	insertJiraImportJob(t, tdb.Database, "job-sprint-skip", "connection-sprint-skip", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	client := &fakeJiraSprintClient{
		boards: []jira.JiraBoard{{ID: 7, Name: "Scrum", Type: "scrum"}},
		sprints: map[int][]jira.JiraSprint{
			7: {
				{ID: 11, Name: "Undated sprint", State: "active"},
				{ID: 12, Name: "Dated sprint", State: "active", StartDate: "2026-01-01", EndDate: "2026-01-14"},
			},
		},
	}

	result, err := handler.ensureJiraIterations(context.Background(), "job-sprint-skip", data.WorkspaceID, "APP", client)
	if err != nil {
		t.Fatalf("ensureJiraIterations: %v", err)
	}
	if _, ok := result["12"]; !ok {
		t.Fatalf("dated sprint was not imported: %#v", result)
	}
	if _, ok := result["11"]; ok {
		t.Fatalf("undated sprint should not map to an iteration: %#v", result)
	}

	findings := handler.jiraImportFidelityFindings("job-sprint-skip")
	for _, finding := range findings {
		if finding.Code != "jira_sprint_missing_dates" {
			continue
		}
		if !strings.Contains(finding.Summary, "Undated sprint") || !strings.Contains(finding.Summary, "11") {
			t.Fatalf("finding summary = %q, want sprint name and ID", finding.Summary)
		}
		return
	}
	t.Fatalf("findings = %#v, want a jira_sprint_missing_dates finding", findings)
}
