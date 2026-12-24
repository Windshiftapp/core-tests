//go:build test

package database_test

import (
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// recordingEffects counts publish and discard calls for one transaction.
type recordingEffects struct {
	published int
	discarded int
}

func (r *recordingEffects) Publish() { r.published++ }
func (r *recordingEffects) Discard() { r.discarded++ }

// effectsRecorder captures the most recently created transaction accumulator.
type effectsRecorder struct {
	created *recordingEffects
}

func installRecordingEffects(t *testing.T) *effectsRecorder {
	t.Helper()
	recorder := &effectsRecorder{}
	database.SetTxEffectsFactory(func() database.TxEffects {
		effects := &recordingEffects{}
		recorder.created = effects
		return effects
	})
	t.Cleanup(func() { database.SetTxEffectsFactory(nil) })
	return recorder
}

func TestWithTxPublishesStagedEffectsOnceAfterCommit(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	recorder := installRecordingEffects(t)

	if err := database.WithTx(db, func(tx database.Tx) error {
		if _, err := tx.Exec(`INSERT INTO workspaces (name, key) VALUES ('Effects', 'EFF')`); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if recorder.created == nil {
		t.Fatal("factory never ran")
	}
	if recorder.created.published != 1 || recorder.created.discarded != 0 {
		t.Fatalf("effects = published:%d discarded:%d, want 1/0", recorder.created.published, recorder.created.discarded)
	}
}

func TestWithTxDiscardsStagedEffectsOnRollback(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	recorder := installRecordingEffects(t)
	sentinel := errors.New("mutation failed")

	err := database.WithTx(db, func(tx database.Tx) error {
		if _, err := tx.Exec(`INSERT INTO workspaces (name, key) VALUES ('Effects', 'EFF')`); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("WithTx error = %v, want %v", err, sentinel)
	}
	if recorder.created == nil {
		t.Fatal("factory never ran")
	}
	if recorder.created.published != 0 || recorder.created.discarded != 1 {
		t.Fatalf("effects = published:%d discarded:%d, want 0/1", recorder.created.published, recorder.created.discarded)
	}
}

func TestWithTxResultPublishesStagedEffectsOnCommit(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	recorder := installRecordingEffects(t)

	key, err := database.WithTxResult(db, func(tx database.Tx) (string, error) {
		if _, err := tx.Exec(`INSERT INTO workspaces (name, key) VALUES ('Effects', 'EFF')`); err != nil {
			return "", err
		}
		return "EFF", nil
	})
	if err != nil || key != "EFF" {
		t.Fatalf("WithTxResult = %q, %v", key, err)
	}
	if recorder.created == nil || recorder.created.published != 1 || recorder.created.discarded != 0 {
		t.Fatalf("effects = %+v", recorder.created)
	}
}

// TestWithTxDiscardsStagedEffectsOnPanic proves a panicking callback releases
// its lane reservations instead of leaking them.
func TestWithTxDiscardsStagedEffectsOnPanic(t *testing.T) {
	db := testutils.CreateTestDB(t, true).GetDatabase()
	recorder := installRecordingEffects(t)

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic to propagate")
			}
		}()
		_ = database.WithTx(db, func(tx database.Tx) error {
			if _, err := tx.Exec(`INSERT INTO workspaces (name, key) VALUES ('Effects', 'EFF')`); err != nil {
				return err
			}
			panic("callback failed")
		})
	}()

	if recorder.created == nil {
		t.Fatal("factory never ran")
	}
	if recorder.created.published != 0 || recorder.created.discarded != 1 {
		t.Fatalf("effects = published:%d discarded:%d, want 0/1", recorder.created.published, recorder.created.discarded)
	}
}
