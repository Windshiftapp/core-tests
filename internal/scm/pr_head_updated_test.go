//go:build test

package scm

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestPullRequestRefreshRespectsWorkspaceAndExplicitLinks(t *testing.T) {
	service := newSyncCommitTestService(t)
	db := service.db
	if _, err := db.Exec(`INSERT INTO workspaces(id, name, key) VALUES (2, 'Other', 'ALT')`); err != nil {
		t.Fatal(err)
	}
	link := func(workspaceID int) int {
		t.Helper()
		id, err := services.CreateItem(db, services.ItemCreationParams{WorkspaceID: workspaceID, Title: "Linked item"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.CreateItemSCMLink(t.Context(), int(id), 5, "pull_request", "7", "https://example.test/pr/7", "Original"); err != nil {
			t.Fatal(err)
		}
		return int(id)
	}
	local, other := link(1), link(2)
	provider := &fakeProvider{pages: [][]PullRequest{{{
		Number: 7, Title: "WI-71 new title", State: "open", HeadSHA: "new", BaseSHA: "base", URL: "https://example.test/pr/7",
	}}}}
	if err := service.syncPullRequests(t.Context(), provider, "acme", "repo", 5, 1, "WI", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]string{10: "new", local: "new", other: ""} {
		var head string
		if err := db.QueryRow(`SELECT COALESCE(head_sha,'') FROM item_scm_links
			WHERE item_id = ? AND workspace_repository_id = 5 AND external_id = '7'`, id).Scan(&head); err != nil {
			t.Fatal(err)
		}
		if head != want {
			t.Errorf("item %d head = %q, want %q", id, head, want)
		}
	}
}

// A linked PR's head revision is tracked so a new head (including a force push)
// fires scm_pr_head_updated, while a repeated sync of an unchanged head does
// not. A PR first seen as a draft fires the head event when it becomes ready.
func TestPullRequestHeadUpdateEmitsHeadEvent(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "SCM head update item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	var itemNumber int
	if err := db.QueryRow("SELECT workspace_item_number FROM items WHERE id = ?", itemID).Scan(&itemNumber); err != nil {
		t.Fatalf("load item number: %v", err)
	}

	checkpoint := time.Date(2026, time.August, 27, 19, 0, 0, 0, time.UTC)
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, &checkpoint)
	recorder := &durableSCMRecorder{}
	service := NewSyncService(db, nil)
	service.SetDurableActionEvents(recorder)

	provider := &fakeProvider{}
	syncPR := func(pr PullRequest, lastSyncedAt time.Time) {
		t.Helper()
		provider.pages = [][]PullRequest{{pr}}
		if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", lastSyncedAt); err != nil {
			t.Fatalf("syncRepository() error = %v", err)
		}
	}

	base := PullRequest{
		Number: 7, Title: fmt.Sprintf("TEST-%d head", itemNumber),
		State: "open", URL: "https://example.test/pr/7",
		Author: User{ID: "scm-user", Name: "SCM User"}, HeadSHA: "sha-a", BaseSHA: "base-0",
	}
	// First sight links the PR and records the head revision.
	syncPR(withUpdatedAt(base, checkpoint.Add(time.Minute)), checkpoint)
	// A repeated sync of the unchanged head must not fire again.
	syncPR(withUpdatedAt(base, checkpoint.Add(2*time.Minute)), checkpoint.Add(2*time.Minute))
	// A new head (force push) fires the head-updated trigger.
	updated := base
	updated.HeadSHA = "sha-b"
	syncPR(withUpdatedAt(updated, checkpoint.Add(3*time.Minute)), checkpoint.Add(3*time.Minute))

	want := []models.ActionTriggerType{
		models.ActionTriggerSCMPRLinked,
		models.ActionTriggerSCMPRHeadUpdated,
	}
	slices.Sort(want)
	if got := recorder.eventTypes(); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}

	var headSHA, baseSHA string
	if err := db.QueryRow(`
		SELECT COALESCE(head_sha,''), COALESCE(base_sha,'') FROM item_scm_links
		WHERE item_id = ? AND workspace_repository_id = ?
	`, itemID, repoID).Scan(&headSHA, &baseSHA); err != nil {
		t.Fatalf("load stored PR revisions: %v", err)
	}
	if headSHA != "sha-b" || baseSHA != "base-0" {
		t.Fatalf("stored revisions = head %q base %q, want sha-b/base-0", headSHA, baseSHA)
	}
}

