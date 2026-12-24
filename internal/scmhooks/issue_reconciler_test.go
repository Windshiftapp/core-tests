//go:build test

package scmhooks

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type completion struct {
	WebhookID int
	Delivery  string
	Status    string
	Error     string
}

func waitForCompletions(t *testing.T, ch <-chan completion, want int) []completion {
	t.Helper()
	got := make([]completion, 0, want)
	deadline := time.After(5 * time.Second)
	for len(got) < want {
		select {
		case c := <-ch:
			got = append(got, c)
		case <-deadline:
			t.Fatalf("timed out after %d/%d completions", len(got), want)
		}
	}
	return got
}

// TestIssueReconciler_CoalescesBurstToLatestState covers the acceptance gate
// that 100 edits to one issue converge with bounded work: one reconciliation
// and one completion per delivery.
func TestIssueReconciler_CoalescesBurstToLatestState(t *testing.T) {
	var syncs atomic.Int32
	var latest atomic.Int32
	completed := make(chan completion, 128)

	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(_ context.Context, repositoryID, issueNumber int) error {
			syncs.Add(1)
			if repositoryID != 10 || issueNumber != 5 {
				return fmt.Errorf("unexpected key %d/%d", repositoryID, issueNumber)
			}
			latest.Store(int32(syncs.Load()))
			return nil
		},
		Complete: func(_ context.Context, webhookID int, deliveryID, status, errorMessage string, _ time.Duration) error {
			completed <- completion{WebhookID: webhookID, Delivery: deliveryID, Status: status, Error: errorMessage}
			return nil
		},
		Debounce:   30 * time.Millisecond,
		MaxWait:    2 * time.Second,
		Timeout:    2 * time.Second,
		MaxWorkers: 2,
	})
	defer reconciler.Stop()

	for i := 0; i < 100; i++ {
		if !reconciler.Enqueue(1, 10, 5, fmt.Sprintf("delivery-%d", i)) {
			t.Fatalf("Enqueue %d was rejected", i)
		}
	}

	results := waitForCompletions(t, completed, 100)
	if got := syncs.Load(); got != 1 {
		t.Fatalf("syncs = %d, want exactly 1 reconciliation for a single-issue burst", got)
	}
	seen := make(map[string]bool, len(results))
	for _, result := range results {
		if result.Status != "processed" || result.Error != "" {
			t.Fatalf("unexpected completion: %+v", result)
		}
		if result.WebhookID != 1 {
			t.Fatalf("completion webhook id = %d, want 1", result.WebhookID)
		}
		seen[result.Delivery] = true
	}
	if len(seen) != 100 {
		t.Fatalf("completed %d distinct deliveries, want 100", len(seen))
	}
}

// TestIssueReconciler_KeepsRepositoriesAndIssuesIndependent verifies the burst
// key includes both the repository and the issue number, so one noisy
// repository cannot starve another.
func TestIssueReconciler_KeepsRepositoriesAndIssuesIndependent(t *testing.T) {
	var mu sync.Mutex
	keys := make(map[IssueKey]int)
	completed := make(chan completion, 8)

	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(_ context.Context, repositoryID, issueNumber int) error {
			mu.Lock()
			keys[IssueKey{RepositoryID: repositoryID, IssueNumber: issueNumber}]++
			mu.Unlock()
			return nil
		},
		Complete: func(_ context.Context, _ int, deliveryID, _, _ string, _ time.Duration) error {
			completed <- completion{Delivery: deliveryID}
			return nil
		},
		Debounce: 20 * time.Millisecond,
		MaxWait:  time.Second,
		Timeout:  time.Second,
	})
	defer reconciler.Stop()

	reconciler.Enqueue(1, 10, 5, "a")
	reconciler.Enqueue(1, 10, 6, "b")
	reconciler.Enqueue(1, 11, 5, "c")
	waitForCompletions(t, completed, 3)

	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 3 {
		t.Fatalf("reconciliations = %v, want one per repository/issue pair", keys)
	}
	for key, count := range keys {
		if count != 1 {
			t.Fatalf("key %+v reconciled %d times, want 1", key, count)
		}
	}
}

