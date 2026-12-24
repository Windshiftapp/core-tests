//go:build test

package scm

import (
	"context"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

// A manually linked PR has no item key, so the repo sync loop never visits it.
// Refreshing the link must still track the head revision and emit a
// head-updated event, without re-emitting for an unchanged head.
func TestRefreshItemSCMLinkEmitsHeadUpdate(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Manual PR link",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, nil)
	var connectionID int
	if err := db.QueryRow("SELECT workspace_scm_connection_id FROM workspace_repositories WHERE id = ?", repoID).Scan(&connectionID); err != nil {
		t.Fatalf("load connection: %v", err)
	}
	var linkID int
	if err := db.QueryRowWrite(`
		INSERT INTO item_scm_links (
			item_id, workspace_repository_id, link_type, external_id,
			external_url, title, state, head_sha, base_sha, is_draft
		) VALUES (?, ?, 'pull_request', '7', 'https://example.test/owner/repo/pull/7', 'PR 7', 'open', 'sha-a', 'base-0', false)
		RETURNING id
	`, itemID, repoID).Scan(&linkID); err != nil {
		t.Fatalf("create PR link: %v", err)
	}

	emitter := &captureEmitter{}
	service := NewSyncService(db, nil)
	service.SetActionEvents(emitter)
	provider := &fakeProvider{pullRequest: &PullRequest{
		Number: 7, Title: "PR 7", State: "open",
		URL: "https://example.test/owner/repo/pull/7", Author: User{ID: "7", Name: "SCM User"},
		HeadSHA: "sha-b", BaseSHA: "base-1",
	}}
	service.resolveProviderOverride = func(_ context.Context, _ int) (Provider, error) {
		return provider, nil
	}

	if err := service.RefreshItemSCMLink(t.Context(), linkID); err != nil {
		t.Fatalf("RefreshItemSCMLink: %v", err)
	}
	events := emitter.snapshot()
	if len(events) != 1 || events[0].EventType != models.ActionTriggerSCMPRHeadUpdated {
		t.Fatalf("events = %+v, want one scm_pr_head_updated", events)
	}
	if events[0].ItemID != int(itemID) {
		t.Fatalf("event item = %d, want %d", events[0].ItemID, itemID)
	}
	if events[0].NewValues["pr.head_sha"] != "sha-b" || events[0].NewValues["pr.base_sha"] != "base-1" {
		t.Fatalf("event revisions = %v/%v, want sha-b/base-1", events[0].NewValues["pr.head_sha"], events[0].NewValues["pr.base_sha"])
	}

	// A second refresh of the unchanged head must not emit again.
	if err := service.RefreshItemSCMLink(t.Context(), linkID); err != nil {
		t.Fatalf("second RefreshItemSCMLink: %v", err)
	}
	if got := len(emitter.snapshot()); got != 1 {
		t.Fatalf("events after unchanged refresh = %d, want 1", got)
	}
}

// A manually linked PR has no recorded head. The first refresh records it
// without emitting; the next head change emits exactly once.
func TestRefreshItemSCMLinkRecordsFirstHeadWithoutEmitting(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Manual PR first head",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, nil)
	var linkID int
	if err := db.QueryRowWrite(`
		INSERT INTO item_scm_links (
			item_id, workspace_repository_id, link_type, external_id,
			external_url, title, state
		) VALUES (?, ?, 'pull_request', '7', 'https://example.test/owner/repo/pull/7', 'PR 7', 'open')
		RETURNING id
	`, itemID, repoID).Scan(&linkID); err != nil {
		t.Fatalf("create PR link: %v", err)
	}

	emitter := &captureEmitter{}
	service := NewSyncService(db, nil)
	service.SetActionEvents(emitter)
	provider := &fakeProvider{}
	service.resolveProviderOverride = func(_ context.Context, _ int) (Provider, error) {
		return provider, nil
	}

	provider.pullRequest = &PullRequest{
		Number: 7, Title: "PR 7", State: "open",
		URL: "https://example.test/owner/repo/pull/7", Author: User{ID: "7", Name: "SCM User"},
		HeadSHA: "sha-a", BaseSHA: "base-0",
	}
	if err := service.RefreshItemSCMLink(t.Context(), linkID); err != nil {
		t.Fatalf("first RefreshItemSCMLink: %v", err)
	}
	if got := len(emitter.snapshot()); got != 0 {
		t.Fatalf("events after first observation = %d, want 0", got)
	}

	provider.pullRequest.HeadSHA = "sha-b"
	if err := service.RefreshItemSCMLink(t.Context(), linkID); err != nil {
		t.Fatalf("second RefreshItemSCMLink: %v", err)
	}
	events := emitter.snapshot()
	if len(events) != 1 || events[0].EventType != models.ActionTriggerSCMPRHeadUpdated {
		t.Fatalf("events after head change = %+v, want one scm_pr_head_updated", events)
	}
	if events[0].NewValues["pr.head_sha"] != "sha-b" {
		t.Fatalf("event head = %v, want sha-b", events[0].NewValues["pr.head_sha"])
	}
}
