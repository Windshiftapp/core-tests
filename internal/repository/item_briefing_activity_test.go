//go:build test

package repository

import (
	"testing"
	"time"

	"windshift/internal/testutils"
)

// The daily-briefing digest must scope recent activity to the user's own work.
// A workspace-wide feed is identical for every member, so users without
// assigned items would receive the same recap of someone else's changes.
// The workspace-wide variants stay for callers that intentionally want the
// whole feed (the list_recent_activity AI tool).
func TestRecentActivityForUserScopesToAssignedItems(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	repo := NewItemRepository(db)

	alice := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES ('alice@example.test', 'alice', 'Alice', 'User', true)`)
	bob := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES ('bob@example.test', 'bob', 'Bob', 'User', true)`)

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, active)
		VALUES ('Shared Delivery', 'SHR', false, true)`)

	insertItem := func(assigneeID, number int, title, frac string) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO items(workspace_id, workspace_item_number, title, description, status_id,
			                  is_task, assignee_id, frac_index, path, created_at, updated_at)
			SELECT ?, ?, ?, '', id, false, ?, ?, '/1/', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
			FROM statuses LIMIT 1`, workspaceID, number, title, assigneeID, frac)
	}
	aliceItem := insertItem(alice, 1, "Alice Item", "activity-alice")
	bobItem := insertItem(bob, 2, "Bob Item", "activity-bob")

	since := time.Now().Add(-time.Hour)
	for _, item := range []struct {
		id    int
		title string
	}{{aliceItem, "Alice Item"}, {bobItem, "Bob Item"}} {
		if _, err := db.Exec(`
			INSERT INTO item_history(item_id, user_id, changed_at, field_name, old_value, new_value)
			VALUES (?, ?, CURRENT_TIMESTAMP, 'title', 'Old', ?)`, item.id, alice, item.title); err != nil {
			t.Fatalf("seed item history: %v", err)
		}
		if _, err := db.Exec(`
			INSERT INTO comments(item_id, author_id, content, is_private, created_at)
			VALUES (?, ?, ?, false, CURRENT_TIMESTAMP)`, item.id, alice, "note on "+item.title); err != nil {
			t.Fatalf("seed comment: %v", err)
		}
	}

	workspaceIDs := []int{workspaceID}

	// Workspace-wide feed keeps both items for the AI tool.
	allChanges, err := repo.RecentItemChanges(workspaceIDs, since, 50)
	if err != nil {
		t.Fatalf("RecentItemChanges: %v", err)
	}
	if len(allChanges) != 2 {
		t.Fatalf("workspace-wide changes = %d, want 2", len(allChanges))
	}
	allComments, err := repo.RecentComments(workspaceIDs, since, 50)
	if err != nil {
		t.Fatalf("RecentComments: %v", err)
	}
	if len(allComments) != 2 {
		t.Fatalf("workspace-wide comments = %d, want 2", len(allComments))
	}

	// Per-user feed keeps only the user's own item.
	aliceChanges, err := repo.RecentItemChangesForUser(workspaceIDs, nil, alice, since, 50)
	if err != nil {
		t.Fatalf("RecentItemChangesForUser: %v", err)
	}
	if len(aliceChanges) != 1 || aliceChanges[0].Title != "Alice Item" {
		t.Fatalf("alice changes = %+v, want only Alice Item", aliceChanges)
	}
	bobChanges, err := repo.RecentItemChangesForUser(workspaceIDs, nil, bob, since, 50)
	if err != nil {
		t.Fatalf("RecentItemChangesForUser: %v", err)
	}
	if len(bobChanges) != 1 || bobChanges[0].Title != "Bob Item" {
		t.Fatalf("bob changes = %+v, want only Bob Item", bobChanges)
	}

	aliceComments, err := repo.RecentCommentsForUser(workspaceIDs, nil, alice, since, 50)
	if err != nil {
		t.Fatalf("RecentCommentsForUser: %v", err)
	}
	if len(aliceComments) != 1 || aliceComments[0].Title != "Alice Item" {
		t.Fatalf("alice comments = %+v, want only Alice Item", aliceComments)
	}
	bobComments, err := repo.RecentCommentsForUser(workspaceIDs, nil, bob, since, 50)
	if err != nil {
		t.Fatalf("RecentCommentsForUser: %v", err)
	}
	if len(bobComments) != 1 || bobComments[0].Title != "Bob Item" {
		t.Fatalf("bob comments = %+v, want only Bob Item", bobComments)
	}
}

