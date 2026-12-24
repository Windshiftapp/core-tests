//go:build test

package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// failItemDetailReadDB fails only the joined item detail read, so a test can
// simulate a post-commit response read failure while the create still commits.
type failItemDetailReadDB struct {
	database.Database
}

func (db *failItemDetailReadDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if strings.Contains(query, "i.creator_portal_customer_id") {
		return db.Database.QueryRowContext(ctx, "SELECT * FROM __no_such_table__")
	}
	return db.Database.QueryRowContext(ctx, query, args...)
}

type allowAssetSetPermissions struct{}

func (allowAssetSetPermissions) HasAssetSetPermission(int, int, string) (bool, error) {
	return true, nil
}

// TestAssetActionCreateItemReturnsCommittedIDWhenDetailReadFails guards the
// asset-action caller of the shared create command: a post-commit detail read
// failure must not panic on a nil item, and the action must report the
// committed ID.
func TestAssetActionCreateItemReturnsCommittedIDWhenDetailReadFails(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	rawDB := tdb.GetDatabase()
	db := &failItemDetailReadDB{Database: rawDB}

	insertID := func(label, query string, args ...interface{}) int {
		t.Helper()
		var id int
		if err := rawDB.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", label, err)
		}
		return id
	}

	userID := insertID("user", `
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('asset-create@example.test', 'asset-create', 'Asset', 'Create') RETURNING id`)
	workspaceID := insertID("workspace", `
		INSERT INTO workspaces (name, key, active, is_personal)
		VALUES ('Asset create', 'ACR', true, false) RETURNING id`)
	if _, err := rawDB.Exec(`
		INSERT INTO user_workspace_roles(user_id, workspace_id, role_id, granted_by, granted_at)
		VALUES (?, ?, (SELECT id FROM workspace_roles WHERE name = 'Editor'), ?, CURRENT_TIMESTAMP)
	`, userID, workspaceID, userID); err != nil {
		t.Fatalf("grant editor role: %v", err)
	}
	setID := insertID("asset set", `
		INSERT INTO asset_management_sets (name, created_by)
		VALUES ('Asset create set', ?) RETURNING id`, userID)
	typeID := insertID("asset type", `
		INSERT INTO asset_types (set_id, name)
		VALUES (?, 'Server') RETURNING id`, setID)
	assetID := insertID("asset", `
		INSERT INTO assets (set_id, asset_type_id, title, created_by)
		VALUES (?, ?, 'Asset', ?) RETURNING id`, setID, typeID, userID)

	var defaultItemTypeID int
	if err := rawDB.QueryRow("SELECT id FROM item_types WHERE is_default = true LIMIT 1").Scan(&defaultItemTypeID); err != nil {
		t.Fatalf("default item type: %v", err)
	}

	perm, err := NewPermissionService(db, PermissionCacheConfig{
		TTL:          time.Minute,
		MaxCacheSize: 32,
		BatchSize:    10,
	})
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = perm.Close() })

	service := &AssetActionService{
		db:                db,
		repo:              repository.NewAssetActionRepository(db),
		chainStore:        NewExecutionChainStore(),
		permissionService: perm,
		assetPermChecker:  allowAssetSetPermissions{},
		itemCreation:      NewItemCreationService(db, perm),
	}
	ctx := &models.AssetActionExecutionContext{
		Event: &models.AssetActionEvent{
			EventType:    models.AssetTriggerManual,
			SetID:        setID,
			AssetID:      assetID,
			ActorUserID:  userID,
			CascadeDepth: 1,
		},
		Variables: map[string]interface{}{},
		ChainID:   "asset-create-chain",
	}
	node := &models.AssetActionNode{
		NodeType: models.AssetNodeCreateItem,
		NodeConfig: fmt.Sprintf(
			`{"workspace_id":%d,"item_type_id":%d,"title":"From asset action"}`,
			workspaceID, defaultItemTypeID,
		),
	}
	stepResult := &models.StepResult{}
	if err := service.executeCreateItem(node, ctx, stepResult); err != nil {
		t.Fatalf("executeCreateItem: %v", err)
	}

	itemID, ok := stepResult.Output["item_id"].(int64)
	if !ok || itemID == 0 {
		t.Fatalf("executeCreateItem output = %#v, want a committed item_id", stepResult.Output)
	}
	var count int
	if err := rawDB.QueryRow("SELECT COUNT(*) FROM items WHERE id = ?", itemID).Scan(&count); err != nil {
		t.Fatalf("count committed item: %v", err)
	}
	if count != 1 {
		t.Fatalf("committed items for id %d = %d, want 1", itemID, count)
	}
}
