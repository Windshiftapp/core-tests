//go:build test

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

type claimReadFailureDB struct{ database.Database }
type claimReadFailureTx struct{ database.Tx }

func (db claimReadFailureDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := db.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return claimReadFailureTx{tx}, nil
}

func cancelRunRead(ctx context.Context, query string) context.Context {
	if strings.Contains(query, "trigger_json") {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		return canceled
	}
	return ctx
}

func (db claimReadFailureDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.Database.QueryRowContext(cancelRunRead(ctx, query), query, args...)
}

func (tx claimReadFailureTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.Tx.QueryRowContext(cancelRunRead(ctx, query), query, args...)
}

func seedClaimQueue(t *testing.T, db database.Database, path string, now time.Time) (int, int, func(database.Database) (*models.AgentRun, error)) {
	t.Helper()
	ctx := t.Context()
	workspace := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Claims', 'CLM')`)
	item := testutils.InsertID(t, db, `INSERT INTO items (workspace_id, workspace_item_number, title, is_task, frac_index)
				VALUES (?, 1, 'Claim test', FALSE, 'a0')`, workspace)
	binding := 42
	job := models.AgentRun{
		WorkspaceID: workspace, ItemID: &item, BindingID: &binding, JobKind: models.JobKindStandardAgent,
		Trigger: &models.RunTrigger{Instruction: "do work"},
	}
	claim := func(store database.Database) (*models.AgentRun, error) {
		return NewAgentRunRepository(store).ClaimNextStandard(ctx, binding, item, now)
	}
	if path != "standard" {
		pool, err := NewActionRepository(db).CreateCapability(&models.ActionCapability{
			Name: "Claim pool", CapabilityType: models.CapabilityRunnerPool, Config: "{}",
			IsEnabled: true, AppliesToAllWorkspaces: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		job.JobKind, job.TargetPoolID = models.JobKindCodingAgent, &pool
		claim = func(store database.Database) (*models.AgentRun, error) {
			if path == "e2b" {
				return NewE2BRepository(store).ClaimQueued(ctx, pool, now)
			}
			return NewAgentRunRepository(store).ClaimQueuedForRunner(ctx, pool, 501, now)
		}
	}

	repo := NewAgentRunRepository(db)
	first, err := repo.Insert(ctx, &job)
	if err != nil {
		t.Fatal(err)
	}
	next, err := repo.Insert(ctx, &job)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`UPDATE agent_runs SET queued_at = ?, trigger_json = '[]' WHERE id = ?`, now.Add(-time.Hour), first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`UPDATE agent_runs SET queued_at = ? WHERE id = ?`, now.Add(-time.Minute), next); err != nil {
		t.Fatal(err)
	}
	return first, next, claim
}

func TestAgentRunClaimReadFailure(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"standard", "runner", "e2b"} {
		t.Run(path, func(t *testing.T) {
			db := testutils.CreateTestDB(t, true)
			defer db.Close()
			now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			first, next, claim := seedClaimQueue(t, db, path, now)

			var decodeErr *json.UnmarshalTypeError
			if run, err := claim(db); run != nil || !errors.As(err, &decodeErr) {
				t.Fatalf("malformed claim = %+v, %v; want no delivery and trigger error", run, err)
			}
			var status, message string
			var ended sql.NullTime
			if err := db.QueryRow(`SELECT status, COALESCE(error, ''), ended_at FROM agent_runs WHERE id = ?`, first).Scan(&status, &message, &ended); err != nil {
				t.Fatal(err)
			}
			if status != models.AgentRunStatusFailed || !ended.Valid || !ended.Time.Equal(now) || message == "" {
				t.Errorf("malformed run: status=%s end=%v error=%q; want a recorded failure", status, ended, message)
			}

			if run, err := claim(claimReadFailureDB{db}); run != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted read = %+v, %v; want no delivery and cancellation", run, err)
			}
			queued, err := NewAgentRunRepository(db).Get(t.Context(), next)
			if err != nil || queued.Status != models.AgentRunStatusQueued || queued.StartedAt != nil || queued.RunnerID != nil {
				t.Fatalf("interrupted claim persisted: %+v, %v", queued, err)
			}
			if path == "e2b" {
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM e2b_run_state`).Scan(&count); err != nil || count != 0 {
					t.Fatalf("sandbox states before delivery = %d, %v; want none", count, err)
				}
			}

			run, err := claim(db)
			if err != nil || run == nil || run.ID != next || run.Status != models.AgentRunStatusRunning ||
				run.Trigger == nil || run.Trigger.Instruction != "do work" || run.StartedAt == nil || !run.StartedAt.Equal(now) {
				t.Fatalf("successor not delivered with full record: %+v, %v", run, err)
			}
			if path == "runner" && (run.RunnerID == nil || *run.RunnerID != 501) {
				t.Fatalf("missing runner assignment: %+v", run)
			}
			if path == "e2b" {
				var stateID int
				if err := db.QueryRow(`SELECT run_id FROM e2b_run_state`).Scan(&stateID); err != nil || stateID != next {
					t.Fatalf("sandbox state for run %d, want %d: %v", stateID, next, err)
				}
			}
			if again, err := claim(db); err != nil || again != nil {
				t.Fatalf("unexpected redelivery: %+v, %v", again, err)
			}
		})
	}
}
