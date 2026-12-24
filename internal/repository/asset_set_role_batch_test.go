//go:build test

package repository

import (
	"fmt"
	"testing"

	"windshift/internal/testutils"
)

func TestGetUserSetRolesBulkPrecedence(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	repo := NewAssetRepository(db)

	insertID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	userID := insertID(`INSERT INTO users (email, username, first_name, last_name)
		VALUES ('bulk-role@example.com', 'bulk-role', 'Bulk', 'Role') RETURNING id`)
	setIDs := make([]int, 4)
	for i := range setIDs {
		setIDs[i] = insertID(`INSERT INTO asset_management_sets (name) VALUES (?) RETURNING id`, fmt.Sprintf("Bulk set %d", i))
	}
	var viewerID, editorID, adminID int
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Viewer'`).Scan(&viewerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Editor'`).Scan(&editorID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Administrator'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}

	groupViewer := insertID(`INSERT INTO groups (name, is_active) VALUES ('Bulk viewers', TRUE) RETURNING id`)
	groupEditor := insertID(`INSERT INTO groups (name, is_active) VALUES ('Bulk editors', TRUE) RETURNING id`)
	groupInactive := insertID(`INSERT INTO groups (name, is_active) VALUES ('Bulk inactive', FALSE) RETURNING id`)
	for _, groupID := range []int{groupViewer, groupEditor, groupInactive} {
		if _, err := db.ExecWrite(`INSERT INTO group_members (group_id, user_id) VALUES (?, ?)`, groupID, userID); err != nil {
			t.Fatal(err)
		}
	}

	// Set 0: direct Viewer overrides an active group Administrator.
	if _, err := db.ExecWrite(`INSERT INTO user_asset_set_roles (user_id, set_id, role_id) VALUES (?, ?, ?)`, userID, setIDs[0], viewerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO group_asset_set_roles (set_id, group_id, role_id) VALUES (?, ?, ?)`, setIDs[0], groupEditor, adminID); err != nil {
		t.Fatal(err)
	}
	// Set 1: highest display_order active group wins over another group and everyone.
	unrankedID := insertID(`INSERT INTO asset_roles (name, display_order) VALUES ('Unranked', NULL) RETURNING id`)
	if _, err := db.ExecWrite(`INSERT INTO group_asset_set_roles (set_id, group_id, role_id) VALUES (?, ?, ?), (?, ?, ?)`, setIDs[1], groupViewer, unrankedID, setIDs[1], groupEditor, editorID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO asset_set_everyone_roles (set_id, role_id) VALUES (?, ?)`, setIDs[1], viewerID); err != nil {
		t.Fatal(err)
	}
	// Set 2: inactive group grants nothing; everyone fallback applies.
	if _, err := db.ExecWrite(`INSERT INTO group_asset_set_roles (set_id, group_id, role_id) VALUES (?, ?, ?)`, setIDs[2], groupInactive, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO asset_set_everyone_roles (set_id, role_id) VALUES (?, ?)`, setIDs[2], viewerID); err != nil {
		t.Fatal(err)
	}
	// Set 3 has no role at all.

	roles, err := repo.GetUserSetRoles(userID, setIDs)
	if err != nil {
		t.Fatalf("GetUserSetRoles: %v", err)
	}
	assertRole := func(setIndex int, want string) {
		t.Helper()
		role := roles[setIDs[setIndex]]
		if want == "" {
			if role != nil {
				t.Fatalf("set %d role = %q, want none", setIndex, role.Name)
			}
			return
		}
		if role == nil || role.Name != want {
			t.Fatalf("set %d role = %#v, want %q", setIndex, role, want)
		}
	}
	assertRole(0, "Viewer")
	assertRole(1, "Editor")
	assertRole(2, "Viewer")
	assertRole(3, "")
	single, err := repo.GetUserSetRole(userID, setIDs[1])
	if err != nil || single == nil || single.ID != editorID {
		t.Fatalf("single group role = %#v, %v, want Editor", single, err)
	}
}
