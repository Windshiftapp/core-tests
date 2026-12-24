//go:build test

package repository_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

// recordingHistoryWriter records every statement a history write issues and
// delegates it to the real writer, so a test can count INSERTs without losing
// database behavior.
type recordingHistoryWriter struct {
	inner  repository.HistoryWriter
	writes []string
}

func (w *recordingHistoryWriter) ExecWrite(query string, args ...any) (sql.Result, error) {
	w.writes = append(w.writes, query)
	return w.inner.ExecWrite(query, args...)
}

// fakeHistoryWriter accepts statements without a database. Use it only with
// field names that do not touch milestone activity.
type fakeHistoryWriter struct {
	writes []string
}

func (w *fakeHistoryWriter) ExecWrite(query string, args ...any) (sql.Result, error) {
	w.writes = append(w.writes, query)
	return nil, nil
}

func countHistoryInserts(writes []string) int {
	inserts := 0
	for _, write := range writes {
		if strings.Contains(write, "INSERT INTO item_history") {
			inserts++
		}
	}
	return inserts
}

func seedHistoryItem(t *testing.T) (*testutils.TestDB, testutils.TestDataSet, int) {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	itemID, err := factory.NewTestFactory(tdb.GetDatabase()).CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID, StatusID: &data.StatusID, PriorityID: &data.PriorityID, CreatorID: &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	if _, err := tdb.ExecWrite(`DELETE FROM item_history WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("clear creation history: %v", err)
	}
	return tdb, data, itemID
}

// A creation-shaped batch writes every row in one INSERT and keeps the row
// order, so the feed still reads back the same sequence as one INSERT per row.
func TestRecordHistoryBatchWritesCreationBatchInOneInsert(t *testing.T) {
	tdb, data, itemID := seedHistoryItem(t)
	changedAt := time.Date(2020, time.March, 4, 5, 6, 7, 0, time.UTC)

	entries := []repository.HistoryEntry{
		{ItemID: itemID, UserID: data.UserID, FieldName: "title", OldValue: "", NewValue: "RC1 item", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "description", OldValueNull: true, NewValue: "RC1 description", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "item_type_id", NewValue: "3", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "status_id", NewValue: "5", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "priority_id", NewValue: "2", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "assignee_id", NewValue: "1", ChangedAt: changedAt},
		{ItemID: itemID, ActorKind: repository.HistoryActorSystem, FieldName: "workspace_id", NewValue: "1", ChangedAt: changedAt},
	}

	writer := &recordingHistoryWriter{inner: tdb.GetDatabase()}
	if err := repository.NewItemRepository(tdb.GetDatabase()).RecordHistoryBatch(writer, entries); err != nil {
		t.Fatalf("RecordHistoryBatch: %v", err)
	}
	if inserts := countHistoryInserts(writer.writes); inserts != 1 {
		t.Fatalf("history INSERT statements = %d, want 1 for %d rows", inserts, len(entries))
	}
	if len(writer.writes) != 1 {
		t.Fatalf("statements = %d, want only the history INSERT", len(writer.writes))
	}

	rows, err := tdb.Query(`
		SELECT field_name, old_value, new_value, actor_kind, user_id
		FROM item_history
		WHERE item_id = ?
		ORDER BY id
	`, itemID)
	if err != nil {
		t.Fatalf("query history: %v", err)
	}
	defer rows.Close()
	var fields []string
	for rows.Next() {
		var field, newValue, actorKind string
		var oldValue sql.NullString
		var userID sql.NullInt64
		if err := rows.Scan(&field, &oldValue, &newValue, &actorKind, &userID); err != nil {
			t.Fatalf("scan history: %v", err)
		}
		fields = append(fields, field)
		switch field {
		case "description":
			if oldValue.Valid {
				t.Fatalf("description old_value = %q, want SQL NULL", oldValue.String)
			}
		case "workspace_id":
			if actorKind != repository.HistoryActorSystem || userID.Valid {
				t.Fatalf("workspace_id actor = %q user = %v, want system with no user", actorKind, userID)
			}
		default:
			if actorKind != repository.HistoryActorUser || !userID.Valid || int(userID.Int64) != data.UserID {
				t.Fatalf("%s actor = %q user = %v, want user %d", field, actorKind, userID, data.UserID)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate history: %v", err)
	}
	want := []string{"title", "description", "item_type_id", "status_id", "priority_id", "assignee_id", "workspace_id"}
	if strings.Join(fields, ",") != strings.Join(want, ",") {
		t.Fatalf("history order = %v, want %v", fields, want)
	}
}

// Actor, NULL, source and run provenance stay per-row when several rows share
// one INSERT.
func TestRecordHistoryBatchPreservesActorAndNullEncoding(t *testing.T) {
	tdb, data, itemID := seedHistoryItem(t)
	portalCustomerID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO portal_customers (name, email) VALUES ('Portal Requester', 'portal-batch@example.com')
	`)
	agentRunID := 4242
	changedAt := time.Date(2021, time.April, 5, 6, 7, 8, 0, time.UTC)

	writer := &recordingHistoryWriter{inner: tdb.GetDatabase()}
	err := repository.NewItemRepository(tdb.GetDatabase()).RecordHistoryBatch(writer, []repository.HistoryEntry{
		{ItemID: itemID, UserID: data.UserID, FieldName: "title", OldValue: "old", NewValue: "new", ChangedAt: changedAt,
			Source: "mcp", AgentRunID: &agentRunID},
		{ItemID: itemID, ActorKind: repository.HistoryActorPortalCustomer, ActorPortalCustomerID: &portalCustomerID,
			FieldName: "description", OldValueNull: true, NewValue: "portal", ChangedAt: changedAt},
		{ItemID: itemID, ActorKind: repository.HistoryActorSystem, FieldName: "priority_id",
			OldValue: "1", NewValue: "2", ChangedAt: changedAt},
	})
	if err != nil {
		t.Fatalf("RecordHistoryBatch: %v", err)
	}
	if inserts := countHistoryInserts(writer.writes); inserts != 1 {
		t.Fatalf("history INSERT statements = %d, want 1", inserts)
	}

	var actorKind string
	var userID, actorCustomerID, rowAgentRunID sql.NullInt64
	var oldValue, source sql.NullString
	if err := tdb.QueryRow(`
		SELECT actor_kind, user_id, actor_portal_customer_id, agent_run_id, old_value, source
		FROM item_history WHERE item_id = ? AND field_name = 'title'
	`, itemID).Scan(&actorKind, &userID, &actorCustomerID, &rowAgentRunID, &oldValue, &source); err != nil {
		t.Fatalf("scan user row: %v", err)
	}
	if actorKind != repository.HistoryActorUser || !userID.Valid || int(userID.Int64) != data.UserID || actorCustomerID.Valid {
		t.Fatalf("user row actor = %q user = %v customer = %v", actorKind, userID, actorCustomerID)
	}
	if !source.Valid || source.String != "mcp" || !rowAgentRunID.Valid || rowAgentRunID.Int64 != int64(agentRunID) {
		t.Fatalf("user row source = %v run = %v, want mcp/%d", source, rowAgentRunID, agentRunID)
	}

	if err := tdb.QueryRow(`
		SELECT actor_kind, user_id, actor_portal_customer_id, old_value, source
		FROM item_history WHERE item_id = ? AND field_name = 'description'
	`, itemID).Scan(&actorKind, &userID, &actorCustomerID, &oldValue, &source); err != nil {
		t.Fatalf("scan portal row: %v", err)
	}
	if actorKind != repository.HistoryActorPortalCustomer || userID.Valid ||
		!actorCustomerID.Valid || actorCustomerID.Int64 != int64(portalCustomerID) {
		t.Fatalf("portal row actor = %q user = %v customer = %v", actorKind, userID, actorCustomerID)
	}
	if oldValue.Valid || source.Valid {
		t.Fatalf("portal row old = %v source = %v, want NULL", oldValue, source)
	}

	if err := tdb.QueryRow(`
		SELECT actor_kind, user_id, actor_portal_customer_id, source
		FROM item_history WHERE item_id = ? AND field_name = 'priority_id'
	`, itemID).Scan(&actorKind, &userID, &actorCustomerID, &source); err != nil {
		t.Fatalf("scan system row: %v", err)
	}
	if actorKind != repository.HistoryActorSystem || userID.Valid || actorCustomerID.Valid || source.Valid {
		t.Fatalf("system row actor = %q user = %v customer = %v source = %v", actorKind, userID, actorCustomerID, source)
	}
}