// A user with no assigned items and no personal workspaces has no recent
// activity of their own, even when the workspace is busy.
func TestRecentActivityForUserExcludesUnrelatedWork(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	repo := NewItemRepository(db)

	owner := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES ('owner@example.test', 'owner', 'Owner', 'User', true)`)
	bystander := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES ('bystander@example.test', 'bystander', 'Bystander', 'User', true)`)

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, active)
		VALUES ('Shared Delivery', 'SHR', false, true)`)
	itemID := testutils.InsertID(t, db, `
		INSERT INTO items(workspace_id, workspace_item_number, title, description, status_id,
		                  is_task, assignee_id, frac_index, path, created_at, updated_at)
		SELECT ?, 1, 'Owner Item', '', id, false, ?, 'activity-owner', '/1/', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
		FROM statuses LIMIT 1`, workspaceID, owner)

	if _, err := db.Exec(`
		INSERT INTO item_history(item_id, user_id, changed_at, field_name, old_value, new_value)
		VALUES (?, ?, CURRENT_TIMESTAMP, 'title', 'Old', 'Owner Item')`, itemID, owner); err != nil {
		t.Fatalf("seed item history: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO comments(item_id, author_id, content, is_private, created_at)
		VALUES (?, ?, 'owner note', false, CURRENT_TIMESTAMP)`, itemID, owner); err != nil {
		t.Fatalf("seed comment: %v", err)
	}

	workspaceIDs := []int{workspaceID}
	since := time.Now().Add(-time.Hour)

	changes, err := repo.RecentItemChangesForUser(workspaceIDs, nil, bystander, since, 50)
	if err != nil {
		t.Fatalf("RecentItemChangesForUser: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("bystander changes = %+v, want none", changes)
	}
	comments, err := repo.RecentCommentsForUser(workspaceIDs, nil, bystander, since, 50)
	if err != nil {
		t.Fatalf("RecentCommentsForUser: %v", err)
	}
	if len(comments) != 0 {
		t.Fatalf("bystander comments = %+v, want none", comments)
	}
}

// A personal workspace item is the user's work even when it is not assigned.
func TestRecentActivityForUserIncludesPersonalWorkspaceItems(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	repo := NewItemRepository(db)

	user := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES ('personal@example.test', 'personal', 'Personal', 'User', true)`)
	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, owner_id, active)
		VALUES ('Personal', 'PER', true, ?, true)`, user)
	itemID := testutils.InsertID(t, db, `
		INSERT INTO items(workspace_id, workspace_item_number, title, description, status_id,
		                  is_task, frac_index, path, created_at, updated_at)
		SELECT ?, 1, 'Personal Item', '', id, false, 'activity-personal', '/1/', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
		FROM statuses LIMIT 1`, workspaceID)

	if _, err := db.Exec(`
		INSERT INTO item_history(item_id, user_id, changed_at, field_name, old_value, new_value)
		VALUES (?, ?, CURRENT_TIMESTAMP, 'title', 'Old', 'Personal Item')`, itemID, user); err != nil {
		t.Fatalf("seed item history: %v", err)
	}

	changes, err := repo.RecentItemChangesForUser([]int{workspaceID}, []int{workspaceID}, user, time.Now().Add(-time.Hour), 50)
	if err != nil {
		t.Fatalf("RecentItemChangesForUser: %v", err)
	}
	if len(changes) != 1 || changes[0].Title != "Personal Item" {
		t.Fatalf("personal changes = %+v, want the personal item", changes)
	}
}
