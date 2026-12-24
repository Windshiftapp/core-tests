//go:build test

package services

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// writeCountingDB records statements written through the database and its
// transactions, so a service test can show a batched write issued one INSERT.
type writeCountingDB struct {
	database.Database
	mu     sync.Mutex
	writes []string
}

func (c *writeCountingDB) record(query string) {
	c.mu.Lock()
	c.writes = append(c.writes, query)
	c.mu.Unlock()
}

func (c *writeCountingDB) historyInserts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	inserts := 0
	for _, write := range c.writes {
		if strings.Contains(write, "INSERT INTO item_history") {
			inserts++
		}
	}
	return inserts
}

func (c *writeCountingDB) Begin() (database.Tx, error) {
	tx, err := c.Database.Begin()
	if err != nil {
		return nil, err
	}
	return &writeCountingTx{Tx: tx, owner: c}, nil
}

func (c *writeCountingDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := c.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &writeCountingTx{Tx: tx, owner: c}, nil
}

func (c *writeCountingDB) ExecWrite(query string, args ...any) (sql.Result, error) {
	c.record(query)
	return c.Database.ExecWrite(query, args...)
}

type writeCountingTx struct {
	database.Tx
	owner *writeCountingDB
}

func (tx *writeCountingTx) ExecWrite(query string, args ...any) (sql.Result, error) {
	tx.owner.record(query)
	return tx.Tx.ExecWrite(query, args...)
}

func (tx *writeCountingTx) Exec(query string, args ...any) (sql.Result, error) {
	tx.owner.record(query)
	return tx.Tx.Exec(query, args...)
}

// countItemHistory returns the item's history rows keyed by field name in
// insertion order.
func countItemHistory(t *testing.T, tdb *testutils.TestDB, itemID int) []string {
	t.Helper()
	rows, err := tdb.Query(`SELECT field_name FROM item_history WHERE item_id = ? ORDER BY id`, itemID)
	if err != nil {
		t.Fatalf("query item history: %v", err)
	}
	defer rows.Close()
	var fields []string
	for rows.Next() {
		var field string
		if err := rows.Scan(&field); err != nil {
			t.Fatalf("scan item history: %v", err)
		}
		fields = append(fields, field)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate item history: %v", err)
	}
	return fields
}

// A create with several populated fields writes every creation history row in
// one INSERT instead of one INSERT per field.
func TestCreateItemWritesCreationHistoryInOneStatement(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	storyPoints := 3.0
	counter := &writeCountingDB{Database: tdb.GetDatabase()}

	itemID, err := CreateItem(counter, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Batch create",
		Description: "Batch create description",
		StatusID:    &data.StatusID,
		PriorityID:  &data.PriorityID,
		CreatorID:   &data.UserID,
		StoryPoints: &storyPoints,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	rows := countItemHistory(t, tdb, int(itemID))
	if len(rows) < 2 {
		t.Fatalf("creation history rows = %v, want several rows", rows)
	}
	if inserts := counter.historyInserts(); inserts != 1 {
		t.Fatalf("creation history INSERT statements = %d, want 1 for %d rows", inserts, len(rows))
	}
	t.Logf("creation history: %d rows in 1 INSERT", len(rows))
}

// The update writer batches one INSERT per edit while still keeping one row per
// changed field: a multi-field edit, a title-only edit and a no-op all retain
// their existing history contract.
func TestItemHistoryBatchCoversMultiFieldAndSingleFieldEdits(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := setupUpdateServiceTestData(t, tdb)
	service := NewItemUpdateService(tdb.GetDatabase())

	baseline := len(countItemHistory(t, tdb, data.ItemID))

	result, err := service.UpdateItem(UpdateItemRequest{
		ItemID: data.ItemID,
		UserID: data.UserID,
		UpdateData: map[string]any{
			"title":            "Multi-field title",
			"description":      "Multi-field description",
			"story_points":     5,
			"estimate_minutes": 60,
		},
	})
	if err != nil {
		t.Fatalf("multi-field UpdateItem: %v", err)
	}
	if len(result.FieldChanges) != 4 {
		t.Fatalf("multi-field changes = %d, want 4", len(result.FieldChanges))
	}
	afterMulti := countItemHistory(t, tdb, data.ItemID)
	if got := len(afterMulti) - baseline; got != 4 {
		t.Fatalf("multi-field history rows = %d, want 4", got)
	}
	wantMulti := []string{"title", "description", "story_points", "estimate_minutes"}
	for i, want := range wantMulti {
		if got := afterMulti[baseline+i]; got != want {
			t.Fatalf("multi-field history[%d] = %q, want %q (all: %v)", i, got, want, afterMulti[baseline:])
		}
	}

	beforeTitleOnly := len(afterMulti)
	result, err = service.UpdateItem(UpdateItemRequest{
		ItemID: data.ItemID,
		UserID: data.UserID,
		UpdateData: map[string]any{
			"title": "Title-only edit",
		},
	})
	if err != nil {
		t.Fatalf("title-only UpdateItem: %v", err)
	}
	if len(result.FieldChanges) != 1 || result.FieldChanges[0].FieldName != "title" {
		t.Fatalf("title-only changes = %v, want one title change", result.FieldChanges)
	}
	afterTitle := countItemHistory(t, tdb, data.ItemID)
	if got := len(afterTitle) - beforeTitleOnly; got != 1 {
		t.Fatalf("title-only history rows = %d, want 1", got)
	}
	if got := afterTitle[beforeTitleOnly]; got != "title" {
		t.Fatalf("title-only history row = %q, want title", got)
	}

	beforeNoOp := len(afterTitle)
	result, err = service.UpdateItem(UpdateItemRequest{
		ItemID: data.ItemID,
		UserID: data.UserID,
		UpdateData: map[string]any{
			"title": "Title-only edit",
		},
	})
	if err != nil {
		t.Fatalf("no-op UpdateItem: %v", err)
	}
	if len(result.FieldChanges) != 0 {
		t.Fatalf("no-op changes = %v, want none", result.FieldChanges)
	}
	if got := len(countItemHistory(t, tdb, data.ItemID)); got != beforeNoOp {
		t.Fatalf("no-op history rows = %d, want %d", got, beforeNoOp)
	}
}