// A PR first seen as a draft links without a head-updated event; becoming ready
// with the same head fires the event so it can get its first review.
func TestDraftPullRequestBecomingReadyEmitsHeadEvent(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "SCM draft item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	var itemNumber int
	if err := db.QueryRow("SELECT workspace_item_number FROM items WHERE id = ?", itemID).Scan(&itemNumber); err != nil {
		t.Fatalf("load item number: %v", err)
	}

	checkpoint := time.Date(2026, time.August, 27, 19, 0, 0, 0, time.UTC)
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, &checkpoint)
	recorder := &durableSCMRecorder{}
	service := NewSyncService(db, nil)
	service.SetDurableActionEvents(recorder)
	provider := &fakeProvider{}

	draft := PullRequest{
		Number: 9, Title: fmt.Sprintf("TEST-%d draft", itemNumber),
		State: "open", IsDraft: true, URL: "https://example.test/pr/9",
		Author: User{ID: "scm-user", Name: "SCM User"}, HeadSHA: "sha-a", BaseSHA: "base-0",
		UpdatedAt: checkpoint.Add(time.Minute),
	}
	provider.pages = [][]PullRequest{{draft}}
	if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", checkpoint); err != nil {
		t.Fatalf("draft sync error = %v", err)
	}
	if got := recorder.eventTypes(); !slices.Equal(got, []models.ActionTriggerType{models.ActionTriggerSCMPRLinked}) {
		t.Fatalf("draft events = %v, want only scm_pr_linked", got)
	}

	ready := draft
	ready.IsDraft = false
	ready.UpdatedAt = checkpoint.Add(2 * time.Minute)
	provider.pages = [][]PullRequest{{ready}}
	if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", checkpoint.Add(2*time.Minute)); err != nil {
		t.Fatalf("ready sync error = %v", err)
	}
	want := []models.ActionTriggerType{
		models.ActionTriggerSCMPRLinked,
		models.ActionTriggerSCMPRHeadUpdated,
	}
	slices.Sort(want)
	if got := recorder.eventTypes(); !slices.Equal(got, want) {
		t.Fatalf("ready events = %v, want %v", got, want)
	}
}

func withUpdatedAt(pr PullRequest, updatedAt time.Time) PullRequest {
	pr.UpdatedAt = updatedAt
	return pr
}

// A changed head with no diff base (the provider omitted it and the detail
// lookup failed) is deferred: the stored head stays put and the next sync with
// a base revision emits the update once.
func TestHeadUpdateDeferredUntilBaseRevisionResolved(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Deferred head item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	var itemNumber int
	if err := db.QueryRow("SELECT workspace_item_number FROM items WHERE id = ?", itemID).Scan(&itemNumber); err != nil {
		t.Fatalf("load item number: %v", err)
	}

	checkpoint := time.Date(2026, time.August, 27, 19, 0, 0, 0, time.UTC)
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, &checkpoint)
	recorder := &durableSCMRecorder{}
	service := NewSyncService(db, nil)
	service.SetDurableActionEvents(recorder)
	provider := &fakeProvider{}
	syncPR := func(pr PullRequest, lastSyncedAt time.Time) {
		t.Helper()
		provider.pages = [][]PullRequest{{pr}}
		if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", lastSyncedAt); err != nil {
			t.Fatalf("syncRepository() error = %v", err)
		}
	}
	storedHead := func() string {
		t.Helper()
		var head string
		if err := db.QueryRow(`SELECT COALESCE(head_sha,'') FROM item_scm_links WHERE item_id = ? AND workspace_repository_id = ?`, itemID, repoID).Scan(&head); err != nil {
			t.Fatalf("load stored head: %v", err)
		}
		return head
	}

	base := PullRequest{
		Number: 11, Title: fmt.Sprintf("TEST-%d defer", itemNumber),
		State: "open", URL: "https://example.test/pr/11",
		Author: User{ID: "scm-user", Name: "SCM User"}, HeadSHA: "sha-a", BaseSHA: "base-0",
	}
	syncPR(withUpdatedAt(base, checkpoint.Add(time.Minute)), checkpoint)

	noBase := base
	noBase.HeadSHA = "sha-b"
	noBase.BaseSHA = ""
	syncPR(withUpdatedAt(noBase, checkpoint.Add(2*time.Minute)), checkpoint.Add(2*time.Minute))
	if got := storedHead(); got != "sha-a" {
		t.Fatalf("stored head after unresolved base = %q, want sha-a", got)
	}
	if got := recorder.eventTypes(); !slices.Equal(got, []models.ActionTriggerType{models.ActionTriggerSCMPRLinked}) {
		t.Fatalf("events after unresolved base = %v, want only the link event", got)
	}

	withBase := base
	withBase.HeadSHA = "sha-b"
	withBase.BaseSHA = "base-1"
	syncPR(withUpdatedAt(withBase, checkpoint.Add(3*time.Minute)), checkpoint.Add(3*time.Minute))
	want := []models.ActionTriggerType{models.ActionTriggerSCMPRLinked, models.ActionTriggerSCMPRHeadUpdated}
	slices.Sort(want)
	if got := recorder.eventTypes(); !slices.Equal(got, want) {
		t.Fatalf("events after base resolved = %v, want %v", got, want)
	}
	if got := storedHead(); got != "sha-b" {
		t.Fatalf("stored head after base resolved = %q, want sha-b", got)
	}
}