// A batch above the bind-parameter limit splits into additional INSERTs while
// keeping every row.
func TestRecordHistoryBatchChunksLargeBatches(t *testing.T) {
	writer := &fakeHistoryWriter{}
	entries := make([]repository.HistoryEntry, 0, 501)
	for i := range 501 {
		entries = append(entries, repository.HistoryEntry{
			ItemID: 1, FieldName: "title", NewValue: strings.Repeat("x", i%3), ChangedAt: time.Unix(int64(i), 0).UTC(),
		})
	}
	if err := repository.NewItemRepository(nil).RecordHistoryBatch(writer, entries); err != nil {
		t.Fatalf("RecordHistoryBatch: %v", err)
	}
	if len(writer.writes) != 2 {
		t.Fatalf("statements = %d, want 2", len(writer.writes))
	}
	if rows := strings.Count(writer.writes[0], "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"); rows != 500 {
		t.Fatalf("first INSERT rows = %d, want 500", rows)
	}
	if rows := strings.Count(writer.writes[1], "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"); rows != 1 {
		t.Fatalf("second INSERT rows = %d, want 1", rows)
	}
	for n, want := range map[int]int{0: 0, 1: 1, 500: 1, 501: 2} {
		if got := repository.HistoryInsertStatements(n); got != want {
			t.Fatalf("HistoryInsertStatements(%d) = %d, want %d", n, got, want)
		}
	}
}

