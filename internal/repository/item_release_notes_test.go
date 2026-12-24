package repository

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"windshift/internal/database"
)

// ReleaseNoteItemsContext is the enrichment boundary for AI release notes: it
// must return the description, item type, raw parent reference, and a capped,
// newest-first slice of public comments for each requested item. It performs no
// permission filtering; the parent's raw fields are gated later by
// HierarchyService.ResolveParentSummaries.
func TestReleaseNoteItemsContextEnrichesItemsAndCapsComments(t *testing.T) {
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "release-notes.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	workspaceID := insertTestRow(t, db, `INSERT INTO workspaces (name, key) VALUES ('App', 'APP')`)
	aliceID := insertTestRow(t, db, `INSERT INTO users (email, username, first_name, last_name) VALUES ('alice@example.test', 'alice', 'Alice', 'Ng')`)
	bobID := insertTestRow(t, db, `INSERT INTO users (email, username, first_name, last_name) VALUES ('bob@example.test', 'bob', 'Bob', 'Ray')`)

	var bugTypeID, storyTypeID int
	if err := db.QueryRow(`SELECT id FROM item_types WHERE builtin_key = 'bug'`).Scan(&bugTypeID); err != nil {
		t.Fatalf("bug item type: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM item_types WHERE builtin_key = 'story'`).Scan(&storyTypeID); err != nil {
		t.Fatalf("story item type: %v", err)
	}

	parentID := insertTestRow(t, db, `INSERT INTO items (workspace_id, workspace_item_number, item_type_id, title, description, frac_index)
		VALUES (?, 9, ?, 'Authentication epic', 'Parent description', 'a0')`, workspaceID, storyTypeID)
	childID := insertTestRow(t, db, `INSERT INTO items (workspace_id, workspace_item_number, item_type_id, title, description, frac_index, parent_id)
		VALUES (?, 12, ?, 'Fix login crash', 'Session token expires mid-request.', 'a1', ?)`, workspaceID, bugTypeID, parentID)

	// Four public comments plus one private; the per-item cap is three.
	for i, content := range []string{"first", "second", "third", "fourth"} {
		insertTestRow(t, db, `INSERT INTO comments (item_id, author_id, content, is_private, created_at)
			VALUES (?, ?, ?, false, ?)`, childID, aliceID, content, fmt.Sprintf("2026-01-0%dT10:00:00Z", i+1))
	}
	insertTestRow(t, db, `INSERT INTO comments (item_id, author_id, content, is_private, created_at)
		VALUES (?, ?, 'secret', true, '2026-01-01T09:00:00Z')`, childID, bobID)
	insertTestRow(t, db, `INSERT INTO comments (item_id, author_id, content, is_private, created_at)
		VALUES (?, ?, 'parent note', false, '2026-01-01T09:00:00Z')`, parentID, bobID)

	enrichment, err := NewItemRepository(db).ReleaseNoteItemsContext(context.Background(), []int{childID, parentID}, 3)
	if err != nil {
		t.Fatalf("ReleaseNoteItemsContext: %v", err)
	}

	child := enrichment[childID]
	if child.Description != "Session token expires mid-request." {
		t.Fatalf("description = %q", child.Description)
	}
	if child.ItemTypeName != "Bug" || child.ItemTypeBuiltinKey != "bug" {
		t.Fatalf("item type = %q / %q", child.ItemTypeName, child.ItemTypeBuiltinKey)
	}
	if child.ParentID != parentID || child.ParentItemNumber != 9 || child.ParentTitle != "Authentication epic" {
		t.Fatalf("parent = %d #%d %q", child.ParentID, child.ParentItemNumber, child.ParentTitle)
	}
	if len(child.Comments) != 3 {
		t.Fatalf("expected 3 capped comments, got %d: %+v", len(child.Comments), child.Comments)
	}
	for i, want := range []string{"fourth", "third", "second"} {
		if child.Comments[i].Content != want {
			t.Fatalf("comment %d = %q, want %q", i, child.Comments[i].Content, want)
		}
	}
	if child.Comments[0].Author != "Alice Ng" {
		t.Fatalf("author = %q, want resolved name", child.Comments[0].Author)
	}
	if got := child.Comments[0].CreatedAt.Format("2006-01-02"); got != "2026-01-04" {
		t.Fatalf("newest comment date = %q, want 2026-01-04", got)
	}

	parent := enrichment[parentID]
	if parent.ParentID != 0 || parent.ParentTitle != "" {
		t.Fatalf("parent item should have no parent context: %+v", parent)
	}
	if len(parent.Comments) != 1 || parent.Comments[0].Content != "parent note" {
		t.Fatalf("unexpected parent comments: %+v", parent.Comments)
	}
}

func TestReleaseNoteItemsContextSkipsCommentsWhenDisabled(t *testing.T) {
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "release-notes-disabled.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	workspaceID := insertTestRow(t, db, `INSERT INTO workspaces (name, key) VALUES ('App', 'APP')`)
	itemID := insertTestRow(t, db, `INSERT INTO items (workspace_id, workspace_item_number, title, frac_index) VALUES (?, 1, 'Item', 'a0')`, workspaceID)

	enrichment, err := NewItemRepository(db).ReleaseNoteItemsContext(context.Background(), []int{itemID}, 0)
	if err != nil {
		t.Fatalf("ReleaseNoteItemsContext: %v", err)
	}
	if item, ok := enrichment[itemID]; !ok || len(item.Comments) != 0 {
		t.Fatalf("expected item without comments, got %+v", enrichment)
	}

	empty, err := NewItemRepository(db).ReleaseNoteItemsContext(context.Background(), nil, 3)
	if err != nil {
		t.Fatalf("ReleaseNoteItemsContext(nil): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty result for no ids, got %+v", empty)
	}
}