// A draft PR becoming ready at the same head with no diff base is deferred:
// the draft flag stays set and the next sync with a base emits once.
func TestDraftReadyWithoutBaseIsDeferred(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Draft ready item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	var itemNumber int
	if err := db.QueryRow("SELECT workspace_item_number FROM items WHERE id = ?", itemID).Scan(&itemNumber); err != nil {
		t.Fatalf("load item number: %v", err)
	}

	checkpoint := time.Date(2026, time.August, 27, 19, 0, 0, 0, time.UTC)
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, &checkpoint)
	recorder := &durableSCMRecorder{}
	service := NewSyncService(db, nil)
	service.SetDurableActionEvents(recorder)
	provider := &fakeProvider{}
	syncPR := func(pr PullRequest, lastSyncedAt time.Time) {
		t.Helper()
		provider.pages = [][]PullRequest{{pr}}
		if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", lastSyncedAt); err != nil {
			t.Fatalf("syncRepository() error = %v", err)
		}
	}
	draftFlag := func() bool {
		t.Helper()
		var isDraft bool
		if err := db.QueryRow(`SELECT is_draft FROM item_scm_links WHERE item_id = ? AND workspace_repository_id = ?`, itemID, repoID).Scan(&isDraft); err != nil {
			t.Fatalf("load draft flag: %v", err)
		}
		return isDraft
	}

	draft := PullRequest{
		Number: 13, Title: fmt.Sprintf("TEST-%d draft-ready", itemNumber),
		State: "open", IsDraft: true, URL: "https://example.test/pr/13",
		Author: User{ID: "scm-user", Name: "SCM User"}, HeadSHA: "sha-a", BaseSHA: "base-0",
	}
	syncPR(withUpdatedAt(draft, checkpoint.Add(time.Minute)), checkpoint)

	readyNoBase := draft
	readyNoBase.IsDraft = false
	readyNoBase.BaseSHA = ""
	syncPR(withUpdatedAt(readyNoBase, checkpoint.Add(2*time.Minute)), checkpoint.Add(2*time.Minute))
	if !draftFlag() {
		t.Fatal("draft flag cleared without a base revision")
	}
	if got := recorder.eventTypes(); !slices.Equal(got, []models.ActionTriggerType{models.ActionTriggerSCMPRLinked}) {
		t.Fatalf("events after ready-without-base = %v, want only the link event", got)
	}

	ready := draft
	ready.IsDraft = false
	ready.BaseSHA = "base-1"
	syncPR(withUpdatedAt(ready, checkpoint.Add(3*time.Minute)), checkpoint.Add(3*time.Minute))
	want := []models.ActionTriggerType{models.ActionTriggerSCMPRLinked, models.ActionTriggerSCMPRHeadUpdated}
	slices.Sort(want)
	if got := recorder.eventTypes(); !slices.Equal(got, want) {
		t.Fatalf("events after base resolved = %v, want %v", got, want)
	}
}

// Converting a linked PR back to draft at the same head must be recorded so a
// second ready transition emits again: draft → ready → draft → ready.
func TestPullRequestDraftReadyDraftReadyEmitsTwice(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Draft cycle item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	var itemNumber int
	if err := db.QueryRow("SELECT workspace_item_number FROM items WHERE id = ?", itemID).Scan(&itemNumber); err != nil {
		t.Fatalf("load item number: %v", err)
	}

	checkpoint := time.Date(2026, time.August, 27, 19, 0, 0, 0, time.UTC)
	repoID := createSCMTriggerRepository(t, db, data.WorkspaceID, &checkpoint)
	recorder := &durableSCMRecorder{}
	service := NewSyncService(db, nil)
	service.SetDurableActionEvents(recorder)
	provider := &fakeProvider{}

	pr := PullRequest{
		Number: 15, Title: fmt.Sprintf("TEST-%d draft-cycle", itemNumber),
		State: "open", IsDraft: true, URL: "https://example.test/pr/15",
		Author: User{ID: "scm-user", Name: "SCM User"}, HeadSHA: "sha-a", BaseSHA: "base-0",
	}
	sync := func(isDraft bool, at time.Time) {
		t.Helper()
		next := pr
		next.IsDraft = isDraft
		next.UpdatedAt = at
		provider.pages = [][]PullRequest{{next}}
		if err := service.syncRepository(t.Context(), provider, repoID, "owner/repo", "main", data.WorkspaceID, "TEST", "", at); err != nil {
			t.Fatalf("syncRepository() error = %v", err)
		}
	}

	sync(true, checkpoint.Add(time.Minute))    // first sight, draft
	sync(false, checkpoint.Add(2*time.Minute)) // ready → review 1
	sync(true, checkpoint.Add(3*time.Minute))  // back to draft
	sync(false, checkpoint.Add(4*time.Minute)) // ready → review 2

	headEvents := 0
	for _, eventType := range recorder.eventTypes() {
		if eventType == models.ActionTriggerSCMPRHeadUpdated {
			headEvents++
		}
	}
	if headEvents != 2 {
		t.Fatalf("head-update events = %d, want 2", headEvents)
	}
}
