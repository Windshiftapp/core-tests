//go:build test

package scheduler

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/llm"
	"windshift/internal/testutils"
)

// concurrencyProbeClient blocks inside Complete so the test can observe how
// many generations run at once and whether shutdown cancels them.
type concurrencyProbeClient struct {
	active    atomic.Int64
	maxActive atomic.Int64
	entered   chan struct{}
	atBound   chan struct{}
	release   chan struct{}
	enteredOn sync.Once
	boundOn   sync.Once
}

func (c *concurrencyProbeClient) Complete(ctx context.Context, _ llm.CompletionRequest) (*llm.CompletionResponse, error) {
	n := c.active.Add(1)
	defer c.active.Add(-1)
	for {
		max := c.maxActive.Load()
		if n <= max || c.maxActive.CompareAndSwap(max, n) {
			break
		}
	}
	c.enteredOn.Do(func() { close(c.entered) })
	if n >= briefingConcurrency {
		c.boundOn.Do(func() { close(c.atBound) })
	}
	select {
	case <-c.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &llm.CompletionResponse{
		Choices: []llm.Choice{{Message: llm.Message{Role: "assistant", Content: "briefing body"}}},
	}, nil
}

func (c *concurrencyProbeClient) Health(context.Context) error { return nil }
func (c *concurrencyProbeClient) Available() bool              { return true }

func seedBriefingUsers(t *testing.T, scheduler *BriefingScheduler, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		userID := insertBriefingTestUser(t, scheduler.db,
			fmt.Sprintf("fanout%d@example.test", i), fmt.Sprintf("fanout%d", i), fmt.Sprintf("Fan %d", i))
		wsID := testutils.InsertID(t, scheduler.db, `
			INSERT INTO workspaces(name, key, is_personal, owner_id, active)
			VALUES (?, ?, true, ?, true)`, fmt.Sprintf("Fanout %d", i), fmt.Sprintf("FN%d", i), userID)
		insertBriefingItem(t, scheduler.db, wsID, userID, fmt.Sprintf("Fanout item %d", i))
	}
}

// WI-2123: goroutine admission is bounded by the worker pool, not one goroutine
// per user.
func TestBriefingSchedulerBoundsConcurrentGeneration(t *testing.T) {
	client := &concurrencyProbeClient{
		entered: make(chan struct{}),
		atBound: make(chan struct{}),
		release: make(chan struct{}),
	}
	scheduler, _ := newBriefingSchedulerForTest(t, client)
	seedBriefingUsers(t, scheduler, 40)

	done := make(chan struct{})
	go func() {
		scheduler.generateAllBriefings(make(chan struct{}))
		close(done)
	}()

	select {
	case <-client.atBound:
	case <-time.After(15 * time.Second):
		t.Fatal("workers did not reach the concurrency bound")
	}
	if got := client.maxActive.Load(); got > briefingConcurrency {
		t.Fatalf("max concurrent generations = %d, want <= %d", got, briefingConcurrency)
	}
	close(client.release)
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("generateAllBriefings did not finish")
	}
}

// WI-2123: closing the stop channel cancels in-flight LLM generation.
func TestBriefingSchedulerCancelsInFlightGenerationOnStop(t *testing.T) {
	client := &concurrencyProbeClient{
		entered: make(chan struct{}),
		atBound: make(chan struct{}),
		release: make(chan struct{}),
	}
	scheduler, _ := newBriefingSchedulerForTest(t, client)
	seedBriefingUsers(t, scheduler, 1)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		scheduler.generateAllBriefings(stop)
		close(done)
	}()

	select {
	case <-client.entered:
	case <-time.After(15 * time.Second):
		t.Fatal("generation did not start")
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("generateAllBriefings did not return after stop")
	}
}

// WI-2123: Stop joins the in-flight run instead of returning while it runs.
func TestBriefingSchedulerStopJoinsInFlightRun(t *testing.T) {
	client := &concurrencyProbeClient{
		entered: make(chan struct{}),
		atBound: make(chan struct{}),
		release: make(chan struct{}),
	}
	scheduler, _ := newBriefingSchedulerForTest(t, client)
	seedBriefingUsers(t, scheduler, 1)

	scheduler.Start()
	select {
	case <-client.entered:
	case <-time.After(15 * time.Second):
		scheduler.Stop()
		t.Fatal("generation did not start")
	}

	stopped := make(chan struct{})
	go func() {
		scheduler.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(briefingShutdownTimeout + 5*time.Second):
		t.Fatal("Stop did not return within the bounded shutdown")
	}
}
