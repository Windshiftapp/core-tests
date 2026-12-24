//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

func TestAssetSetCapabilitiesPreserveDirectRolePrecedence(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	_ = tdb.SeedTestData(t)

	insertID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	userID := insertID(`INSERT INTO users (email, username, first_name, last_name)
		VALUES ('capability-batch@example.com', 'capability-batch', 'Capability', 'Batch') RETURNING id`)
	setID := insertID(`INSERT INTO asset_management_sets (name) VALUES ('Capability set') RETURNING id`)
	groupID := insertID(`INSERT INTO groups (name, is_active) VALUES ('Capability admins', TRUE) RETURNING id`)
	if _, err := db.ExecWrite(`INSERT INTO group_members (group_id, user_id) VALUES (?, ?)`, groupID, userID); err != nil {
		t.Fatal(err)
	}
	var viewerID, adminID int
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Viewer'`).Scan(&viewerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Administrator'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO group_asset_set_roles (set_id, group_id, role_id) VALUES (?, ?, ?)`, setID, groupID, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO user_asset_set_roles (user_id, set_id, role_id) VALUES (?, ?, ?)`, userID, setID, viewerID); err != nil {
		t.Fatal(err)
	}

	permissions, err := NewPermissionService(db, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	app := NewAssetApplicationService(db, permissions, nil, nil)

	hasSets, manages, err := app.AssetSetCapabilities(userID)
	if err != nil {
		t.Fatalf("AssetSetCapabilities: %v", err)
	}
	if !hasSets || manages {
		t.Fatalf("capabilities = has:%v manages:%v, want true/false (direct Viewer overrides group Administrator)", hasSets, manages)
	}

	if _, err := db.ExecWrite(`UPDATE user_asset_set_roles SET role_id = ? WHERE user_id = ? AND set_id = ?`, adminID, userID, setID); err != nil {
		t.Fatal(err)
	}
	hasSets, manages, err = app.AssetSetCapabilities(userID)
	if err != nil {
		t.Fatalf("AssetSetCapabilities after promote: %v", err)
	}
	if !hasSets || !manages {
		t.Fatalf("capabilities = has:%v manages:%v, want true/true", hasSets, manages)
	}

	outsiderID := insertID(`INSERT INTO users (email, username, first_name, last_name)
		VALUES ('capability-outsider@example.com', 'capability-outsider', 'Outsider', 'User') RETURNING id`)
	hasSets, manages, err = app.AssetSetCapabilities(outsiderID)
	if err != nil {
		t.Fatalf("AssetSetCapabilities(outsider): %v", err)
	}
	if hasSets || manages {
		t.Fatalf("outsider capabilities = has:%v manages:%v, want false/false", hasSets, manages)
	}
}
