//go:build test

package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestPersonalWorkspaceCreationUsesOwnedConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	guard := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase()}
	handler := newWorkspaceHandlerForSettings(t, tdb)
	handler.db = guard
	handler.repo = repository.NewWorkspaceRepository(guard)
	request := testutils.CreateJSONRequest(t, http.MethodPost, "/api/workspaces/personal", nil)
	response := testutils.ExecuteAuthenticatedRequest(t, handler.GetOrCreatePersonalWorkspace, request, nil)
	response.AssertStatusCode(http.StatusCreated)
	var workspace models.Workspace
	response.AssertJSONResponse(&workspace)
	if !workspace.IsPersonal || workspace.OwnerID == nil || *workspace.OwnerID != 1 {
		t.Fatalf("workspace=%+v", workspace)
	}
	if rejected := guard.Rejected.Load(); rejected != 0 {
		t.Fatalf("personal workspace creation attempted %d nested pool acquisitions", rejected)
	}
	if testutils.IsPostgres() {
		var exists bool
		if err := guard.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_class WHERE relname = ? AND relkind = 'S')`, fmt.Sprintf("workspace_%d_item_seq", workspace.ID)).Scan(&exists); err != nil || !exists {
			t.Fatalf("item sequence exists=%v error=%v", exists, err)
		}
	}
}
