//go:build test

package repository

import (
	"reflect"
	"testing"

	"windshift/internal/testutils"
)

func TestGetUserSetRolesDefaultsNullableRoleFields(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	repo := NewAssetRepository(db)

	userID := testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('null-role@example.com', 'null-role', 'Null', 'Role')
	`)
	setID := testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Null role set')`)
	roleID := testutils.InsertID(t, db, `
		INSERT INTO asset_roles (name, description, is_system, display_order)
		VALUES ('Nullable role', NULL, NULL, NULL)
	`)
	if _, err := db.ExecWrite(`
		INSERT INTO user_asset_set_roles (user_id, set_id, role_id) VALUES (?, ?, ?)
	`, userID, setID, roleID); err != nil {
		t.Fatalf("assign role: %v", err)
	}

	roles, err := repo.GetUserSetRoles(userID, []int{setID})
	if err != nil {
		t.Fatalf("GetUserSetRoles: %v", err)
	}
	role := roles[setID]
	if role == nil || role.Name != "Nullable role" || role.Description != "" || role.IsSystem || role.DisplayOrder != 0 {
		t.Fatalf("role = %#v, want Nullable role with default fields", role)
	}
	single, err := repo.GetUserSetRole(userID, setID)
	if err != nil || !reflect.DeepEqual(single, role) {
		t.Fatalf("single role = %#v, %v, want %#v", single, err, role)
	}
}

func TestGetUserSetRolesHandlesUnboundedSetList(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	repo := NewAssetRepository(db)

	userID := testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('bulk-sets@example.com', 'bulk-sets', 'Bulk', 'Sets')
	`)
	setID := testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Everyone visible set')`)
	var viewerID int
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Viewer'`).Scan(&viewerID); err != nil {
		t.Fatalf("load Viewer role: %v", err)
	}
	if _, err := db.ExecWrite(`
		INSERT INTO asset_set_everyone_roles (set_id, role_id) VALUES (?, ?)
	`, setID, viewerID); err != nil {
		t.Fatalf("assign everyone role: %v", err)
	}

	total := 33_000
	if testutils.IsPostgres() {
		total = 66_000
	}
	setIDs := make([]int, 0, total+1)
	for i := 0; i < total; i++ {
		setIDs = append(setIDs, 1_000_000+i)
	}
	setIDs = append(setIDs, setID)

	roles, err := repo.GetUserSetRoles(userID, setIDs)
	if err != nil {
		t.Fatalf("GetUserSetRoles with %d ids: %v", len(setIDs), err)
	}
	role := roles[setID]
	if role == nil || role.Name != "Viewer" {
		t.Fatalf("role for %d = %#v, want Viewer", setID, role)
	}
}
