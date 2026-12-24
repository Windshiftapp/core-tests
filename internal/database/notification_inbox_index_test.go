//go:build test

package database_test

import (
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestNotificationInboxTimelineIndex(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	assertInboxTimelineIndex(t, tdb.GetDatabase())
}

func TestNotificationInboxTimelineIndexUpgrade(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	if _, err := db.Exec(`DROP INDEX idx_notifications_user_timestamp_id`); err != nil {
		t.Fatal(err)
	}
	if db.GetDriverName() == "sqlite" {
		if _, err := db.Exec(`CREATE INDEX idx_notifications_user_timestamp_id ON notifications(user_id, timestamp DESC, id DESC)`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = ?`, "20261215_notification_inbox_utc_timeline_index"); err != nil {
		t.Fatal(err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	assertInboxTimelineIndex(t, db)
}

func assertInboxTimelineIndex(t *testing.T, db database.Database) {
	t.Helper()
	if !indexExists(t, db, "idx_notifications_user_timestamp_id") {
		t.Fatal("idx_notifications_user_timestamp_id is missing after schema init")
	}
	var definition string
	if db.GetDriverName() == "postgres" {
		if err := db.QueryRow(
			`SELECT indexdef FROM pg_indexes WHERE indexname = 'idx_notifications_user_timestamp_id'`,
		).Scan(&definition); err != nil {
			t.Fatalf("read index definition: %v", err)
		}
	} else {
		if err := db.QueryRow(
			`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_notifications_user_timestamp_id'`,
		).Scan(&definition); err != nil {
			t.Fatalf("read index definition: %v", err)
		}
	}
	normalized := strings.ReplaceAll(strings.ToLower(definition), "\"", "")
	timeKey := "timestamp desc"
	if db.GetDriverName() == "sqlite" {
		timeKey = "replace(timestamp, '+00:00', '') desc"
	}
	for _, want := range []string{"user_id", timeKey, "id desc"} {
		if !strings.Contains(normalized, want) {
			t.Fatalf("index definition missing %q: %s", want, definition)
		}
	}
}
