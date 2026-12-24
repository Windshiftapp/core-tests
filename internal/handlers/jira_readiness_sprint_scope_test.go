//go:build test

package handlers

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"windshift/internal/jira"
)

// readinessSprintScopeClient lists boards but can reject sprint reads per
// board, the shape a scoped token or a board-specific permission failure
// produces.
type readinessSprintScopeClient struct {
	readinessPageFailingClient
	boards         []jira.JiraBoard
	boardErr       error
	sprints        map[int][]jira.JiraSprint
	sprintErrors   map[int]error
	samples        []readinessSprintSample
	probedBoardIDs []int
}

// readinessSprintSample is one sampled issue's sprint reference, in the system
// sprint field or in the mapped sprint custom field.
type readinessSprintSample struct {
	system any
	custom any
}

const readinessSprintCustomFieldID = "customfield_10020"

func (c *readinessSprintScopeClient) ListBoards(context.Context, string) (*jira.BoardListResult, error) {
	if c.boardErr != nil {
		return nil, c.boardErr
	}
	return &jira.BoardListResult{Values: c.boards}, nil
}

func (c *readinessSprintScopeClient) GetBoardSprints(_ context.Context, boardID int) (*jira.SprintListResult, error) {
	c.probedBoardIDs = append(c.probedBoardIDs, boardID)
	if err := c.sprintErrors[boardID]; err != nil {
		return nil, err
	}
	return &jira.SprintListResult{Values: c.sprints[boardID]}, nil
}

func (c *readinessSprintScopeClient) GetProjectFields(context.Context, []string) ([]jira.JiraCustomField, error) {
	return []jira.JiraCustomField{{
		ID:   readinessSprintCustomFieldID,
		Name: "Sprint",
		Schema: &jira.JiraFieldSchema{
			Type:   "array",
			Items:  "string",
			Custom: "com.pyxis.greenhopper.jira:gh-sprint",
		},
	}}, nil
}

func (c *readinessSprintScopeClient) SearchIssuesJQL(context.Context, jira.JQLSearchRequest) (*jira.JQLSearchResponse, error) {
	issues := make([]jira.JiraIssue, 0, len(c.samples))
	for i, sample := range c.samples {
		issue := jira.JiraIssue{Key: fmt.Sprintf("CT-%d", i+1)}
		issue.Fields.Sprint = sample.system
		if sample.custom != nil {
			issue.Fields.CustomFields = map[string]any{readinessSprintCustomFieldID: sample.custom}
		}
		issues = append(issues, issue)
	}
	return &jira.JQLSearchResponse{Issues: issues}, nil
}

