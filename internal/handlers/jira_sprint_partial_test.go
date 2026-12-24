//go:build test

package handlers

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/jira"
	"windshift/internal/testutils"
)

type partialSprintClient struct {
	jira.Client
	boards  []jira.JiraBoard
	sprints map[int][]jira.JiraSprint
	fail    map[int]error
}

func (c *partialSprintClient) ListBoards(context.Context, string) (*jira.BoardListResult, error) {
	return &jira.BoardListResult{Values: c.boards}, nil
}

func (c *partialSprintClient) GetBoardSprints(_ context.Context, boardID int) (*jira.SprintListResult, error) {
	if err := c.fail[boardID]; err != nil {
		return nil, err
	}
	return &jira.SprintListResult{Values: c.sprints[boardID]}, nil
}

// TestEnsureJiraIterationsReportsPartialBoardFailureWithoutClaimingLostSprints
// covers a sprint visible on two boards: when one board's sprint read fails the
// shared sprint still imports from the readable board, so the fidelity report
// must warn about that board without claiming the item lost its iteration.
func TestEnsureJiraIterationsReportsPartialBoardFailureWithoutClaimingLostSprints(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-sprint-partial")
	insertJiraImportJob(t, tdb.Database, "job-sprint-partial", "connection-sprint-partial", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	sharedSprint := []jira.JiraSprint{{ID: 11, Name: "Shared sprint", State: "active", StartDate: "2026-01-01", EndDate: "2026-01-14"}}
	client := &partialSprintClient{
		boards:  []jira.JiraBoard{{ID: 7, Name: "Scrum A", Type: "scrum"}, {ID: 8, Name: "Scrum B", Type: "scrum"}},
		sprints: map[int][]jira.JiraSprint{7: sharedSprint, 8: sharedSprint},
		fail:    map[int]error{7: fmt.Errorf("%w: 403", jira.ErrForbidden)},
	}

	result, err := handler.ensureJiraIterations(context.Background(), "job-sprint-partial", data.WorkspaceID, "APP", client)
	if err != nil {
		t.Fatalf("ensureJiraIterations: %v", err)
	}
	if _, ok := result["11"]; !ok {
		t.Fatalf("sprint 11 was not mapped from the readable board: %#v", result)
	}

	var partialFound bool
	for _, finding := range handler.jiraImportFidelityFindings("job-sprint-partial") {
		switch finding.Code {
		case "jira_agile_sprint_unavailable", "jira_agile_scope_missing":
			t.Fatalf("partial board failure recorded as a total loss: %#v", finding)
		case "jira_agile_sprint_unavailable_partial":
			partialFound = true
			if strings.Contains(finding.Summary, "no iteration assignment") {
				t.Fatalf("partial finding claims lost iterations: %q", finding.Summary)
			}
		}
	}
	if !partialFound {
		t.Fatal("partial board failure finding missing")
	}
}

// TestEnsureJiraIterationsReportsTotalSprintLoss keeps the total-loss wording
// when no board's sprints can be read.
func TestEnsureJiraIterationsReportsTotalSprintLoss(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-sprint-total")
	insertJiraImportJob(t, tdb.Database, "job-sprint-total", "connection-sprint-total", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	scopeErr := fmt.Errorf("%w: 401 scope does not match", jira.ErrInsufficientScope)
	client := &partialSprintClient{
		boards: []jira.JiraBoard{{ID: 7, Name: "Scrum A", Type: "scrum"}},
		fail:   map[int]error{7: scopeErr},
	}

	if _, err := handler.ensureJiraIterations(context.Background(), "job-sprint-total", data.WorkspaceID, "APP", client); err != nil {
		t.Fatalf("ensureJiraIterations: %v", err)
	}

	for _, finding := range handler.jiraImportFidelityFindings("job-sprint-total") {
		if finding.Code != "jira_agile_scope_missing" {
			continue
		}
		if !strings.Contains(finding.Summary, "no iteration assignment") {
			t.Fatalf("total-loss finding = %q, want the lost-assignment explanation", finding.Summary)
		}
		return
	}
	t.Fatal("total sprint loss finding missing")
}

// TestEnsureJiraIterationsPartialFindingDoesNotClaimSkippedSprints covers a
// shared sprint without usable dates: the missing-dates finding reports it as
// skipped, so the partial board warning must not claim shared sprints were
// imported.
func TestEnsureJiraIterationsPartialFindingDoesNotClaimSkippedSprints(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-sprint-undated")
	insertJiraImportJob(t, tdb.Database, "job-sprint-undated", "connection-sprint-undated", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	undatedSprint := []jira.JiraSprint{{ID: 11, Name: "Undated sprint", State: "active"}}
	client := &partialSprintClient{
		boards:  []jira.JiraBoard{{ID: 7, Name: "Scrum A", Type: "scrum"}, {ID: 8, Name: "Scrum B", Type: "scrum"}},
		sprints: map[int][]jira.JiraSprint{7: undatedSprint, 8: undatedSprint},
		fail:    map[int]error{7: fmt.Errorf("%w: 403", jira.ErrForbidden)},
	}

	result, err := handler.ensureJiraIterations(context.Background(), "job-sprint-undated", data.WorkspaceID, "APP", client)
	if err != nil {
		t.Fatalf("ensureJiraIterations: %v", err)
	}
	if _, ok := result["11"]; ok {
		t.Fatalf("undated sprint should not map to an iteration: %#v", result)
	}

	var missingDates, partialFound bool
	for _, finding := range handler.jiraImportFidelityFindings("job-sprint-undated") {
		switch finding.Code {
		case "jira_sprint_missing_dates":
			missingDates = true
		case "jira_agile_sprint_unavailable_partial":
			partialFound = true
			if strings.Contains(finding.Summary, "were imported") {
				t.Fatalf("partial finding claims skipped sprints were imported: %q", finding.Summary)
			}
		}
	}
	if !missingDates {
		t.Fatal("missing-dates finding lost")
	}
	if !partialFound {
		t.Fatal("partial board failure finding missing")
	}
}

// TestEnsureJiraIterationsKeepsEachBoardsSprintFailure covers two boards failing
// differently: each diagnosis stays attached to its board, so reversing the
// board order produces the same findings.
func TestEnsureJiraIterationsKeepsEachBoardsSprintFailure(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-sprint-errors")
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	scopeErr := fmt.Errorf("%w: 401 scope does not match", jira.ErrInsufficientScope)
	timeoutErr := fmt.Errorf("jira board sprint read: context deadline exceeded")

	findingsFor := func(jobID string, boards []jira.JiraBoard) []string {
		insertJiraImportJob(t, tdb.Database, jobID, "connection-sprint-errors", "running", []string{"APP"})
		client := &partialSprintClient{
			boards: boards,
			fail:   map[int]error{7: timeoutErr, 8: scopeErr},
		}
		if _, err := handler.ensureJiraIterations(context.Background(), jobID, data.WorkspaceID, "APP", client); err != nil {
			t.Fatalf("ensureJiraIterations(%s): %v", jobID, err)
		}
		var findings []string
		for _, finding := range handler.jiraImportFidelityFindings(jobID) {
			if finding.Code == "jira_agile_scope_missing" || finding.Code == "jira_agile_sprint_unavailable" {
				findings = append(findings, finding.Code+": "+finding.Summary)
			}
		}
		sort.Strings(findings)
		return findings
	}

	forward := findingsFor("job-sprint-errors-forward", []jira.JiraBoard{
		{ID: 7, Name: "Scrum A", Type: "scrum"},
		{ID: 8, Name: "Scrum B", Type: "scrum"},
	})
	reversed := findingsFor("job-sprint-errors-reversed", []jira.JiraBoard{
		{ID: 8, Name: "Scrum B", Type: "scrum"},
		{ID: 7, Name: "Scrum A", Type: "scrum"},
	})
	if !reflect.DeepEqual(forward, reversed) {
		t.Fatalf("findings depend on board order:\nforward=%v\nreversed=%v", forward, reversed)
	}
	if len(forward) != 2 {
		t.Fatalf("findings = %v, want one per failed board", forward)
	}
}