func TestIssueReconciler_FailureCompletesEveryDeliveryAsFailed(t *testing.T) {
	completed := make(chan completion, 4)
	boom := errors.New("provider unavailable")

	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(context.Context, int, int) error { return boom },
		Complete: func(_ context.Context, _ int, deliveryID, status, errorMessage string, _ time.Duration) error {
			completed <- completion{Delivery: deliveryID, Status: status, Error: errorMessage}
			return nil
		},
		Debounce: 10 * time.Millisecond,
		MaxWait:  time.Second,
		Timeout:  time.Second,
	})
	defer reconciler.Stop()

	reconciler.Enqueue(9, 10, 5, "x")
	reconciler.Enqueue(9, 10, 5, "y")

	for _, result := range waitForCompletions(t, completed, 2) {
		if result.Status != "failed" {
			t.Fatalf("status = %q, want failed", result.Status)
		}
		if result.Error == "" {
			t.Fatal("failed completion lost the error message")
		}
	}
}

func TestIssueReconciler_StopRejectsNewWork(t *testing.T) {
	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(context.Context, int, int) error { return nil },
		Complete:  func(context.Context, int, string, string, string, time.Duration) error { return nil },
	})
	reconciler.Stop()
	if reconciler.Enqueue(1, 2, 3, "delivery") {
		t.Fatal("Enqueue accepted work after Stop")
	}
}

// TestIssueReconciler_TimedOutReconciliationStillCompletes verifies the outcome
// write does not reuse the expired reconciliation context; otherwise a stuck
// provider would leave the delivery pending forever.
func TestIssueReconciler_TimedOutReconciliationStillCompletes(t *testing.T) {
	completed := make(chan completion, 2)

	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(ctx context.Context, _, _ int) error {
			<-ctx.Done()
			return ctx.Err()
		},
		Complete: func(completeCtx context.Context, _ int, deliveryID, status, errorMessage string, _ time.Duration) error {
			if err := completeCtx.Err(); err != nil {
				t.Errorf("completion context already expired: %v", err)
			}
			completed <- completion{Delivery: deliveryID, Status: status, Error: errorMessage}
			return nil
		},
		Debounce: 5 * time.Millisecond,
		MaxWait:  time.Second,
		Timeout:  20 * time.Millisecond,
	})
	defer reconciler.Stop()

	reconciler.Enqueue(3, 10, 5, "timed-out")

	results := waitForCompletions(t, completed, 1)
	if results[0].Status != "failed" {
		t.Fatalf("status = %q, want failed", results[0].Status)
	}
	if results[0].Error == "" {
		t.Fatal("timed-out reconciliation lost its error message")
	}
}

// TestIssueReconciler_StopSettlesQueuedDeliveries verifies shutdown does not
// leave accepted deliveries pending forever.
func TestIssueReconciler_StopSettlesQueuedDeliveries(t *testing.T) {
	completed := make(chan completion, 4)

	reconciler := NewIssueReconciler(IssueReconcilerOptions{
		SyncIssue: func(context.Context, int, int) error {
			t.Error("syncIssue ran during Stop")
			return nil
		},
		Complete: func(_ context.Context, _ int, deliveryID, status, errorMessage string, _ time.Duration) error {
			completed <- completion{Delivery: deliveryID, Status: status, Error: errorMessage}
			return nil
		},
		Debounce: time.Hour,
		MaxWait:  time.Hour,
		Timeout:  time.Second,
	})

	reconciler.Enqueue(1, 10, 5, "queued-a")
	reconciler.Enqueue(1, 10, 5, "queued-b")
	reconciler.Stop()

	for _, result := range waitForCompletions(t, completed, 2) {
		if result.Status != "failed" {
			t.Fatalf("status = %q, want failed for a settled delivery", result.Status)
		}
		if result.Error == "" {
			t.Fatal("settled delivery lost its reason")
		}
	}
}
