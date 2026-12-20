package repository

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

func insertStandardRecoveryRun(t *testing.T, repo *AgentRunRepository, bindingID, itemID int) int {
	t.Helper()
	runID, err := repo.Insert(context.Background(), &models.AgentRun{
		WorkspaceID: 1,
		ItemID:      &itemID,
		BindingID:   &bindingID,
		JobKind:     models.JobKindStandardAgent,
		Status:      models.AgentRunStatusQueued,
	})
	if err != nil {
		t.Fatalf("insert Standard run: %v", err)
	}
	return runID
}

func seedStandardRecoveryItem(t *testing.T, db database.Database, itemID int) {
	t.Helper()
	if _, err := db.ExecWrite(`
		INSERT INTO items(id, workspace_id, workspace_item_number, title, is_task, frac_index, created_at, updated_at)
		VALUES (?, 1, ?, 'Standard recovery item', FALSE, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, itemID, itemID, itemID); err != nil {
		t.Fatalf("seed item: %v", err)
	}
}

type failClaimedRunGetDB struct {
	database.Database
	closed *sql.DB
}

type failClaimedRunGetTx struct {
	database.Tx
	closed *sql.DB
}

func (db *failClaimedRunGetDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := db.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &failClaimedRunGetTx{Tx: tx, closed: db.closed}, nil
}

func (tx *failClaimedRunGetTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.closed.QueryRowContext(ctx, query, args...)
}

func TestClaimNextStandardReadbackFailureRequeues(t *testing.T) {
	ctx := context.Background()
	db := openAgentRunTestDB(t)
	seedStandardRecoveryItem(t, db, 101)
	repo := NewAgentRunRepository(db)
	runID := insertStandardRecoveryRun(t, repo, 11, 101)

	closed, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open failing read pool: %v", err)
	}
	_ = closed.Close()
	failingRepo := NewAgentRunRepository(&failClaimedRunGetDB{Database: db, closed: closed})
	if _, err := failingRepo.ClaimNextStandard(ctx, 11, 101, time.Now().UTC()); err == nil || !strings.Contains(err.Error(), "load claimed run") {
		t.Fatalf("expected the forced claim readback failure, got %v", err)
	}

	run, err := repo.Get(ctx, runID)
	if err != nil {
		t.Fatalf("load reverted run: %v", err)
	}
	if run.Status != models.AgentRunStatusQueued {
		t.Fatalf("status = %q, want queued", run.Status)
	}
	if run.StartedAt != nil {
		t.Fatalf("started_at = %v, want nil after claim revert", run.StartedAt)
	}
}

func TestListStaleStandardRunsHonorsCutoffAndJobKind(t *testing.T) {
	ctx := context.Background()
	db := openAgentRunTestDB(t)
	seedStandardRecoveryItem(t, db, 101)
	repo := NewAgentRunRepository(db)
	now := time.Now().UTC()

	standardID := insertStandardRecoveryRun(t, repo, 11, 101)
	if err := repo.MarkRunning(ctx, standardID, "", now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("mark Standard run running: %v", err)
	}
	codingItemID := 101
	codingID, err := repo.Insert(ctx, &models.AgentRun{
		WorkspaceID: 1,
		ItemID:      &codingItemID,
		JobKind:     models.JobKindCodingAgent,
		Status:      models.AgentRunStatusQueued,
	})
	if err != nil {
		t.Fatalf("insert coding-agent run: %v", err)
	}
	if err := repo.MarkRunning(ctx, codingID, "", now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("mark coding-agent run running: %v", err)
	}
	insertStandardRecoveryRun(t, repo, 11, 101)

	runs, err := repo.ListStaleStandardRuns(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("list stale Standard runs: %v", err)
	}
	if len(runs) != 1 || runs[0].ID != standardID {
		t.Fatalf("stale runs = %#v, want only Standard run %d", runs, standardID)
	}

	runs, err = repo.ListStaleStandardRuns(ctx, now.Add(-3*time.Hour))
	if err != nil {
		t.Fatalf("list runs before cutoff: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("found %d stale runs before cutoff, want zero", len(runs))
	}
}
