//go:build test

package services

import (
	"errors"
	"testing"
	"time"

	"windshift/internal/testutils"
)

func TestPageService_CompetingSavesWithSameHash(t *testing.T) {
	t.Parallel()
	if !testutils.IsPostgres() {
		t.Skip("requires PostgreSQL row locks")
	}
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	pages := NewPageService(db)
	page, err := pages.Create(data.UserID, CreatePageInput{
		WorkspaceID: data.WorkspaceID, Title: "Concurrent edits", Content: "original",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Hold both writers at their first row lock until they are competing for the same revision.
	gate, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gate.Rollback() }()
	if _, err := gate.Exec("SELECT id FROM pages WHERE id = ? FOR UPDATE", page.ID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		body string
		err  error
	}
	results := make(chan result, 2)
	for _, body := range []string{"first draft", "second draft"} {
		go func() {
			_, err := pages.Update(data.UserID, UpdatePageInput{
				ID: page.ID, Title: page.Title, Content: body, ExpectedContentHash: &page.ContentHash,
			})
			results <- result{body, err}
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		err = gate.QueryRow(`
			SELECT count(DISTINCT pid) FROM pg_locks
			WHERE relation = 'pages'::regclass AND pid <> pg_backend_pid()
			  AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of 2 saves reached the page lock", waiting)
		}
	}
	if err := gate.Commit(); err != nil {
		t.Fatal(err)
	}
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	if winner.err != nil || !errors.Is(loser.err, ErrPageContentConflict) {
		t.Fatalf("want one success and one content conflict, got %v and %v", winner.err, loser.err)
	}
	saved, err := pages.GetByID(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Content != winner.body || saved.ContentHash != contentHash(winner.body) {
		t.Fatalf("saved %q (%s), want %q and its hash", saved.Content, saved.ContentHash, winner.body)
	}
	var revisions int
	if err := db.QueryRow("SELECT COUNT(*) FROM page_revisions WHERE page_id = ?", page.ID).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions != 2 {
		t.Fatalf("got %d revisions, want creation and one save", revisions)
	}
}

func TestPageApplicationService_UpdateContentHashPrecondition(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	permissionService, err := NewPermissionService(tdb.GetDatabase(), DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	pageService := NewPageService(tdb.GetDatabase())
	application := NewPageApplicationService(
		pageService,
		NewPagePermissionService(tdb.GetDatabase(), permissionService),
	)
	actor := AuditActor{UserID: data.UserID, Username: "testuser", Source: "test"}
	page, err := application.Create(actor, CreatePageInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Concurrency",
		Content:     "original content",
	})
	if err != nil {
		t.Fatalf("create page: %v", err)
	}

	assertCounts := func(wantRevisions, wantChunks int) {
		t.Helper()
		var revisions, chunks int
		if err := tdb.QueryRow(`SELECT COUNT(*) FROM page_revisions WHERE page_id = ?`, page.ID).Scan(&revisions); err != nil {
			t.Fatalf("count revisions: %v", err)
		}
		if err := tdb.QueryRow(`SELECT COUNT(*) FROM page_chunks WHERE page_id = ?`, page.ID).Scan(&chunks); err != nil {
			t.Fatalf("count chunks: %v", err)
		}
		if revisions != wantRevisions || chunks != wantChunks {
			t.Fatalf("revision/chunk counts = %d/%d, want %d/%d", revisions, chunks, wantRevisions, wantChunks)
		}
	}

	assertCounts(1, 1)
	staleHash := "stale"
	staleContent := "must not be written"
	_, err = application.Update(actor, data.WorkspaceID, PageApplicationUpdateInput{
		ID:                  page.ID,
		Content:             &staleContent,
		ExpectedContentHash: &staleHash,
	})
	if !errors.Is(err, ErrPageContentConflict) {
		t.Fatalf("stale update error = %v, want ErrPageContentConflict", err)
	}
	afterStale, err := pageService.GetByID(page.ID)
	if err != nil {
		t.Fatalf("get page after stale update: %v", err)
	}
	if afterStale.Content != page.Content || afterStale.ContentHash != page.ContentHash {
		t.Fatalf("stale update changed page to content/hash %q/%q", afterStale.Content, afterStale.ContentHash)
	}
	assertCounts(1, 1)

	matchingContent := "matching update"
	matching, err := application.Update(actor, data.WorkspaceID, PageApplicationUpdateInput{
		ID:                  page.ID,
		Content:             &matchingContent,
		ExpectedContentHash: &page.ContentHash,
	})
	if err != nil {
		t.Fatalf("matching update: %v", err)
	}
	if matching.Content != matchingContent || matching.ContentHash == "" || matching.ContentHash == page.ContentHash {
		t.Fatalf("matching update content/hash = %q/%q", matching.Content, matching.ContentHash)
	}
	assertCounts(2, 1)

	legacyContent := "precondition omitted"
	legacy, err := application.Update(actor, data.WorkspaceID, PageApplicationUpdateInput{
		ID:      page.ID,
		Content: &legacyContent,
	})
	if err != nil {
		t.Fatalf("update without precondition: %v", err)
	}
	if legacy.Content != legacyContent || legacy.ContentHash == matching.ContentHash {
		t.Fatalf("legacy update content/hash = %q/%q", legacy.Content, legacy.ContentHash)
	}
	assertCounts(3, 1)
}
