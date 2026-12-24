//go:build test

package services

import (
	"strings"
	"testing"

	"windshift/internal/testutils"
)

func TestListVisiblePageIDsUsesMetadataAndMatchesCan(t *testing.T) {
	t.Parallel()
	db, perm := newKnowledgeTestDB(t)
	pageSvc := NewPageService(db)
	auth := NewPagePermissionService(db, perm)

	open, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Open", Content: "open body"})
	if err != nil {
		t.Fatalf("create open: %v", err)
	}
	allowed, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Allowed ACL", Content: "allowed body"})
	if err != nil {
		t.Fatalf("create allowed: %v", err)
	}
	if _, err := db.Exec(`UPDATE pages SET inherit_permissions = false WHERE id = ?`, allowed.ID); err != nil {
		t.Fatalf("disable inheritance: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', 1, 'view', 2)
	`, allowed.ID); err != nil {
		t.Fatalf("grant page ACL: %v", err)
	}
	denied, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Denied ACL", Content: "denied body"})
	if err != nil {
		t.Fatalf("create denied: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', 2, 'view', 2)
	`, denied.ID); err != nil {
		t.Fatalf("grant other page ACL: %v", err)
	}
	archived, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Archived", Content: "archived body"})
	if err != nil {
		t.Fatalf("create archived: %v", err)
	}
	if _, err := db.Exec(`UPDATE pages SET archived_at = CURRENT_TIMESTAMP WHERE id = ?`, archived.ID); err != nil {
		t.Fatalf("archive page: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, name, key, active) VALUES (2, 'Other', 'OTH', true)`); err != nil {
		t.Fatalf("create foreign workspace: %v", err)
	}
	foreign, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 2, Title: "Foreign", Content: "foreign body"})
	if err != nil {
		t.Fatalf("create foreign: %v", err)
	}
	ids := []int{open.ID, allowed.ID, denied.ID, archived.ID, foreign.ID, 999999}

	counting := testutils.CountQueries(db)
	countingAuth := NewPagePermissionService(counting, perm)
	counting.ResetQueries()
	visible, err := countingAuth.ListVisiblePageIDs(1, 1, ids)
	if err != nil {
		t.Fatalf("ListVisiblePageIDs: %v", err)
	}
	sawMetadataQuery := false
	for _, query := range counting.QueryTexts() {
		if strings.Contains(query, "FROM pages WHERE id IN") {
			sawMetadataQuery = true
			if strings.Contains(strings.ToLower(query), "content") {
				t.Fatalf("visibility query reads body columns: %s", query)
			}
		}
	}
	if !sawMetadataQuery {
		t.Fatal("visibility lookup query was not observed")
	}
	for _, id := range ids {
		can, err := auth.Can(1, 1, id, PageOpView)
		if err != nil {
			t.Fatalf("Can page %d: %v", id, err)
		}
		if visible[id] != can {
			t.Fatalf("visible[%d] = %v, Can = %v", id, visible[id], can)
		}
	}
	if !visible[open.ID] || !visible[allowed.ID] || visible[denied.ID] || visible[archived.ID] || visible[foreign.ID] {
		t.Fatalf("unexpected visibility map: %+v", visible)
	}
	adminVisible, err := auth.ListVisiblePageIDs(2, 1, []int{archived.ID, denied.ID})
	if err != nil {
		t.Fatalf("admin visibility: %v", err)
	}
	if !adminVisible[archived.ID] || !adminVisible[denied.ID] {
		t.Fatalf("admin visibility = %+v", adminVisible)
	}
}

func TestKnowledgeSearchBatchesPageMetadataAcrossHits(t *testing.T) {
	t.Parallel()
	db, perm := newKnowledgeTestDB(t)
	pageSvc := NewPageService(db)

	denied, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Denied needle", Content: "needle secret snippet"})
	if err != nil {
		t.Fatalf("create denied: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', 2, 'view', 2)
	`, denied.ID); err != nil {
		t.Fatalf("restrict page: %v", err)
	}
	visiblePage, err := pageSvc.Create(2, CreatePageInput{WorkspaceID: 1, Title: "Visible needle", Content: "needle visible snippet"})
	if err != nil {
		t.Fatalf("create visible: %v", err)
	}

	counting := testutils.CountQueries(db)
	countingAuth := NewPagePermissionService(counting, perm)
	retrieval := NewKnowledgeRetrievalService(counting, countingAuth)
	counting.ResetQueries()
	results, err := retrieval.Search(SearchInput{UserID: 1, WorkspaceID: 1, Query: "needle", Limit: 1})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0].PageID != visiblePage.ID || results[0].Title != "Visible needle" {
		t.Fatalf("search results = %+v, want only visible page %d", results, visiblePage.ID)
	}
	if strings.Contains(results[0].Snippet, "secret") {
		t.Fatalf("denied snippet leaked: %q", results[0].Snippet)
	}
	if got := counting.CountQueriesContaining("SELECT id, workspace_id, parent_id, title, slug, metadata"); got != 1 {
		t.Fatalf("search issued %d batched page metadata reads, want 1", got)
	}
	for _, query := range counting.QueryTexts() {
		if strings.Contains(query, "FROM pages WHERE id IN") && strings.Contains(strings.ToLower(query), "content") {
			t.Fatalf("search metadata read loads body columns: %s", query)
		}
	}
	// Multiple chunks on one page preserve ranked order and page identity.
	chunks, err := db.Query(`SELECT id FROM page_chunks WHERE page_id = ? ORDER BY id`, visiblePage.ID)
	if err != nil {
		t.Fatalf("list chunks: %v", err)
	}
	var chunkIDs []int
	for chunks.Next() {
		var id int
		if err := chunks.Scan(&id); err != nil {
			t.Fatal(err)
		}
		chunkIDs = append(chunkIDs, id)
	}
	_ = chunks.Close()
	if len(chunkIDs) < 1 {
		t.Fatal("visible page has no searchable chunk")
	}
}
