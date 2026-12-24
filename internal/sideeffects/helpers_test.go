//go:build test

package sideeffects

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fakeClock is a mutex-guarded clock so worker goroutines and the test can
// read and advance it without a data race.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1700000000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// recordingHandler records admitted candidates and can override behavior with
// fn.
type recordingHandler struct {
	mu  sync.Mutex
	got []Candidate
	fn  func(context.Context, Candidate) error
}

func (h *recordingHandler) Handle(ctx context.Context, candidate Candidate) error {
	if h.fn != nil {
		return h.fn(ctx, candidate)
	}
	h.mu.Lock()
	h.got = append(h.got, candidate)
	h.mu.Unlock()
	return nil
}

func (h *recordingHandler) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

func (h *recordingHandler) candidates() []Candidate {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Candidate(nil), h.got...)
}

// newTestLane builds a lane with test-friendly defaults, applying mutate to
// override individual limits.
func newTestLane(t *testing.T, handler Handler, mutate func(*LaneConfig)) *Lane {
	t.Helper()
	cfg := LaneConfig{
		Name:             "test",
		Capacity:         8,
		ByteCapacity:     1024,
		MaxPayloadBytes:  256,
		MaxEventAge:      time.Minute,
		Workers:          1,
		ExecutionTimeout: time.Second,
		Handler:          handler,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	lane, err := NewLane(cfg)
	if err != nil {
		t.Fatalf("NewLane: %v", err)
	}
	return lane
}

// waitFor polls cond until it is true or the timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !cond() {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("condition not met within %s", timeout)
		}
	}
}

func mustAdmit(t *testing.T, lane *Lane, candidate Candidate) {
	t.Helper()
	ok, reason := lane.TryAdmit(candidate)
	if !ok {
		t.Fatalf("TryAdmit(%q) dropped: %s", candidate.EventType, reason)
	}
}
