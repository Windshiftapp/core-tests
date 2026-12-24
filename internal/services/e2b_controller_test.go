//go:build test

package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/e2b"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

// TestAgentResultHonorsFinishOutcome pins the e2b run verdict: a finish with
// outcome "blocked" followed by session_idle must fail the run, not report it
// successful and push partial commits.
func TestAgentResultHonorsFinishOutcome(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		summary    string
		agentErr   string
		outcome    string
		wantStatus string
		wantError  string
	}{
		{
			name:       "blocked finish fails",
			summary:    "needs a decision",
			outcome:    "blocked",
			wantStatus: models.AgentRunStatusFailed,
			wantError:  "agent blocked: needs a decision",
		},
		{
			name:       "clean finish succeeds",
			summary:    "done",
			wantStatus: models.AgentRunStatusSucceeded,
		},
		{
			name:       "agent error still fails",
			agentErr:   "boom",
			wantStatus: models.AgentRunStatusFailed,
			wantError:  "boom",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := agentResult(tt.summary, tt.agentErr, tt.outcome)
			if res.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", res.Status, tt.wantStatus)
			}
			if res.Error != tt.wantError {
				t.Errorf("error = %q, want %q", res.Error, tt.wantError)
			}
		})
	}
}

// TestKillSandboxPersistsFailedDelete pins the cleanup contract: a sandbox the
// provider refuses to delete must be persisted for retry, not forgotten and
// left running until its TTL.
func TestKillSandboxPersistsFailedDelete(t *testing.T) {
	t.Parallel()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	store := repository.NewE2BRepository(tdb.GetDatabase())

	var refuse atomic.Bool
	refuse.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if refuse.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	controller := &E2BController{store: store, now: func() time.Time { return time.Now().UTC() }}
	client := &e2b.Client{APIBase: srv.URL, APIKey: "test-key"}

	if err := controller.killSandbox(context.Background(), client, 5, 7, "sbx-1"); err == nil {
		t.Fatal("killSandbox: want an error when the delete fails")
	}
	rows, err := store.ListPendingDeletes(context.Background())
	if err != nil {
		t.Fatalf("ListPendingDeletes: %v", err)
	}
	if len(rows) != 1 || rows[0].SandboxID != "sbx-1" || rows[0].CapabilityID != 5 || rows[0].RunID != 7 {
		t.Fatalf("pending deletes = %+v", rows)
	}

	refuse.Store(false)
	if err := controller.killSandbox(context.Background(), client, 5, 7, "sbx-1"); err != nil {
		t.Fatalf("second killSandbox: %v", err)
	}
	rows, err = store.ListPendingDeletes(context.Background())
	if err != nil {
		t.Fatalf("ListPendingDeletes: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("pending delete not cleared after success: %+v", rows)
	}
}

// TestRetryPendingDeletesSurvivesRestart pins the retry contract: a pending
// delete recorded by one controller instance is retried and cleared by a fresh
// instance, so a restart or a leader change does not leak the sandbox.
func TestRetryPendingDeletesSurvivesRestart(t *testing.T) {
	t.Parallel()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	store := repository.NewE2BRepository(db)
	caps := repository.NewActionRepository(db)
	keys := sso.NewSecretEncryptionWithInfo("test-session-secret", E2BPoolKeyInfo)

	var refuse atomic.Bool
	refuse.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if refuse.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	poolID, err := caps.CreateCapability(&models.ActionCapability{
		Name:                   "e2b-local",
		CapabilityType:         models.CapabilityRunnerPool,
		Config:                 `{"driver":"e2b","api_base_url":"` + srv.URL + `","template_id":"t"}`,
		IsEnabled:              true,
		AppliesToAllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	cipher, err := keys.Encrypt("api-key")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if err := store.SetAPIKey(context.Background(), poolID, cipher, time.Now().UTC()); err != nil {
		t.Fatalf("set api key: %v", err)
	}
	if err := store.AddPendingDelete(context.Background(), "sbx-1", poolID, 7, "boom", time.Now().UTC()); err != nil {
		t.Fatalf("add pending delete: %v", err)
	}

	// A fresh controller instance, as after a restart or a leader change.
	controller := &E2BController{
		store: store,
		caps:  caps,
		keys:  keys,
		client: func(apiBase, sandboxBase, apiKey string) *e2b.Client {
			return &e2b.Client{APIBase: apiBase, APIKey: apiKey}
		},
		now: func() time.Time { return time.Now().UTC() },
	}

	refuse.Store(false)
	controller.retryPendingDeletes(context.Background())

	rows, err := store.ListPendingDeletes(context.Background())
	if err != nil {
		t.Fatalf("ListPendingDeletes: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("pending delete not cleared after retry: %+v", rows)
	}
}

func e2bControllerTestRun(t *testing.T, db database.Database) int {
	t.Helper()
	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('WS', 'WSX') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	runID, err := repository.NewAgentRunRepository(db).Insert(context.Background(), &models.AgentRun{
		WorkspaceID: workspaceID,
		JobKind:     models.JobKindCodingAgent,
	})
	if err != nil {
		t.Fatalf("insert run: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO e2b_run_state (run_id, task_sent) VALUES (?, FALSE)`, runID); err != nil {
		t.Fatalf("insert state: %v", err)
	}
	return runID
}

// TestCreationIDMintsAndReuses pins the idempotency contract: a run gets one
// unique create id, persisted before the provider call and reused on retry.
func TestCreationIDMintsAndReuses(t *testing.T) {
	t.Parallel()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	store := repository.NewE2BRepository(db)
	runID := e2bControllerTestRun(t, db)

	controller := &E2BController{store: store, now: func() time.Time { return time.Now().UTC() }}
	first, err := controller.creationID(context.Background(), runID)
	if err != nil {
		t.Fatalf("creationID: %v", err)
	}
	if first == "" {
		t.Fatal("creationID: want a non-empty id")
	}
	second, err := controller.creationID(context.Background(), runID)
	if err != nil {
		t.Fatalf("creationID (second): %v", err)
	}
	if second != first {
		t.Fatalf("creationID = %q then %q, want stable", first, second)
	}
}

// TestFindOrphanSandboxMatchesCreationID pins the adoption contract: only a
// sandbox carrying this run's unique creation id is adopted, and a failed
// lookup is an error (inconclusive), not "not found".
func TestFindOrphanSandboxMatchesCreationID(t *testing.T) {
	t.Parallel()

	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"sandboxID": "sbx-9", "metadata": map[string]string{"windshift_creation_id": "cid-1"}},
		})
	}))
	defer srv.Close()

	client := &e2b.Client{APIBase: srv.URL, APIKey: "test-key"}
	controller := &E2BController{}

	id, found, err := controller.findOrphanSandbox(context.Background(), client, "cid-1")
	if err != nil || !found || id != "sbx-9" {
		t.Fatalf("findOrphanSandbox = %q/%v/%v, want sbx-9/true/nil", id, found, err)
	}
	if _, found, err := controller.findOrphanSandbox(context.Background(), client, "other"); err != nil || found {
		t.Fatalf("findOrphanSandbox(other) = %v/%v, want not found", found, err)
	}

	fail.Store(true)
	if _, _, err := controller.findOrphanSandbox(context.Background(), client, "cid-1"); err == nil {
		t.Fatal("findOrphanSandbox: want an error when the list fails (inconclusive)")
	}
}
