//go:build test

package events

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/testutils"
)

// TestStatsFilteredKeepsZeroDeliveryConsumers pins the diagnostics contract the
// specialized queries must preserve: a configured consumer with no deliveries
// still appears, in both the unscoped and workspace-scoped reads.
func TestStatsFilteredKeepsZeroDeliveryConsumers(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	store := NewStore(tdb.DB)
	configureConsumer(t, store, "projection.items", "item.changed")
	configureConsumer(t, store, "email_replies.comments.v1", "item.comment_created")

	workspaceID := 77
	input := testEvent("item", "1", "item.changed")
	input.WorkspaceID = &workspaceID
	appendEvent(t, store, input)
	reconcile(t, store, 1)

	now := time.Now().UTC().Add(time.Minute)
	unscoped, err := store.StatsFiltered(ctx, DiagnosticsFilter{ConsumerKey: "email_replies.comments.v1"}, now)
	if err != nil {
		t.Fatalf("unscoped StatsFiltered: %v", err)
	}
	if len(unscoped) != 1 || unscoped[0].ConsumerKey != "email_replies.comments.v1" {
		t.Fatalf("unscoped stats = %+v, want the zero-delivery consumer", unscoped)
	}
	if unscoped[0].Pending != 0 || unscoped[0].Completed != 0 || unscoped[0].Failed != 0 {
		t.Fatalf("zero-delivery consumer counted work: %+v", unscoped[0])
	}

	scoped, err := store.StatsFiltered(ctx, DiagnosticsFilter{
		ConsumerKey: "email_replies.comments.v1",
		WorkspaceID: &workspaceID,
	}, now)
	if err != nil {
		t.Fatalf("scoped StatsFiltered: %v", err)
	}
	if len(scoped) != 1 || scoped[0].ConsumerKey != "email_replies.comments.v1" {
		t.Fatalf("scoped stats = %+v, want the zero-delivery consumer", scoped)
	}
}

// TestStatsFilteredConsumerScanStaysBounded is the WI-2291 regression guard:
// filtering diagnostics to one consumer must not materialize every retained
// delivery and join every event. The unscoped query drives from the consumer
// table and reaches events by primary key.
func TestStatsFilteredConsumerScanStaysBounded(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	base := tdb.DB
	store := NewStore(base)
	configureConsumer(t, store, "projection.items", "item.changed")
	configureConsumer(t, store, "email_replies.comments.v1", "item.comment_created")

	tx, err := base.Begin()
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	const rows = 4000
	for i := 0; i < rows; i++ {
		var eventID int
		if err := tx.QueryRowWrite(`
			INSERT INTO domain_events (
				event_key, workspace_id, aggregate_type, aggregate_id, aggregate_sequence,
				event_type, payload_version, occurred_at, actor_kind, source_kind, payload
			) VALUES (?, 1, 'item', ?, ?, 'item.changed', 1, CURRENT_TIMESTAMP, 'system', 'test', '{}')
			RETURNING id
		`, fmt.Sprintf("stats-%d", i), fmt.Sprintf("%d", i), i+1).Scan(&eventID); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed event %d: %v", i, err)
		}
		if _, err := tx.Exec(`
			INSERT INTO domain_event_deliveries (event_id, consumer_key, state, next_attempt_at)
			VALUES (?, 'projection.items', 'pending', ?)
		`, eventID, time.Now().Add(-time.Hour)); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed delivery %d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
	if _, err := base.Exec(`ANALYZE`); err != nil {
		t.Fatalf("ANALYZE: %v", err)
	}

	counting := testutils.CountQueries(base)
	now := time.Now().UTC()
	if _, err := NewStore(counting).StatsFiltered(context.Background(), DiagnosticsFilter{
		ConsumerKey: "email_replies.comments.v1",
	}, now); err != nil {
		t.Fatalf("StatsFiltered: %v", err)
	}
	texts := counting.QueryTexts()
	if len(texts) == 0 {
		t.Fatal("no stats query recorded")
	}
	query := texts[len(texts)-1]
	if strings.Contains(query, "LEFT JOIN (") {
		t.Fatalf("unscoped stats still materializes a delivery set:\n%s", query)
	}

	assertEventPlanAvoidsTableScan(t, base, "domain_events", query, now, now, "email_replies.comments.v1", "email_replies.comments.v1")

	// Workspace-scoped plus consumer must also bound the scan: the explicit
	// equality predicate lets the planner seek that consumer's deliveries
	// instead of scanning the workspace's event history.
	workspaceID := 1
	counting.ResetQueries()
	if _, err := NewStore(counting).StatsFiltered(context.Background(), DiagnosticsFilter{
		ConsumerKey: "email_replies.comments.v1",
		WorkspaceID: &workspaceID,
	}, now); err != nil {
		t.Fatalf("scoped StatsFiltered: %v", err)
	}
	scopedTexts := counting.QueryTexts()
	scopedQuery := scopedTexts[len(scopedTexts)-1]
	if strings.Contains(scopedQuery, "(? = '' OR queued.consumer_key = ?)") {
		t.Fatalf("scoped stats keeps the generic consumer predicate:\n%s", scopedQuery)
	}
	// The event join must be driven by the consumer's deliveries, not by
	// scanning the workspace's event history under the queued_event alias.
	assertEventPlanAvoidsTableScan(t, base, "queued_event", scopedQuery, now, now, workspaceID, "email_replies.comments.v1", "email_replies.comments.v1", "email_replies.comments.v1")
	scopedPlan := captureEventPlan(t, base, scopedQuery, now, now, workspaceID, "email_replies.comments.v1", "email_replies.comments.v1", "email_replies.comments.v1")
	if base.GetDriverName() == "postgres" {
		if !strings.Contains(scopedPlan, "domain_events_pkey") {
			t.Fatalf("scoped stats does not look events up by primary key:\n%s", scopedPlan)
		}
	} else if !strings.Contains(scopedPlan, "SEARCH queued_event USING INTEGER PRIMARY KEY") {
		t.Fatalf("scoped stats does not look events up by primary key:\n%s", scopedPlan)
	}
}
