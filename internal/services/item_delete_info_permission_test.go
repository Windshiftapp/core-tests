//go:build test

package services

import (
	"errors"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestDeleteInfoRequiresDeleteNotEdit(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	permissions, err := NewPermissionService(db, config)
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	application := NewItemApplicationService(
		db,
		permissions,
		NewItemCreationService(db, permissions),
		NewItemUpdateApplicationService(db, permissions),
		NewItemDeletionApplicationService(db, permissions),
	)

	itemID := createKeyNumberItem(t, db, seed.WorkspaceID, "Delete-info permission item", nil)

	insertUserWithRole := func(name string, permissionsEnabled bool, keys ...string) int {
		t.Helper()
		userID := testutils.InsertID(t, db, `
			INSERT INTO users (email, username, first_name, last_name, is_active)
			VALUES (?, ?, ?, 'User', true)
		`, name+"@example.test", name, name)
		roleID := testutils.InsertID(t, db, `
			INSERT INTO workspace_roles (name, permissions_enabled) VALUES (?, ?)
		`, "role-"+name, permissionsEnabled)
		for _, key := range keys {
			if _, err := db.Exec(`
				INSERT INTO role_permissions (role_id, permission_id)
				SELECT ?, id FROM permissions WHERE permission_key = ?
			`, roleID, key); err != nil {
				t.Fatalf("grant %s on %s: %v", key, name, err)
			}
		}
		if _, err := db.Exec(`
			INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
			VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		`, userID, seed.WorkspaceID, roleID); err != nil {
			t.Fatalf("assign role to %s: %v", name, err)
		}
		return userID
	}

	deleteOnlyID := insertUserWithRole(
		"delete_only",
		true,
		models.PermissionItemView,
		models.PermissionItemDelete,
	)
	info, err := application.DeleteInfo(deleteOnlyID, itemID)
	if err != nil {
		t.Fatalf("delete-only caller DeleteInfo: %v", err)
	}
	if info.WorkspaceID != seed.WorkspaceID || info.Title != "Delete-info permission item" {
		t.Fatalf("DeleteInfo = %+v", info)
	}

	viewOnlyID := insertUserWithRole("view_only_delete_info", true, models.PermissionItemView)
	if _, err := application.DeleteInfo(viewOnlyID, itemID); !errors.Is(err, ErrItemForbidden) {
		t.Fatalf("view-only caller DeleteInfo error = %v, want ErrItemForbidden", err)
	}
}
