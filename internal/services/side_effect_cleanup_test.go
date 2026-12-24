//go:build test

package services

import (
	"context"
	"fmt"
	"testing"

	"windshift/internal/database"
	"windshift/internal/events"
	"windshift/internal/testutils"
)

func insertConsumer(t *testing.T, db database.Database, key string, active bool) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO domain_event_consumers (consumer_key, handler_version, is_active, start_event_id) VALUES (?, 1, ?, 1)`, key, active); err != nil {
		t.Fatalf("insert consumer %s: %v", key, err)
	}
}

func insertDomainEvent(t *testing.T, db database.Database, key string, sequence int) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRowWrite(`
		INSERT INTO domain_events (
			event_key, aggregate_type, aggregate_id, aggregate_sequence,
			event_type, payload_version, occurred_at, actor_kind, source_kind, payload
		) VALUES (?, 'item', '1', ?, 'item.updated', 1, CURRENT_TIMESTAMP, 'user', 'api', '{}')
		RETURNING id`, key, sequence).Scan(&id); err != nil {
		t.Fatalf("insert event %s: %v", key, err)
	}
	return id
}

func insertDelivery(t *testing.T, db database.Database, eventID int64, key, state string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO domain_event_deliveries (event_id, consumer_key, state) VALUES (?, ?, ?)`, eventID, key, state); err != nil {
		t.Fatalf("insert delivery: %v", err)
	}
}

func countCleanupRows(t *testing.T, db database.Database, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return count
}

func TestRunRetiredCleanupRemovesOnlyRetiredWork(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	retired := RetiredConsumerKeys()[0]
	retained := "email_replies.comments.v1"
	insertConsumer(t, db, retired, false)
	insertConsumer(t, db, retained, true)
	eventID := insertDomainEvent(t, db, "evt-1", 1)
	insertDelivery(t, db, eventID, retired, "failed")
	insertDelivery(t, db, eventID, retained, "pending")
	if _, err := db.Exec(`INSERT INTO action_event_batches (event_key, event_id, consumer_key, workspace_id, trigger_event) VALUES ('batch-1', ?, ?, 1, 'item.updated')`, eventID, retired); err != nil {
		t.Fatalf("insert batch: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO action_event_targets (event_key, action_id, state) VALUES ('batch-1', 5, 'pending')`); err != nil {
		t.Fatalf("insert target: %v", err)
	}

	summary, err := SummarizeRetiredBacklog(context.Background(), db, []string{retired})
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if summary.DeliveriesByState["failed"] != 1 || summary.FrozenBatches != 1 || summary.FrozenTargets != 1 {
		t.Fatalf("summary = %+v", summary)
	}

	result, err := RunRetiredCleanup(context.Background(), db, []string{retired}, RetiredCleanupOptions{BatchSize: 100, MaxBatches: 5})
	if err != nil {
		t.Fatalf("RunRetiredCleanup: %v", err)
	}
	if result.DeliveriesDeleted != 1 || result.BatchesDeleted != 1 || result.Exhausted {
		t.Fatalf("result = %+v", result)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM domain_event_deliveries WHERE consumer_key = ?`, retired); got != 0 {
		t.Fatalf("retired deliveries = %d, want 0", got)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM domain_event_deliveries WHERE consumer_key = ?`, retained); got != 1 {
		t.Fatalf("retained deliveries = %d, want 1", got)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM action_event_batches WHERE consumer_key = ?`, retired); got != 0 {
		t.Fatalf("retired batches = %d, want 0", got)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM action_event_targets`); got != 0 {
		t.Fatalf("frozen targets = %d, want 0", got)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM domain_events WHERE id = ?`, eventID); got != 1 {
		t.Fatalf("canonical event removed: %d, want 1", got)
	}
}

func TestRunRetiredCleanupResumesAcrossBatches(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	retired := RetiredConsumerKeys()[1]
	insertConsumer(t, db, retired, false)
	for i := 1; i <= 3; i++ {
		eventID := insertDomainEvent(t, db, fmt.Sprintf("evt-%d", i), i)
		insertDelivery(t, db, eventID, retired, "pending")
	}

	first, err := RunRetiredCleanup(context.Background(), db, []string{retired}, RetiredCleanupOptions{BatchSize: 1, MaxBatches: 2})
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if first.DeliveriesDeleted != 2 || !first.Exhausted {
		t.Fatalf("first pass = %+v, want 2 deleted and exhausted", first)
	}

	second, err := RunRetiredCleanup(context.Background(), db, []string{retired}, RetiredCleanupOptions{BatchSize: 1, MaxBatches: 2})
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if second.DeliveriesDeleted != 1 || second.Exhausted {
		t.Fatalf("second pass = %+v, want 1 deleted and drained", second)
	}
	if got := countCleanupRows(t, db, `SELECT COUNT(*) FROM domain_event_deliveries WHERE consumer_key = ?`, retired); got != 0 {
		t.Fatalf("remaining deliveries = %d, want 0", got)
	}
}

func TestDeactivateRetiredConsumersStopsClaims(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	store := events.NewStore(db)
	retired := RetiredConsumerKeys()[0]
	if err := store.ConfigureConsumer(context.Background(), events.Consumer{
		Key: retired, HandlerVersion: 1, Active: true, StartEventID: 1, EventTypes: []string{"item.updated"},
	}); err != nil {
		t.Fatalf("ConfigureConsumer: %v", err)
	}

	if err := DeactivateRetiredConsumers(context.Background(), store); err != nil {
		t.Fatalf("DeactivateRetiredConsumers: %v", err)
	}
	active, err := store.ActiveConsumerKeys(context.Background())
	if err != nil {
		t.Fatalf("ActiveConsumerKeys: %v", err)
	}
	for _, key := range active {
		if key == retired {
			t.Fatalf("retired consumer %s is still active", retired)
		}
	}
}
