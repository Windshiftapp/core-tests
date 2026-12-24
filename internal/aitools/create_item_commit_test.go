//go:build test

package aitools

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

// failItemDetailReadDB fails only the joined item detail read, so a test can
// simulate a post-commit response read failure while the create transaction
// still commits.
type failItemDetailReadDB struct {
	database.Database
}

func (db *failItemDetailReadDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if strings.Contains(query, "i.creator_portal_customer_id") {
		return db.Database.QueryRowContext(ctx, "SELECT * FROM __no_such_table__")
	}
	return db.Database.QueryRowContext(ctx, query, args...)
}

// TestCreateItemToolReturnsCommittedIDWhenDetailReadFails guards the create
// contract after commit: the transaction's ID is the success result, so a
// failed response read must not look like a failed create. A retry would
// otherwise duplicate the committed item.
func TestCreateItemToolReturnsCommittedIDWhenDetailReadFails(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	db := &failItemDetailReadDB{Database: tdb.GetDatabase()}

	userID := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, password_hash, is_active, created_at, updated_at)
		VALUES ('create-tool@example.com', 'create-tool', 'Create', 'Tool', 'hash', true, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`)
	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, active, is_personal) VALUES ('Create tool', 'CTL', true, false)
	`)
	if _, err := db.Exec(`
		INSERT INTO user_workspace_roles(user_id, workspace_id, role_id, granted_by, granted_at)
		VALUES (?, ?, (SELECT id FROM workspace_roles WHERE name = 'Editor'), ?, CURRENT_TIMESTAMP)
	`, userID, workspaceID, userID); err != nil {
		t.Fatalf("grant editor role: %v", err)
	}

	perm, err := services.NewPermissionService(db, services.PermissionCacheConfig{
		TTL:          time.Minute,
		MaxCacheSize: 32,
		BatchSize:    10,
	})
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = perm.Close() })

	itemApp := services.NewItemApplicationService(
		db,
		perm,
		services.NewItemCreationService(db, perm),
		services.NewItemUpdateApplicationService(db, perm),
		services.NewItemDeletionApplicationService(db, perm),
	)

	env := &Env{
		DB:                     db,
		UserID:                 userID,
		Username:               "Create Tool",
		AccessibleWorkspaceIDs: []int{workspaceID},
		PermService:            perm,
		ItemApplication:        itemApp,
	}

	entry, ok := Default.Lookup("create_item")
	if !ok {
		t.Fatal("create_item is not registered")
	}
	args := entry.NewArgs()
	if err := json.Unmarshal(
		[]byte(fmt.Sprintf(`{"workspace_id":%d,"title":"Committed before the detail read failed"}`, workspaceID)),
		args,
	); err != nil {
		t.Fatalf("decode create_item args: %v", err)
	}

	result, err := entry.Run(context.Background(), env, args)
	if err != nil {
		t.Fatalf("create_item returned a protocol error: %v", err)
	}
	summary, ok := result.(itemSummaryDTO)
	if !ok {
		t.Fatalf("create_item result = %#v (%T), want itemSummaryDTO", result, result)
	}
	if summary.ID == 0 {
		t.Fatalf("create_item result does not identify the stored item: %#v", result)
	}
	if summary.Key != "CTL-1" {
		t.Fatalf("create_item key = %q, want CTL-1", summary.Key)
	}

	var count int
	if err := tdb.GetDatabase().QueryRow("SELECT COUNT(*) FROM items WHERE id = ?", summary.ID).Scan(&count); err != nil {
		t.Fatalf("count committed item: %v", err)
	}
	if count != 1 {
		t.Fatalf("committed items for id %d = %d, want 1", summary.ID, count)
	}
}
