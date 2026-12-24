//go:build test

package scm

import (
	"errors"
	"testing"
	"time"

	"windshift/internal/testutils"
)

// TestSyncConfigRetriesAPendingCommentBackfillAfterAFailedThreadFetch covers an
// old issue entering a label filter during an incremental run: the mapping is
// created, the thread read fails, and the next scheduled run must still know a
// full-thread backfill is owed. The marker is persisted with the mapping and
// cleared only after the thread commits.
func TestSyncConfigRetriesAPendingCommentBackfillAfterAFailedThreadFetch(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	config.LastFullSyncAt = &checkpoint
	updatedAt := checkpoint.Add(2 * time.Minute)
	issue := Issue{
		ID:        1,
		Number:    1,
		Title:     "older issue",
		State:     "open",
		URL:       "https://forgejo.test/acme/widget/issues/1",
		CreatedAt: updatedAt,
		UpdatedAt: updatedAt,
	}
	oldComment := IssueComment{
		ID:        500,
		Kind:      "issue_comment",
		Body:      "discussion from before the checkpoint",
		User:      User{Username: "alice"},
		CreatedAt: checkpoint.Add(-24 * time.Hour),
		UpdatedAt: checkpoint.Add(-24 * time.Hour),
	}
	fake := &repoCommentFakeProvider{
		issues:         []Issue{issue},
		issueByNumber:  map[int]Issue{1: issue},
		threadsByIssue: map[int][]IssueComment{1: {oldComment}},
		threadErr:      errors.New("thread fetch failed"),
	}
	service := NewIssueSyncService(tdb.Database, nil)

	if _, err := service.syncConfig(t.Context(), fake, config, "acme/widget"); err == nil {
		t.Fatal("syncConfig succeeded despite the failed thread fetch")
	}

	var pending bool
	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read backfill marker: %v", err)
	}
	if !pending {
		t.Fatal("failed thread fetch did not persist a pending backfill marker")
	}

	// An ordinary scheduled retry starts at the same checkpoint and sees the
	// existing mapping. It must still read the full thread.
	fake.threadErr = nil
	if _, err := service.syncConfig(t.Context(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("retry syncConfig: %v", err)
	}

	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read backfill marker after retry: %v", err)
	}
	if pending {
		t.Fatal("successful thread backfill did not clear the pending marker")
	}
	if got := commentCount(t, tdb); got != 1 {
		t.Fatalf("comments = %d, want the older discussion restored", got)
	}
}

// TestSyncIssueByNumberPersistsBackfillMarkerWhenInlineThreadFails covers the
// webhook-first path: the mapping is created before the full thread read, so a
// failed read must leave the marker for the next incremental poll.
func TestSyncIssueByNumberPersistsBackfillMarkerWhenInlineThreadFails(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	updatedAt := time.Now().UTC().Truncate(time.Second)
	issue := Issue{
		ID:        1,
		Number:    1,
		Title:     "webhook-first issue",
		State:     "open",
		URL:       "https://forgejo.test/acme/widget/issues/1",
		CreatedAt: updatedAt,
		UpdatedAt: updatedAt,
	}
	fake := &repoCommentFakeProvider{
		issues:         []Issue{issue},
		issueByNumber:  map[int]Issue{1: issue},
		threadsByIssue: map[int][]IssueComment{1: {{ID: 600, Body: "old comment", User: User{Username: "alice"}, UpdatedAt: updatedAt}}},
		threadErr:      errors.New("thread fetch failed"),
	}
	service := NewIssueSyncService(tdb.Database, nil)

	err := service.syncIssue(t.Context(), fake, config, "acme", "widget", &issue, true, false, true)
	if err == nil {
		t.Fatal("syncIssue succeeded despite the failed inline thread read")
	}

	var pending bool
	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read backfill marker: %v", err)
	}
	if !pending {
		t.Fatal("webhook-first mapping did not persist a pending backfill marker")
	}

	fake.threadErr = nil
	if err := service.syncIssue(t.Context(), fake, config, "acme", "widget", &issue, true, false, true); err != nil {
		t.Fatalf("inline thread retry: %v", err)
	}
	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read backfill marker after retry: %v", err)
	}
	if pending {
		t.Fatal("successful inline thread read did not clear the marker")
	}
}

// TestPendingBackfillRespectsCurrentLabelFilter covers a marker left by a
// failed thread fetch after the config's filter narrowed. The retry must not
// import the excluded issue's comments, and the marker stays for a later run.
func TestPendingBackfillRespectsCurrentLabelFilter(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	updatedAt := time.Now().UTC().Truncate(time.Second)
	issues := seedTrackedIssues(t, tdb, 1, updatedAt)
	if _, err := tdb.Exec(
		"UPDATE issue_sync_items SET comment_backfill_pending = true WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	); err != nil {
		t.Fatalf("mark pending backfill: %v", err)
	}
	config.FilterLabels = `["keep"]`

	excluded := issues[0]
	fake := &repoCommentFakeProvider{
		issues:        []Issue{excluded},
		issueByNumber: map[int]Issue{1: excluded},
		threadsByIssue: map[int][]IssueComment{
			1: {{ID: 700, Body: "excluded discussion", User: User{Username: "alice"}, UpdatedAt: updatedAt}},
		},
	}
	service := NewIssueSyncService(tdb.Database, nil)
	if err := service.backfillPendingIssueComments(t.Context(), fake, config, "acme", "widget", nil); err != nil {
		t.Fatalf("backfill pending comments: %v", err)
	}
	if got := commentCount(t, tdb); got != 0 {
		t.Fatalf("comments = %d, want the filtered issue's thread excluded", got)
	}
	var pending bool
	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if !pending {
		t.Fatal("ineligible pending backfill was not kept for a later run")
	}
}

// TestPendingBackfillRetiresADeletedIssue covers a mapping whose remote issue
// was deleted after an earlier thread failure. The missing issue must retire
// the pending work instead of failing the run forever and stalling the
// repository checkpoint.
func TestPendingBackfillRetiresADeletedIssue(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	updatedAt := time.Now().UTC().Truncate(time.Second)
	seedTrackedIssues(t, tdb, 1, updatedAt)
	if _, err := tdb.Exec(
		"UPDATE issue_sync_items SET comment_backfill_pending = true WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	); err != nil {
		t.Fatalf("mark pending backfill: %v", err)
	}
	fake := &repoCommentFakeProvider{
		issueByNumber: map[int]Issue{},
	}
	service := NewIssueSyncService(tdb.Database, nil)
	if err := service.backfillPendingIssueComments(t.Context(), fake, config, "acme", "widget", nil); err != nil {
		t.Fatalf("deleted issue should retire its backfill without failing the run: %v", err)
	}
	var pending bool
	if err := tdb.QueryRow(
		"SELECT comment_backfill_pending FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = 1",
		config.ID,
	).Scan(&pending); err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if pending {
		t.Fatal("deleted issue kept its pending backfill marker")
	}
	if got := commentCount(t, tdb); got != 0 {
		t.Fatalf("comments = %d, want none for a deleted issue", got)
	}
}
