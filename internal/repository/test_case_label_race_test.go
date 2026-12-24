//go:build test

package repository_test

import (
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

type labelDeletionBeforeBegin struct {
	database.Database
	beforeBegin func() error
}

func (db *labelDeletionBeforeBegin) Begin() (database.Tx, error) {
	if db.beforeBegin != nil {
		fn := db.beforeBegin
		db.beforeBegin = nil
		if err := fn(); err != nil {
			return nil, err
		}
	}
	return db.Database.Begin()
}

// Repository-boundary setup places deletion exactly between preflight and the write transaction.
func TestTestCaseLabelDeletionBeforeWriteReturnsNotFoundAndRollsBack(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		t.Run(operation, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { _ = tdb.Close() })
			db := tdb.GetDatabase()
			workspaceID := testutils.InsertID(t, db, "INSERT INTO workspaces (name, key) VALUES (?, ?)", "Label race", "LR")
			labelID := testutils.InsertID(t, db, "INSERT INTO test_labels (workspace_id, name, color) VALUES (?, ?, ?)", workspaceID, "Removed concurrently", "#123456")
			base := services.NewTestCaseService(db)
			original, err := base.Create(workspaceID, services.TestCaseCreateRequest{Title: "Unchanged"})
			if err != nil {
				t.Fatal(err)
			}
			boundary := &labelDeletionBeforeBegin{Database: db, beforeBegin: func() error { _, err := db.Exec("DELETE FROM test_labels WHERE id = ?", labelID); return err }}
			svc := services.NewTestCaseService(boundary)
			if operation == "create" {
				_, err = svc.Create(workspaceID, services.TestCaseCreateRequest{Title: "Must roll back", LabelIDs: []int{labelID}})
			} else {
				labels := []int{labelID}
				_, err = svc.Update(original.ID, workspaceID, services.TestCaseUpdateRequest{Title: "Must roll back", Priority: "medium", Status: "active", LabelIDs: &labels})
			}
			if !errors.Is(err, repository.ErrNotFound) {
				t.Fatalf("error=%v, want ErrNotFound rather than an FK failure", err)
			}
			persisted, err := base.GetByID(original.ID, workspaceID)
			if err != nil || persisted.Title != "Unchanged" {
				t.Fatalf("original=%+v error=%v", persisted, err)
			}
			count, err := base.CountAll(workspaceID)
			if err != nil || count != 1 {
				t.Fatalf("count=%d error=%v, want one original case", count, err)
			}
		})
	}
}
