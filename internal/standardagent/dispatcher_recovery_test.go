//go:build test

package standardagent

import (
	"context"
	"sync"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
)

func insertRuntimeQueuedRun(t *testing.T, runs *repository.AgentRunRepository, bindingID, itemID int) int {
	t.Helper()
	runID, err := runs.Insert(context.Background(), &models.AgentRun{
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

func markRuntimeRunRunning(t *testing.T, runs *repository.AgentRunRepository, runID int, startedAt time.Time) {
	t.Helper()
	if err := runs.MarkRunning(context.Background(), runID, "", startedAt); err != nil {
		t.Fatalf("mark run running: %v", err)
	}
}

func TestFinalizeRunOutlivesDispatcherCancellation(t *testing.T) {
	dispatcher, runs, _, _, itemID := newStandardRuntime(t,
		fixedResolver{client: finalAnswerClient{answer: "done"}})
	runID := insertRuntimeQueuedRun(t, runs, 71, itemID)
	markRuntimeRunRunning(t, runs, runID, time.Now().UTC())
	dispatcher.cancel()

	transitioned, err := dispatcher.finalizeRun(runID, models.AgentRunStatusSucceeded, "")
	if err != nil {
		t.Fatalf("finalize after dispatcher cancellation: %v", err)
	}
	if !transitioned {
		t.Fatal("finalization did not transition the running row")
	}
	run, err := runs.Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("load finalized run: %v", err)
	}
	if run.Status != models.AgentRunStatusSucceeded {
		t.Fatalf("status = %q, want succeeded", run.Status)
	}
}

func TestDrainDoesNotHotRekickBehindRunningRow(t *testing.T) {
	counter := &standardQueueQueryCounter{stateNotify: make(chan struct{}, 16)}
	dispatcher, runs, _, _, itemID := newStandardRuntimeWithDB(t,
		fixedResolver{client: finalAnswerClient{answer: "done"}},
		func(db database.Database) database.Database {
			counter.Database = db
			return counter
		})
	runningID := insertRuntimeQueuedRun(t, runs, 71, itemID)
	markRuntimeRunRunning(t, runs, runningID, time.Now().UTC())
	insertRuntimeQueuedRun(t, runs, 71, itemID)
	key := repository.StandardQueueKey{BindingID: 71, ItemID: itemID}

	dispatcher.mu.Lock()
	dispatcher.workers[key] = true
	dispatcher.wg.Add(1)
	dispatcher.mu.Unlock()
	done := make(chan struct{})
	go func() {
		dispatcher.drain(key)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("drain did not stop behind the running row")
	}
	select {
	case <-counter.stateNotify:
	case <-time.After(time.Second):
		t.Fatal("drain exited without its queue-state check")
	}

	// A second state check means the worker re-kicked despite the running row.
	select {
	case <-counter.stateNotify:
		t.Fatal("drain re-kicked while a running row still owned the queue")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestReapStaleRunsCancelsWorkerAndSuppressesLateSuccess(t *testing.T) {
	dispatcher, runs, _, _, itemID := newStandardRuntime(t,
		fixedResolver{client: finalAnswerClient{answer: "done"}})
	runID := insertRuntimeQueuedRun(t, runs, 71, itemID)
	startedAt := time.Now().UTC().Add(-(dispatcher.opts.RunTimeout + staleRunGrace + time.Minute))
	markRuntimeRunRunning(t, runs, runID, startedAt)

	canceled := make(chan struct{})
	var cancelOnce sync.Once
	dispatcher.runCancels[runID] = func() { cancelOnce.Do(func() { close(canceled) }) }
	dispatcher.reapStaleRuns(context.Background())

	select {
	case <-canceled:
	default:
		t.Fatal("stale run did not cancel its local worker")
	}
	run, err := runs.Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("load reaped run: %v", err)
	}
	if run.Status != models.AgentRunStatusFailed {
		t.Fatalf("status = %q, want failed", run.Status)
	}

	// Simulate the canceled worker reaching its success path after the reaper
	// already won the terminal transition.
	dispatcher.succeed(runID, context.Background(), `{"comment_id":123}`)
	events, err := runs.ListEvents(context.Background(), runID)
	if err != nil {
		t.Fatalf("list run events: %v", err)
	}
	var failedEvents int
	for _, event := range events {
		if event.Type == models.AgentRunStatusSucceeded {
			t.Fatal("late worker emitted a success event after reconciliation failed the run")
		}
		if event.Type == models.AgentRunStatusFailed {
			failedEvents++
		}
	}
	if failedEvents != 1 {
		t.Fatalf("failed events = %d, want exactly one", failedEvents)
	}
}

func TestReapStaleRunsLeavesFreshWorkerAlone(t *testing.T) {
	dispatcher, runs, _, _, itemID := newStandardRuntime(t,
		fixedResolver{client: finalAnswerClient{answer: "done"}})
	runID := insertRuntimeQueuedRun(t, runs, 71, itemID)
	markRuntimeRunRunning(t, runs, runID, time.Now().UTC())

	canceled := make(chan struct{})
	dispatcher.runCancels[runID] = func() { close(canceled) }
	dispatcher.reapStaleRuns(context.Background())

	select {
	case <-canceled:
		t.Fatal("fresh run was canceled")
	default:
	}
	run, err := runs.Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("load fresh run: %v", err)
	}
	if run.Status != models.AgentRunStatusRunning {
		t.Fatalf("status = %q, want running", run.Status)
	}
}
