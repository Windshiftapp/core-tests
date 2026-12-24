//go:build test

package events

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func deliveryEventIDs(t *testing.T, store *Store, consumerKey string) []int64 {
	t.Helper()
	rows, err := store.db.Query(`SELECT event_id FROM domain_event_deliveries WHERE consumer_key = ? ORDER BY event_id`, consumerKey)
	if err != nil {
		t.Fatalf("query deliveries for %q: %v", consumerKey, err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan delivery: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate deliveries: %v", err)
	}
	return ids
}

// TestReconcileConsumerSkipsUnrelatedEventTypes covers WI-2285: a consumer
// subscribed to one event type must not scan unrelated history, and duplicate
// suppression must hold across passes.
func TestReconcileConsumerSkipsUnrelatedEventTypes(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	store := NewStore(tdb.DB)
	configureConsumer(t, store, "comments", "item.comment_created")

	for i := 0; i < 200; i++ {
		appendEvent(t, store, testEvent("item", fmt.Sprintf("u%d", i), "item.updated"))
	}
	firstComment := appendEvent(t, store, testEvent("item", "c1", "item.comment_created"))
	for i := 0; i < 200; i++ {
		appendEvent(t, store, testEvent("item", fmt.Sprintf("v%d", i), "item.updated"))
	}
	secondComment := appendEvent(t, store, testEvent("item", "c2", "item.comment_created"))

	created, err := store.reconcileConsumer(ctx, "comments", 0, time.Time{}, 100)
	if err != nil {
		t.Fatalf("reconcileConsumer() error = %v", err)
	}
	if created != 2 {
		t.Fatalf("reconcileConsumer() created %d, want 2", created)
	}
	ids := deliveryEventIDs(t, store, "comments")
	if len(ids) != 2 || ids[0] != firstComment.ID || ids[1] != secondComment.ID {
		t.Fatalf("deliveries = %v, want [%d %d]", ids, firstComment.ID, secondComment.ID)
	}

	created, err = store.reconcileConsumer(ctx, "comments", 0, time.Time{}, 100)
	if err != nil {
		t.Fatalf("second reconcileConsumer() error = %v", err)
	}
	if created != 0 {
		t.Fatalf("second reconcileConsumer() created %d, want 0", created)
	}
}

func TestReconcileConsumerWildcardMatchesEveryType(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	store := NewStore(tdb.DB)
	configureConsumer(t, store, "wildcard", "*")

	first := appendEvent(t, store, testEvent("item", "1", "item.updated"))
	second := appendEvent(t, store, testEvent("item", "2", "item.comment_created"))
	third := appendEvent(t, store, testEvent("asset", "3", "asset.created.v1"))

	created, err := store.reconcileConsumer(ctx, "wildcard", 0, time.Time{}, 100)
	if err != nil {
		t.Fatalf("reconcileConsumer() error = %v", err)
	}
	if created != 3 {
		t.Fatalf("reconcileConsumer() created %d, want 3", created)
	}
	ids := deliveryEventIDs(t, store, "wildcard")
	if len(ids) != 3 || ids[0] != first.ID || ids[1] != second.ID || ids[2] != third.ID {
		t.Fatalf("wildcard deliveries = %v, want [%d %d %d]", ids, first.ID, second.ID, third.ID)
	}
}

func TestReconcileConsumerHonorsStartEventID(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	store := NewStore(tdb.DB)

	before := appendEvent(t, store, testEvent("item", "1", "item.comment_created"))
	if err := store.ConfigureConsumer(ctx, Consumer{
		Key: "comments", HandlerVersion: 1, Active: true,
		StartEventID: before.ID + 1, EventTypes: []string{"item.comment_created"},
	}); err != nil {
		t.Fatalf("ConfigureConsumer() error = %v", err)
	}
	after := appendEvent(t, store, testEvent("item", "2", "item.comment_created"))

	created, err := store.reconcileConsumer(ctx, "comments", 0, time.Time{}, 100)
	if err != nil {
		t.Fatalf("reconcileConsumer() error = %v", err)
	}
	if created != 1 {
		t.Fatalf("reconcileConsumer() created %d, want 1", created)
	}
	ids := deliveryEventIDs(t, store, "comments")
	if len(ids) != 1 || ids[0] != after.ID {
		t.Fatalf("deliveries = %v, want [%d] (start id excludes %d)", ids, after.ID, before.ID)
	}
}

// TestReconcileConsumerSubscriptionPlanUsesTypeIndex asserts the rewritten
// statement seeks the (event_type, id) index instead of scanning domain_events
// for unrelated history.
func TestReconcileConsumerSubscriptionPlanUsesTypeIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.DB
	store := NewStore(db)
	configureConsumer(t, store, "comments", "item.comment_created")

	// The planner needs statistics to prefer the type index over a scan.
	for i := 0; i < 500; i++ {
		appendEvent(t, store, testEvent("item", fmt.Sprintf("seed-%d", i), "item.updated"))
	}
	appendEvent(t, store, testEvent("item", "seed-comment", "item.comment_created"))
	if _, err := db.Exec(`ANALYZE`); err != nil {
		t.Fatalf("ANALYZE: %v", err)
	}

	query := reconcileConsumerQuery(db.GetDriverName(), false, 1)
	plan := explainEventPlan(t, db, query, int64(0), "comments", "item.comment_created", 100)
	if !strings.Contains(plan, "idx_domain_events_type_id") {
		t.Fatalf("subscription plan does not use the type index:\n%s", plan)
	}
}