// TestReadinessChecksSprintAccessPerBoard covers a token that can list boards
// but not read their sprints: readiness must probe every Scrum board, block
// only when no board's sprints can be read, never report partial access as
// clean, and count only sprints the importer can turn into iterations.
func TestReadinessChecksSprintAccessPerBoard(t *testing.T) {
	t.Parallel()

	scopeErr := fmt.Errorf("%w: 401 scope does not match", jira.ErrInsufficientScope)
	boardOneErr := fmt.Errorf("jira rejected board 2 sprint read: 403")
	datedSprint9 := []jira.JiraSprint{{ID: 9, Name: "Sprint 9", State: "active", StartDate: "2026-01-01", EndDate: "2026-01-14"}}
	undatedSprint12 := []jira.JiraSprint{{ID: 12, Name: "Future sprint", State: "future"}}

	tests := []struct {
		name               string
		boards             []jira.JiraBoard
		boardErr           error
		sprints            map[int][]jira.JiraSprint
		sprintErrors       map[int]error
		samples            []readinessSprintSample
		wantProbedBoards   []int
		wantClean          int
		wantLossy          int
		wantLossyUsage     int
		wantBlocked        int
		wantReasonContains string
	}{
		{
			name:             "all Scrum boards readable",
			boards:           scrumBoards(2, 3),
			wantProbedBoards: []int{2, 3},
			wantClean:        1,
		},
		{
			name:             "one unreadable board keeps the readable board clean",
			boards:           scrumBoards(2, 3),
			sprintErrors:     map[int]error{2: boardOneErr},
			wantProbedBoards: []int{2, 3},
			wantLossy:        1,
		},
		{
			name:             "board order does not change a board-specific failure",
			boards:           scrumBoards(3, 2),
			sprintErrors:     map[int]error{2: boardOneErr},
			wantProbedBoards: []int{3, 2},
			wantLossy:        1,
		},
		{
			name:             "partial access weights sampled assignments that may be lost",
			boards:           scrumBoards(2, 3),
			sprintErrors:     map[int]error{3: boardOneErr},
			samples:          systemSprintSamples("9", 3),
			wantProbedBoards: []int{2, 3},
			wantLossy:        1,
			wantLossyUsage:   3,
		},
		{
			name:             "partial access ignores assignments a readable board covers",
			boards:           scrumBoards(2, 3),
			sprints:          map[int][]jira.JiraSprint{2: datedSprint9},
			sprintErrors:     map[int]error{3: boardOneErr},
			samples:          systemSprintSamples("9", 3),
			wantProbedBoards: []int{2, 3},
			wantLossy:        1,
			wantLossyUsage:   0,
		},
		{
			name:             "custom-field sprint references count toward partial coverage",
			boards:           scrumBoards(2, 3),
			sprints:          map[int][]jira.JiraSprint{2: datedSprint9},
			sprintErrors:     map[int]error{3: boardOneErr},
			samples:          customSprintSamples("9", 3),
			wantProbedBoards: []int{2, 3},
			wantLossy:        1,
			wantLossyUsage:   0,
		},
		{
			name:             "undated sprints do not count as clean coverage",
			boards:           scrumBoards(2, 3),
			sprints:          map[int][]jira.JiraSprint{2: undatedSprint12},
			samples:          systemSprintSamples("12", 3),
			wantProbedBoards: []int{2, 3},
			wantLossy:        1,
			wantLossyUsage:   3,
		},
		{
			name:               "board listing failure blocks without a second sprint loss",
			boardErr:           fmt.Errorf("jira board list: 403"),
			samples:            systemSprintSamples("9", 3),
			wantBlocked:        1,
			wantReasonContains: "boards and sprints could not be read",
		},
		{
			name:           "kanban-only listing reports one lossy assignment finding",
			boards:         []jira.JiraBoard{{ID: 1, Name: "Kanban", Type: "kanban"}},
			samples:        systemSprintSamples("9", 3),
			wantLossy:      1,
			wantLossyUsage: 3,
		},
		{
			name:               "scope failure on every Scrum board blocks",
			boards:             scrumBoards(2, 3),
			sprintErrors:       map[int]error{2: scopeErr, 3: scopeErr},
			wantProbedBoards:   []int{2, 3},
			wantBlocked:        1,
			wantReasonContains: "scopes do not match",
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			client := &readinessSprintScopeClient{
				boards:       test.boards,
				boardErr:     test.boardErr,
				sprints:      test.sprints,
				sprintErrors: test.sprintErrors,
				samples:      test.samples,
			}
			report := (&JiraImportHandler{}).analyzeReadiness(context.Background(), client, JiraReadinessRequest{
				ProjectKeys: []string{"CT"},
				SampleSize:  200,
			})

			if !reflect.DeepEqual(client.probedBoardIDs, test.wantProbedBoards) {
				t.Fatalf("probed boards = %v, want %v", client.probedBoardIDs, test.wantProbedBoards)
			}
			if len(report.Projects) != 1 {
				t.Fatalf("projects = %d, want 1", len(report.Projects))
			}

			counts := map[jira.Severity]int{}
			var blockedReason string
			lossyUsage := 0
			for _, finding := range report.Projects[0].Findings {
				if finding.Category != "iteration" {
					continue
				}
				counts[finding.Severity]++
				switch finding.Severity {
				case jira.SeverityBlocked:
					blockedReason = finding.Reason
				case jira.SeverityLossy:
					lossyUsage = finding.UsageCount
				}
			}
			if counts[jira.SeverityClean] != test.wantClean {
				t.Fatalf("clean iteration findings = %d, want %d (%#v)", counts[jira.SeverityClean], test.wantClean, report.Projects[0].Findings)
			}
			if counts[jira.SeverityLossy] != test.wantLossy {
				t.Fatalf("lossy iteration findings = %d, want %d (%#v)", counts[jira.SeverityLossy], test.wantLossy, report.Projects[0].Findings)
			}
			if lossyUsage != test.wantLossyUsage {
				t.Fatalf("lossy finding usage = %d, want %d", lossyUsage, test.wantLossyUsage)
			}
			if counts[jira.SeverityBlocked] != test.wantBlocked {
				t.Fatalf("blocked iteration findings = %d, want %d (%#v)", counts[jira.SeverityBlocked], test.wantBlocked, report.Projects[0].Findings)
			}
			if test.wantReasonContains != "" && !strings.Contains(blockedReason, test.wantReasonContains) {
				t.Fatalf("blocked iteration reason = %q, want %q", blockedReason, test.wantReasonContains)
			}
		})
	}
}

func scrumBoards(ids ...int) []jira.JiraBoard {
	boards := make([]jira.JiraBoard, 0, len(ids))
	for _, id := range ids {
		boards = append(boards, jira.JiraBoard{ID: id, Name: fmt.Sprintf("Scrum %d", id), Type: "scrum"})
	}
	return boards
}

func systemSprintSamples(sprintID string, count int) []readinessSprintSample {
	samples := make([]readinessSprintSample, 0, count)
	for i := 0; i < count; i++ {
		samples = append(samples, readinessSprintSample{system: []any{map[string]any{"id": sprintID}}})
	}
	return samples
}

func customSprintSamples(sprintID string, count int) []readinessSprintSample {
	samples := make([]readinessSprintSample, 0, count)
	for i := 0; i < count; i++ {
		samples = append(samples, readinessSprintSample{custom: []any{map[string]any{"id": sprintID}}})
	}
	return samples
}