// A chunk boundary that fails in the second INSERT rolls the whole caller
// transaction back, so none of the first chunk's rows survive.
func TestRecordHistoryBatchChunkFailureRollsBackFirstChunk(t *testing.T) {
	tdb, data, itemID := seedHistoryItem(t)
	changedAt := time.Date(2023, time.June, 7, 8, 9, 10, 0, time.UTC)
	entries := make([]repository.HistoryEntry, 0, 501)
	for i := range 500 {
		entries = append(entries, repository.HistoryEntry{
			ItemID: itemID, UserID: data.UserID, FieldName: "title",
			NewValue: fmt.Sprintf("batch %d", i), ChangedAt: changedAt,
		})
	}
	// The second chunk fails its item foreign key after the first chunk has
	// already bound 5,000 parameters and inserted 500 rows.
	entries = append(entries, repository.HistoryEntry{
		ItemID: 1 << 30, UserID: data.UserID, FieldName: "title", NewValue: "orphan", ChangedAt: changedAt,
	})

	tx, err := tdb.GetDatabase().Begin()
	if err != nil {
		t.Fatalf("begin transaction: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	writer := &recordingHistoryWriter{inner: tx}
	err = repository.NewItemRepository(tdb.GetDatabase()).RecordHistoryBatch(writer, entries)
	if err == nil {
		t.Fatal("RecordHistoryBatch: want foreign key failure in the second chunk")
	}
	if inserts := countHistoryInserts(writer.writes); inserts != 2 {
		t.Fatalf("history INSERT attempts = %d, want 2 before the failure", inserts)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback transaction: %v", err)
	}

	var remaining int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id = ?`, itemID).Scan(&remaining); err != nil {
		t.Fatalf("count history after rollback: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("history rows after rollback = %d, want 0", remaining)
	}
}

// Milestone activity still follows each history row after the batched INSERT.
func TestRecordHistoryBatchKeepsMilestoneActivity(t *testing.T) {
	tdb, data, itemID := seedHistoryItem(t)
	milestoneIDs := []int{
		testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO milestones (workspace_id, name, is_global) VALUES (?, 'One', false)`, data.WorkspaceID),
		testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO milestones (workspace_id, name, is_global) VALUES (?, 'Two', false)`, data.WorkspaceID),
		testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO milestones (workspace_id, name, is_global) VALUES (?, 'Three', false)`, data.WorkspaceID),
		testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO milestones (workspace_id, name, is_global) VALUES (?, 'Four', false)`, data.WorkspaceID),
	}
	// The status-change row bumps the milestones the item belongs to; keep it
	// on milestone four so the milestones row cannot explain it.
	if _, err := tdb.ExecWrite(`INSERT INTO item_milestones (item_id, milestone_id) VALUES (?, ?)`, itemID, milestoneIDs[3]); err != nil {
		t.Fatalf("attach milestone: %v", err)
	}
	changedAt := time.Date(2022, time.May, 6, 7, 8, 9, 0, time.UTC)

	writer := &recordingHistoryWriter{inner: tdb.GetDatabase()}
	err := repository.NewItemRepository(tdb.GetDatabase()).RecordHistoryBatch(writer, []repository.HistoryEntry{
		{ItemID: itemID, UserID: data.UserID, FieldName: "milestones", OldValue: "1,2", NewValue: "2,3", ChangedAt: changedAt},
		{ItemID: itemID, UserID: data.UserID, FieldName: "status_id", OldValue: "5", NewValue: "6", ChangedAt: changedAt},
	})
	if err != nil {
		t.Fatalf("RecordHistoryBatch: %v", err)
	}
	if inserts := countHistoryInserts(writer.writes); inserts != 1 {
		t.Fatalf("history INSERT statements = %d, want 1", inserts)
	}

	rows, err := tdb.Query(`SELECT id FROM milestones WHERE last_activity_at IS NOT NULL ORDER BY id`)
	if err != nil {
		t.Fatalf("query milestone activity: %v", err)
	}
	defer rows.Close()
	var touched []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan milestone activity: %v", err)
		}
		touched = append(touched, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate milestone activity: %v", err)
	}
	want := []int{milestoneIDs[0], milestoneIDs[2], milestoneIDs[3]}
	if len(touched) != len(want) {
		t.Fatalf("touched milestones = %v, want %v", touched, want)
	}
	for i := range want {
		if touched[i] != want[i] {
			t.Fatalf("touched milestones = %v, want %v", touched, want)
		}
	}
}
