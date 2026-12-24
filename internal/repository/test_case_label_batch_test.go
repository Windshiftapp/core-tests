//go:build test

package repository_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

type labelQueryCounter struct {
	database.Database
	reads int
}

func (db *labelQueryCounter) count(query string) {
	if strings.Contains(query, "FROM test_labels") {
		db.reads++
	}
}

func (db *labelQueryCounter) Query(query string, args ...any) (*sql.Rows, error) {
	db.count(query)
	return db.Database.Query(query, args...)
}

func (db *labelQueryCounter) QueryRow(query string, args ...any) *sql.Row {
	db.count(query)
	return db.Database.QueryRow(query, args...)
}

func (db *labelQueryCounter) Begin() (database.Tx, error) {
	tx, err := db.Database.Begin()
	if err != nil {
		return nil, err
	}
	return &labelQueryTx{Tx: tx, counter: db}, nil
}

type labelQueryTx struct {
	database.Tx
	counter *labelQueryCounter
}

func (tx *labelQueryTx) Query(query string, args ...any) (*sql.Rows, error) {
	tx.counter.count(query)
	return tx.Tx.Query(query, args...)
}

func (tx *labelQueryTx) QueryRow(query string, args ...any) *sql.Row {
	tx.counter.count(query)
	return tx.Tx.QueryRow(query, args...)
}

// This repository boundary observes the preflight and transactional label reads.
func TestTestCaseLabelValidationUsesTwoReadsAtCollectionLimit(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &labelQueryCounter{Database: tdb.GetDatabase()}
	ws := testutils.InsertID(t, db, "INSERT INTO workspaces (name, key) VALUES (?, ?)", "Label batching", "LB")
	ids := make([]int, 100)
	for i := range ids {
		ids[i] = testutils.InsertID(t, db, "INSERT INTO test_labels (workspace_id, name, color) VALUES (?, ?, ?)", ws, fmt.Sprintf("label-%03d", i), "#123456")
	}
	svc := services.NewTestCaseService(db)
	created, err := svc.Create(ws, services.TestCaseCreateRequest{Title: "Batched labels", LabelIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	if db.reads != 2 {
		t.Fatalf("create label validation reads=%d, want 2", db.reads)
	}
	db.reads = 0
	_, err = svc.Update(created.ID, ws, services.TestCaseUpdateRequest{Title: "Updated", LabelIDs: &ids})
	if err != nil {
		t.Fatal(err)
	}
	if db.reads != 2 {
		t.Fatalf("update label validation reads=%d, want 2", db.reads)
	}
	persisted, err := svc.GetLabelsForTestCase(created.ID)
	if err != nil || len(persisted) != 100 {
		t.Fatalf("persisted=%+v error=%v", persisted, err)
	}
}
