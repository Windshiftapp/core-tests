//go:build test

package handlers

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/jira"
	"windshift/internal/testutils"
)

type boardsUnavailableClient struct {
	jira.Client
	err error
}

func (c *boardsUnavailableClient) ListBoards(context.Context, string) (*jira.BoardListResult, error) {
	return nil, c.err
}

// TestImportJiraBoardsReportsMissingBoardsWithoutClaimingLostSprints pins the
// distinction between board views and sprint assignments: iteration discovery
// runs separately and can succeed, so a board-list failure must not report work
// items as missing iterations.
func TestImportJiraBoardsReportsMissingBoardsWithoutClaimingLostSprints(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "connection-boards-unavailable")
	insertJiraImportJob(t, tdb.Database, "job-boards-unavailable", "connection-boards-unavailable", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-sprint-secret", "", blobstore.Disabled())

	client := &boardsUnavailableClient{err: fmt.Errorf("%w: 401 scope does not match", jira.ErrInsufficientScope)}
	handler.importJiraBoards(context.Background(), "job-boards-unavailable", "APP", data.WorkspaceID, []string{"APP"}, nil, client, data.UserID)

	findings := handler.jiraImportFidelityFindings("job-boards-unavailable")
	for _, finding := range findings {
		if finding.Code != "jira_agile_boards_scope_missing" {
			continue
		}
		if strings.Contains(finding.Summary, "no iteration assignment") {
			t.Fatalf("finding summary = %q, must not claim lost sprint assignments", finding.Summary)
		}
		return
	}
	t.Fatalf("findings = %#v, want a jira_agile_boards_scope_missing finding", findings)
}
