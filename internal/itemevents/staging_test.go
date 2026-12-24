//go:build test

package itemevents

import (
	"context"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/sideeffects"
	"windshift/internal/testutils"
)

type capturingStager struct {
	staged    []sideeffects.Candidate
	published []sideeffects.Candidate
	discarded int
}

func (c *capturingStager) Publish() { c.published = append(c.published, c.staged...) }
func (c *capturingStager) Discard() { c.discarded++ }
func (c *capturingStager) StageFact(candidate sideeffects.Candidate) {
	c.staged = append(c.staged, candidate)
}

func installCapturingStager(t *testing.T) *capturingStager {
	t.Helper()
	stager := &capturingStager{}
	database.SetTxEffectsFactory(func() database.TxEffects { return stager })
	t.Cleanup(func() { database.SetTxEffectsFactory(nil) })
	return stager
}

func TestRecorderStagesCanonicalFactOnCommit(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	stager := installCapturingStager(t)

	recorder := NewRecorder(db)
	item := &models.Item{ID: 1, WorkspaceID: 1, Title: "staged"}
	if err := database.WithTx(db, func(tx database.Tx) error {
		_, err := recorder.Created(context.Background(), tx, item, nil, User(7, "api"))
		return err
	}); err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if len(stager.published) != 1 {
		t.Fatalf("published facts = %d, want 1", len(stager.published))
	}
	if stager.published[0].EventType != Created || stager.published[0].Key == "" {
		t.Fatalf("published fact = %+v", stager.published[0])
	}
}

// TestRecorderPublishesOnDirectCommit covers transaction owners that use
// Begin/Commit directly rather than database.WithTx.
func TestRecorderPublishesOnDirectCommit(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	stager := installCapturingStager(t)

	recorder := NewRecorder(db)
	item := &models.Item{ID: 2, WorkspaceID: 1, Title: "direct"}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := recorder.Created(context.Background(), tx, item, nil, User(7, "api")); err != nil {
		t.Fatalf("Created: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(stager.published) != 1 {
		t.Fatalf("published facts = %d, want 1", len(stager.published))
	}
}

// TestRecorderDiscardsOnDirectRollback proves a rolled-back direct transaction
// releases its staged candidates.
func TestRecorderDiscardsOnDirectRollback(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	stager := installCapturingStager(t)

	recorder := NewRecorder(db)
	item := &models.Item{ID: 3, WorkspaceID: 1, Title: "rolled back"}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := recorder.Created(context.Background(), tx, item, nil, User(7, "api")); err != nil {
		t.Fatalf("Created: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if len(stager.published) != 0 || stager.discarded != 1 {
		t.Fatalf("published=%d discarded=%d, want 0/1", len(stager.published), stager.discarded)
	}
}

func TestRecorderSkipsImportedAndSuppressedFacts(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	stager := installCapturingStager(t)

	recorder := NewRecorder(db)
	item := &models.Item{ID: 4, WorkspaceID: 1, Title: "skipped"}
	if err := database.WithTx(db, func(tx database.Tx) error {
		if _, err := recorder.Created(context.Background(), tx, item, nil, Import("job-1")); err != nil {
			return err
		}
		suppressed := User(7, "api")
		suppressed.SuppressSideEffects = true
		_, err := recorder.Created(context.Background(), tx, item, nil, suppressed)
		return err
	}); err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if len(stager.published) != 0 {
		t.Fatalf("published facts = %d, want 0", len(stager.published))
	}
}
