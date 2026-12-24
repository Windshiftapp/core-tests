//go:build test

package database_test

import (
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestIntakeBackfillWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: testutils.IsPostgres()}
	// This migration predates the workspace/portal reshape. Retain the real
	// schema and restore only the two legacy columns its insert writes.
	for _, query := range []string{
		`ALTER TABLE intakes ADD COLUMN target_type TEXT`,
		`ALTER TABLE intakes ADD COLUMN target_id INTEGER`,
	} {
		if _, err := db.ExecWrite(query); err != nil {
			t.Fatal(err)
		}
	}
	mailbox := testutils.InsertID(t, db, `INSERT INTO channels (name, type, direction, status, config) VALUES ('Legacy', 'email', 'inbound', 'enabled', '{"email_workspace_id":42,"email_mailbox":"Support","email_mark_as_read":true}')`)
	if _, err := db.ExecWrite(`INSERT INTO email_channel_state (channel_id, last_uid, uid_validity) VALUES (?, 17, 23)`, mailbox); err != nil {
		t.Fatal(err)
	}
	if err := database.BackfillIntakesForConnectionTest(db); err != nil {
		t.Fatal(err)
	}
	var folder, target, disposition string
	var targetID, lastUID, validity int
	if err := db.QueryRow(`SELECT i.folder, i.target_type, i.target_id, i.processing_disposition, s.last_uid, s.uid_validity FROM intakes i JOIN email_intake_state s ON s.intake_id = i.id WHERE i.mailbox_id = ?`, mailbox).Scan(&folder, &target, &targetID, &disposition, &lastUID, &validity); err != nil {
		t.Fatal(err)
	}
	if folder != "Support" || target != "workspace" || targetID != 42 || disposition != "mark_read" || lastUID != 17 || validity != 23 {
		t.Fatalf("backfill = %q/%q/%d/%q/%d/%d", folder, target, targetID, disposition, lastUID, validity)
	}
}
