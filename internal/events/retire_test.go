//go:build test

package events_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"windshift/internal/events"
	"windshift/internal/testutils"
)

func TestReplayRejectsRetiredConsumer(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	store := events.NewStore(db)
	retired := "notifications.items.v1"
	surviving := "email_replies.comments.v1"
	events.SetRetiredConsumers([]string{retired})
	t.Cleanup(func() { events.SetRetiredConsumers(nil) })

	for _, key := range []string{retired, surviving} {
		if _, err := db.Exec(`INSERT INTO domain_event_consumers (consumer_key, handler_version, is_active, start_event_id) VALUES (?, 1, false, 1)`, key); err != nil {
			t.Fatalf("insert consumer %s: %v", key, err)
		}
	}
	var eventID int64
	if err := db.QueryRowWrite(`
		INSERT INTO domain_events (
			event_key, aggregate_type, aggregate_id, aggregate_sequence,
			event_type, payload_version, occurred_at, actor_kind, source_kind, payload
		) VALUES ('evt-replay-1', 'item', '1', 1, 'item.updated', 1, CURRENT_TIMESTAMP, 'user', 'api', '{}')
		RETURNING id`).Scan(&eventID); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	for _, key := range []string{retired, surviving} {
		if _, err := db.Exec(`INSERT INTO domain_event_deliveries (event_id, consumer_key, state) VALUES (?, ?, 'failed')`, eventID, key); err != nil {
			t.Fatalf("insert failed delivery %s: %v", key, err)
		}
	}

	operator := events.Operator{Kind: "user", Ref: "1"}
	now := time.Now().UTC()

	err := store.Replay(context.Background(), eventID, retired, operator, "retry abandoned work", now)
	if !errors.Is(err, events.ErrConsumerRetired) {
		t.Fatalf("Replay retired = %v, want ErrConsumerRetired", err)
	}
	var retiredState string
	if err := db.QueryRow(`SELECT state FROM domain_event_deliveries WHERE event_id = ? AND consumer_key = ?`, eventID, retired).Scan(&retiredState); err != nil {
		t.Fatalf("load retired delivery: %v", err)
	}
	if retiredState != "failed" {
		t.Fatalf("retired delivery state = %q, want failed (unchanged)", retiredState)
	}

	if err := store.Replay(context.Background(), eventID, surviving, operator, "retry", now); err != nil {
		t.Fatalf("Replay surviving = %v", err)
	}
	var survivingState string
	if err := db.QueryRow(`SELECT state FROM domain_event_deliveries WHERE event_id = ? AND consumer_key = ?`, eventID, surviving).Scan(&survivingState); err != nil {
		t.Fatalf("load surviving delivery: %v", err)
	}
	if survivingState != "retry" {
		t.Fatalf("surviving delivery state = %q, want retry", survivingState)
	}
}
