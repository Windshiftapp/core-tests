//go:build test

package services

import (
	"fmt"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// Search across several published workspaces must return a deterministic
// limited result set (WI-2341). Equal-scoring pages from two workspaces are
// returned in ascending workspace order regardless of map iteration.
func TestSearchPublishedPagesIsDeterministicAcrossWorkspaces(t *testing.T) {
	db := newPortalServiceTestDB(t)

	workspaceA := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('KB A', 'KBA')`))
	workspaceB := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('KB B', 'KBB')`))
	userID := int(testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('kb@test.local', 'kb', 'KB', 'User', true)
	`))

	seedPage := func(workspaceID int, title string) int {
		t.Helper()
		pageID := int(testutils.InsertID(t, db, `
			INSERT INTO pages (workspace_id, title, slug, created_by, content)
			VALUES (?, ?, ?, ?, 'needle content')
		`, workspaceID, title, fmt.Sprintf("page-%d", workspaceID), userID))
		if _, err := db.ExecWrite(`
			INSERT INTO page_chunks (page_id, workspace_id, revision_number, position, content)
			VALUES (?, ?, 1, 0, 'needle content')
		`, pageID, workspaceID); err != nil {
			t.Fatalf("insert page chunk: %v", err)
		}
		return pageID
	}
	pageA := seedPage(workspaceA, "A page")
	seedPage(workspaceB, "B page")

	// Wire the higher workspace first so only the ascending sort can make the
	// result stable.
	config := models.ChannelConfig{KnowledgeBasePageSources: []models.KnowledgeBasePageSource{
		{WorkspaceID: workspaceB},
		{WorkspaceID: workspaceA},
	}}
	service := NewKnowledgePublicationService(db)
	for i := 0; i < 5; i++ {
		hits, err := service.SearchPublishedPagesForPortal(config, "needle", 1)
		if err != nil {
			t.Fatalf("search iteration %d: %v", i, err)
		}
		if len(hits) != 1 || hits[0].PageID != pageA {
			t.Fatalf("search iteration %d = %+v, want the lower-workspace page %d", i, hits, pageA)
		}
	}
}

// A higher-scoring hit in a later workspace must beat a lower-scoring hit in
// the first workspace when the result limit is applied (WI-2341).
func TestSearchPublishedPagesRanksHigherScoresAcrossWorkspaces(t *testing.T) {
	db := newPortalServiceTestDB(t)

	workspaceA := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('KB Rank A', 'KBRA')`))
	workspaceB := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('KB Rank B', 'KBRB')`))
	userID := int(testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('kbr@test.local', 'kbr', 'KB', 'Rank', true)
	`))

	seedPage := func(workspaceID int, title, heading, content string) int {
		t.Helper()
		pageID := int(testutils.InsertID(t, db, `
			INSERT INTO pages (workspace_id, title, slug, created_by, content)
			VALUES (?, ?, ?, ?, ?)
		`, workspaceID, title, fmt.Sprintf("rank-%d", workspaceID), userID, content))
		if _, err := db.ExecWrite(`
			INSERT INTO page_chunks (page_id, workspace_id, revision_number, position, heading_path, content)
			VALUES (?, ?, 1, 0, ?, ?)
		`, pageID, workspaceID, heading, content); err != nil {
			t.Fatalf("insert page chunk: %v", err)
		}
		return pageID
	}
	// Workspace A is first but only matches in the body (score 1); workspace B
	// matches in the heading (score 2) and must win the limited result.
	seedPage(workspaceA, "Rank A", "", "needle appears in the body only")
	pageB := seedPage(workspaceB, "Rank B", "needle heading", "body without the term")

	config := models.ChannelConfig{KnowledgeBasePageSources: []models.KnowledgeBasePageSource{
		{WorkspaceID: workspaceA},
		{WorkspaceID: workspaceB},
	}}
	hits, err := NewKnowledgePublicationService(db).SearchPublishedPagesForPortal(config, "needle", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 1 || hits[0].PageID != pageB {
		t.Fatalf("hits = %+v, want the higher-scoring later-workspace page %d", hits, pageB)
	}
}
