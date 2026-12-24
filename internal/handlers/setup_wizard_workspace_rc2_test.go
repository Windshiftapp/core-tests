//go:build test

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

type setupWorkspaceCreatorFake struct {
	db database.Database
}

func (f setupWorkspaceCreatorFake) Create(ctx context.Context, _ services.AuditActor, params services.CreateWorkspaceParams) (*models.Workspace, error) {
	var workspace *models.Workspace
	err := database.WithTx(f.db, func(tx database.Tx) error {
		var id int
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, ?, true) RETURNING id
		`, params.Name, params.Key, params.Description).Scan(&id); err != nil {
			if database.IsUniqueConstraintError(err) {
				return repository.ErrDuplicateEntry
			}
			return err
		}
		if params.AfterCreateTx != nil {
			if err := params.AfterCreateTx(ctx, tx, id); err != nil {
				return err
			}
		}
		workspace = &models.Workspace{ID: id, Name: params.Name, Key: params.Key}
		return nil
	})
	return workspace, err
}

func setupWorkspaceRequestWithUser(t *testing.T, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/setup-wizard/workspace", strings.NewReader(body))
	return req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 1, Username: "admin"}))
}

func TestCreateSetupWizardWorkspaceIsIdempotentAcrossRequests(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	handler := NewSetupHandler(tdb.Database, nil, nil, nil)
	handler.SetWorkspaceCreator(setupWorkspaceCreatorFake{db: tdb.Database})
	body := `{"name":"Platform","key":"PLAT","description":""}`

	first := httptest.NewRecorder()
	handler.CreateSetupWizardWorkspace(first, setupWorkspaceRequestWithUser(t, body))
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, body = %s", first.Code, first.Body.String())
	}
	var firstBody map[string]any
	if err := json.NewDecoder(first.Body).Decode(&firstBody); err != nil {
		t.Fatalf("decode first response: %v", err)
	}
	firstID, ok := firstBody["id"].(float64)
	if !ok || firstID <= 0 {
		t.Fatalf("first response id = %v", firstBody["id"])
	}

	second := httptest.NewRecorder()
	handler.CreateSetupWizardWorkspace(second, setupWorkspaceRequestWithUser(t, body))
	if second.Code != http.StatusOK {
		t.Fatalf("retry status = %d, body = %s", second.Code, second.Body.String())
	}
	var secondBody map[string]any
	if err := json.NewDecoder(second.Body).Decode(&secondBody); err != nil {
		t.Fatalf("decode retry response: %v", err)
	}
	if secondBody["id"] != firstID {
		t.Fatalf("retry id = %v, want %v", secondBody["id"], firstID)
	}

	var workspaces int
	if err := tdb.QueryRow("SELECT COUNT(*) FROM workspaces WHERE key = 'PLAT'").Scan(&workspaces); err != nil {
		t.Fatalf("count workspaces: %v", err)
	}
	if workspaces != 1 {
		t.Fatalf("workspaces with key PLAT = %d, want 1", workspaces)
	}
}

func TestCreateSetupWizardWorkspaceRejectsUnrelatedDuplicateKey(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	if _, err := tdb.Exec(
		"INSERT INTO workspaces (name, key, description, active) VALUES ('Someone else', 'PLAT', '', true)",
	); err != nil {
		t.Fatalf("seed unrelated workspace: %v", err)
	}
	handler := NewSetupHandler(tdb.Database, nil, nil, nil)
	handler.SetWorkspaceCreator(setupWorkspaceCreatorFake{db: tdb.Database})

	recorder := httptest.NewRecorder()
	handler.CreateSetupWizardWorkspace(recorder, setupWorkspaceRequestWithUser(t, `{"name":"Platform","key":"PLAT"}`))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
	if id, err := handler.setupWorkspaceID(); err != nil || id != 0 {
		t.Fatalf("wizard adopted unrelated workspace id=%d err=%v", id, err)
	}
}

func TestSetupWorkspaceMarkerClaimIsConditional(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	if _, err := tdb.Exec(`
		INSERT INTO system_settings (key, value, value_type, description, category)
		VALUES ('setup_workspace_id', '42', 'string', '', 'setup')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`); err != nil {
		t.Fatalf("seed marker: %v", err)
	}
	err := database.WithTx(tdb.Database, func(tx database.Tx) error {
		return repository.NewSystemSettingRepository(tdb.Database).ClaimSetupWorkspaceTx(t.Context(), tx, 99)
	})
	if !errors.Is(err, repository.ErrSetupWorkspaceClaimed) {
		t.Fatalf("claim error = %v, want ErrSetupWorkspaceClaimed", err)
	}
	var value string
	if err := tdb.QueryRow("SELECT value FROM system_settings WHERE key = 'setup_workspace_id'").Scan(&value); err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if value != "42" {
		t.Fatalf("marker = %q after losing claim, want 42", value)
	}
}

type setupWorkspaceClaimLoser struct {
	db database.Database
}

func (f setupWorkspaceClaimLoser) Create(context.Context, services.AuditActor, services.CreateWorkspaceParams) (*models.Workspace, error) {
	if _, err := f.db.ExecWrite(`
		INSERT INTO system_settings (key, value, value_type, description, category)
		VALUES ('setup_workspace_id', '99', 'string', '', 'setup')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`); err != nil {
		return nil, err
	}
	return nil, repository.ErrSetupWorkspaceClaimed
}

func TestCreateSetupWizardWorkspaceReturnsWinnerAfterLosingClaim(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspaces (id, name, key, description, active)
		VALUES (99, 'Winner', 'WIN', '', true)`)

	handler := NewSetupHandler(tdb.Database, nil, nil, nil)
	handler.SetWorkspaceCreator(setupWorkspaceClaimLoser{db: tdb.Database})
	recorder := httptest.NewRecorder()
	handler.CreateSetupWizardWorkspace(recorder, setupWorkspaceRequestWithUser(t, `{"name":"Loser","key":"LOS"}`))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(recorder.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["id"] != float64(99) {
		t.Fatalf("returned id = %v, want the winning workspace 99", body["id"])
	}
	var losers int
	if err := tdb.QueryRow("SELECT COUNT(*) FROM workspaces WHERE key = 'LOS'").Scan(&losers); err != nil {
		t.Fatalf("count loser workspaces: %v", err)
	}
	if losers != 0 {
		t.Fatalf("losing workspace committed: %d", losers)
	}
}

func TestSetupWorkspaceIDRejectsMalformedMarker(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	if _, err := tdb.Exec(`
		INSERT INTO system_settings (key, value, value_type, description, category)
		VALUES ('setup_workspace_id', 'not-a-number', 'string', '', 'setup')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`); err != nil {
		t.Fatalf("seed malformed marker: %v", err)
	}
	handler := NewSetupHandler(tdb.Database, nil, nil, nil)
	if _, err := handler.setupWorkspaceID(); err == nil {
		t.Fatal("malformed non-empty marker was treated as unset")
	}
}
