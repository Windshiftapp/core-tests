package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

func e2bReleaseTestRun(t *testing.T, db database.Database) int {
	t.Helper()
	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('WS', 'WSX') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	runID, err := NewAgentRunRepository(db).Insert(context.Background(), &models.AgentRun{
		WorkspaceID: workspaceID,
		JobKind:     models.JobKindCodingAgent,
	})
	if err != nil {
		t.Fatalf("insert run: %v", err)
	}
	if _, err := db.ExecWrite(`UPDATE agent_runs SET status = 'running', container_id = 'sbx-1', started_at = CURRENT_TIMESTAMP WHERE id = ?`, runID); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO e2b_run_state (run_id, sandbox_id, pid) VALUES (?, 'sbx-1', 9)`, runID); err != nil {
		t.Fatalf("insert state: %v", err)
	}
	return runID
}

func e2bReleaseTestDB(t *testing.T) database.Database {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "e2b-release-claim.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return db
}

// TestReleaseClaimRequeuesRunAndClearsSandboxState pins the transient-create
// recovery contract: releasing a claim returns the run to the queue and clears
// the partial sandbox state so it can be claimed and retried cleanly.
func TestReleaseClaimRequeuesRunAndClearsSandboxState(t *testing.T) {
	db := e2bReleaseTestDB(t)
	runID := e2bReleaseTestRun(t, db)

	now := time.Now().UTC()
	if _, err := db.ExecWrite(`UPDATE e2b_controller_lease SET owner = 'owner-a', lease_until = ? WHERE id = 1`, now.Add(time.Minute)); err != nil {
		t.Fatalf("set lease: %v", err)
	}
	released, err := NewE2BRepository(db).ReleaseClaim(context.Background(), "owner-a", runID, now)
	if err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	if !released {
		t.Fatal("ReleaseClaim: want released")
	}

	var status string
	var containerID *string
	if err := db.QueryRow(`SELECT status, container_id FROM agent_runs WHERE id = ?`, runID).Scan(&status, &containerID); err != nil {
		t.Fatalf("read run: %v", err)
	}
	if status != models.AgentRunStatusQueued {
		t.Errorf("status = %q, want %q", status, models.AgentRunStatusQueued)
	}
	if containerID != nil {
		t.Errorf("container_id = %q, want NULL", *containerID)
	}
	var stateRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM e2b_run_state WHERE run_id = ?`, runID).Scan(&stateRows); err != nil {
		t.Fatalf("count state: %v", err)
	}
	if stateRows != 0 {
		t.Errorf("e2b_run_state rows = %d, want 0", stateRows)
	}
}

// TestReleaseClaimFencesOnLeaseOwnership pins the failover guard: a former
// leader whose lease expired must not requeue a run its successor is driving.
func TestReleaseClaimFencesOnLeaseOwnership(t *testing.T) {
	db := e2bReleaseTestDB(t)
	runID := e2bReleaseTestRun(t, db)

	now := time.Now().UTC()
	// The lease now belongs to a successor.
	if _, err := db.ExecWrite(`UPDATE e2b_controller_lease SET owner = 'owner-b', lease_until = ? WHERE id = 1`, now.Add(time.Minute)); err != nil {
		t.Fatalf("set lease: %v", err)
	}
	released, err := NewE2BRepository(db).ReleaseClaim(context.Background(), "owner-a", runID, now)
	if err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	if released {
		t.Fatal("ReleaseClaim: released a run the successor owns")
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM agent_runs WHERE id = ?`, runID).Scan(&status); err != nil {
		t.Fatalf("read run: %v", err)
	}
	if status != models.AgentRunStatusRunning {
		t.Errorf("status = %q, want %q (successor still owns it)", status, models.AgentRunStatusRunning)
	}
	var stateRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM e2b_run_state WHERE run_id = ?`, runID).Scan(&stateRows); err != nil {
		t.Fatalf("count state: %v", err)
	}
	if stateRows != 1 {
		t.Errorf("e2b_run_state rows = %d, want 1 (state left for the successor)", stateRows)
	}
}