// TestReconcileUnrelatedHistoryMeasurement is the WI-2285 before/after probe.
// It logs the wall time to reconcile a fixture dominated by unrelated history;
// run it on the old and new trees and compare the logged duration.
func TestReconcileUnrelatedHistoryMeasurement(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.DB
	store := NewStore(db)
	configureConsumer(t, store, "comments", "item.comment_created")

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	const unrelated = 50000
	const matching = 50
	for i := 0; i < unrelated; i++ {
		if _, err := tx.Exec(`
			INSERT INTO domain_events (
				event_key, aggregate_type, aggregate_id, aggregate_sequence,
				event_type, payload_version, occurred_at, actor_kind, source_kind, payload
			) VALUES (?, 'item', ?, ?, 'item.updated', 1, CURRENT_TIMESTAMP, 'system', 'test', '{}')
		`, fmt.Sprintf("u-%d", i), fmt.Sprintf("%d", i), i+1); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed unrelated %d: %v", i, err)
		}
	}
	for i := 0; i < matching; i++ {
		if _, err := tx.Exec(`
			INSERT INTO domain_events (
				event_key, aggregate_type, aggregate_id, aggregate_sequence,
				event_type, payload_version, occurred_at, actor_kind, source_kind, payload
			) VALUES (?, 'item', ?, ?, 'item.comment_created', 1, CURRENT_TIMESTAMP, 'system', 'test', '{}')
		`, fmt.Sprintf("c-%d", i), fmt.Sprintf("c%d", i), i+1); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed comment %d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
	if _, err := db.Exec(`ANALYZE`); err != nil {
		t.Fatalf("ANALYZE: %v", err)
	}

	start := time.Now()
	var total int64
	for {
		created, err := store.reconcileConsumer(context.Background(), "comments", 0, time.Time{}, 100)
		if err != nil {
			t.Fatalf("reconcileConsumer() error = %v", err)
		}
		total += created
		if created < 100 {
			break
		}
	}
	elapsed := time.Since(start)
	t.Logf("reconcile %d unrelated + %d matching events: %s (created %d)", unrelated, matching, elapsed, total)
	if total != matching {
		t.Fatalf("created %d deliveries, want %d", total, matching)
	}
}

// explainEventPlan renders the planner's plan for a query on either dialect.
func explainEventPlan(t *testing.T, db database.Database, query string, args ...any) string {
	t.Helper()
	var sqlQuery string
	if db.GetDriverName() == "postgres" {
		sqlQuery = "EXPLAIN " + pgPlaceholders(query)
	} else {
		sqlQuery = "EXPLAIN QUERY PLAN " + query
	}
	var lines []string
	if db.GetDriverName() == "postgres" {
		conn, err := db.GetDB().Conn(context.Background())
		if err != nil {
			t.Fatalf("acquire plan connection: %v", err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.ExecContext(context.Background(), "SET enable_seqscan = off"); err != nil {
			t.Fatalf("disable sequential scans: %v", err)
		}
		rows, err := conn.QueryContext(context.Background(), sqlQuery, args...)
		if err != nil {
			t.Fatalf("explain event query: %v\nquery: %s", err, sqlQuery)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatalf("scan postgres plan: %v", err)
			}
			lines = append(lines, line)
		}
	} else {
		rows, err := db.Query(sqlQuery, args...)
		if err != nil {
			t.Fatalf("explain event query: %v\nquery: %s", err, sqlQuery)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id, parent, notUsed int
			var detail string
			if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
				t.Fatalf("scan sqlite plan: %v", err)
			}
			lines = append(lines, detail)
		}
	}
	return strings.Join(lines, "\n")
}
