//go:build test

package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/testutils"
)

// TestUpdateSetupWizardStateDoesNotWriteClientWorkspaceID keeps the marker
// authoritative: only the setup workspace creation operation may claim it.
func TestUpdateSetupWizardStateDoesNotWriteClientWorkspaceID(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	handler := NewSetupHandler(tdb.Database, nil, nil, nil)
	body := `{"next_step":"workspace","repository_ids":["42"],"workspace_id":17}`
	req := httptest.NewRequest(http.MethodPost, "/admin/setup-wizard", strings.NewReader(body))
	recorder := httptest.NewRecorder()

	handler.UpdateSetupWizardState(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("update status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if id, err := handler.setupWorkspaceID(); err != nil || id != 0 {
		t.Fatalf("client-supplied workspace id changed the marker: id=%d err=%v", id, err)
	}
}
