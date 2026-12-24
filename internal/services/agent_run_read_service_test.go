//go:build test

package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestAgentRunReadServiceListForItemEnforcesVisibility(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Agent item",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemID := int(itemID64)
	runs := repository.NewAgentRunRepository(db)
	runID, err := runs.Insert(context.Background(), &models.AgentRun{WorkspaceID: data.WorkspaceID, ItemID: &itemID})
	if err != nil {
		t.Fatalf("insert run: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO users (id, email, username, first_name, last_name, password_hash, is_active)
		VALUES (2, 'outsider@example.test', 'outsider', 'Out', 'Sider', '', TRUE)
	`); err != nil {
		t.Fatalf("insert outsider: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_by)
		SELECT ?, ?, id, ? FROM workspace_roles WHERE name = 'Viewer'
	`, data.UserID, data.WorkspaceID, data.UserID); err != nil {
		t.Fatalf("restrict workspace viewer access: %v", err)
	}

	permissions, err := NewPermissionService(db, PermissionCacheConfig{TTL: time.Minute, MaxCacheSize: 32})
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	service := NewAgentRunReadService(repository.NewItemRepository(db), runs, permissions)

	got, err := service.ListForItem(context.Background(), data.UserID, itemID, 50, 0)
	if err != nil {
		t.Fatalf("visible list: %v", err)
	}
	if len(got) != 1 || got[0].ID != runID {
		t.Fatalf("visible runs = %+v, want run %d", got, runID)
	}

	_, err = service.ListForItem(context.Background(), 2, itemID, 50, 0)
	if !errors.Is(err, ErrAgentRunItemNotVisible) {
		t.Fatalf("outsider error = %v, want ErrAgentRunItemNotVisible", err)
	}
	_, err = service.ListForItem(context.Background(), data.UserID, 999999, 50, 0)
	if !errors.Is(err, ErrAgentRunItemNotVisible) {
		t.Fatalf("missing item error = %v, want ErrAgentRunItemNotVisible", err)
	}
}

// TestAgentRunReadServiceCancelE2BPersistsRequest pins the e2b cancel contract:
// a running pool run has no runner id, so the API must persist the cancellation
// request for the in-process controller instead of force-canceling the row and
// leaving the sandbox running.
func TestAgentRunReadServiceCancelE2BPersistsRequest(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "e2b item",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemID := int(itemID64)

	poolID, err := repository.NewActionRepository(db).CreateCapability(&models.ActionCapability{
		Name:                   "e2b-local",
		CapabilityType:         models.CapabilityRunnerPool,
		Config:                 `{"driver":"e2b"}`,
		IsEnabled:              true,
		AppliesToAllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}

	runs := repository.NewAgentRunRepository(db)
	runID, err := runs.Insert(context.Background(), &models.AgentRun{
		WorkspaceID:  data.WorkspaceID,
		ItemID:       &itemID,
		TargetPoolID: &poolID,
	})
	if err != nil {
		t.Fatalf("insert run: %v", err)
	}
	// The e2b claim marks the run running with runner_id NULL.
	if _, err := db.Exec(`UPDATE agent_runs SET status = 'running', runner_id = NULL, started_at = CURRENT_TIMESTAMP WHERE id = ?`, runID); err != nil {
		t.Fatalf("mark running: %v", err)
	}

	permissions, err := NewPermissionService(db, PermissionCacheConfig{TTL: time.Minute, MaxCacheSize: 32})
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	service := NewAgentRunReadService(repository.NewItemRepository(db), runs, permissions)

	result, err := service.Cancel(context.Background(), data.UserID, runID, false)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !result.Canceled || !result.Remote {
		t.Fatalf("result = %+v, want Canceled and Remote", result)
	}

	var requested bool
	if err := db.QueryRow(`SELECT cancel_requested_at IS NOT NULL FROM agent_runs WHERE id = ?`, runID).Scan(&requested); err != nil {
		t.Fatalf("read cancel_requested_at: %v", err)
	}
	if !requested {
		t.Fatal("cancel_requested_at not persisted; the e2b controller would never see the cancel")
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM agent_runs WHERE id = ?`, runID).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != models.AgentRunStatusRunning {
		t.Fatalf("status = %q, want %q; the controller, not the API, finalizes an e2b cancel", status, models.AgentRunStatusRunning)
	}
}
