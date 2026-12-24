//go:build test

package services

import (
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestReplyMailboxFallbackWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	portal := testutils.InsertID(t, db, `INSERT INTO channels (name, type, direction, status, config) VALUES ('Portal', 'portal', 'inbound', 'enabled', '{}')`)
	for _, mailbox := range []struct{ name, status, config string }{
		{"Disabled", "disabled", `{"imap_username":"disabled@example.test"}`},
		{"Empty", "enabled", `{}`},
		{"Reply mailbox", "enabled", `{"imap_username":"reply@example.test"}`},
	} {
		id := testutils.InsertID(t, db, `INSERT INTO channels (name, type, direction, status, config) VALUES (?, 'email', 'inbound', ?, ?)`, mailbox.name, mailbox.status, mailbox.config)
		if _, err := db.ExecWrite(`INSERT INTO intakes (mailbox_id, portal_channel_id) VALUES (?, ?)`, id, portal); err != nil {
			t.Fatal(err)
		}
	}
	service := NewEmailReplyService(db, nil)
	address, name := service.resolveReplyToAddress(0, portal)
	if address != "reply@example.test" || name != "Reply mailbox" {
		t.Fatalf("reply mailbox = %q/%q", address, name)
	}
	if address, name := service.resolveReplyToAddress(0, portal+100); address != "" || name != "" {
		t.Fatalf("unknown portal mailbox = %q/%q", address, name)
	}
}

func TestLazyPersonalPermissionsWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	workspace := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key, is_personal, owner_id) VALUES ('Personal', 'PERS', true, 1)`)
	other := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name) VALUES ('other@example.test', 'other', 'Other', 'User')`)
	permissions, err := NewPermissionService(db, PermissionCacheConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	permissions.allPermissionKeys = nil
	allowed, err := permissions.HasWorkspacePermission(1, workspace, models.PermissionItemView)
	if err != nil || !allowed {
		t.Fatalf("owner view = %v, error = %v", allowed, err)
	}
	allowed, err = permissions.HasWorkspacePermission(other, workspace, models.PermissionItemView)
	if err != nil || allowed {
		t.Fatalf("non-owner view = %v, error = %v", allowed, err)
	}
}

func TestAccessibleAssetSetsWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	allowed := testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Allowed')`)
	denied := testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Denied')`)
	if _, err := db.ExecWrite(`INSERT INTO asset_set_everyone_roles (set_id, role_id) SELECT ?, id FROM asset_roles WHERE name = 'Viewer'`, allowed); err != nil {
		t.Fatal(err)
	}
	permissions, err := NewPermissionService(db, PermissionCacheConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	assetPermissions := NewAssetPermissionService(repository.NewAssetRepository(db), permissions)
	service := NewItemLinkService(db).WithAssetPermissionChecker(assetPermissions)
	got := service.AccessibleAssetSetIDs(1)
	if !reflect.DeepEqual(got, map[int]bool{allowed: true}) || got[denied] {
		t.Fatalf("accessible sets = %v, want only %d", got, allowed)
	}
	if got := NewItemLinkService(db).AccessibleAssetSetIDs(1); len(got) != 0 {
		t.Fatalf("unconfigured permission checker allowed %v", got)
	}
}
