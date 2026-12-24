//go:build test

package sideeffects

import (
	"context"
	"testing"
	"time"
)

func newTestStaging(t *testing.T, mutate func(*StagingConfig)) *Staging {
	t.Helper()
	cfg := StagingConfig{MaxEvents: 4, MaxBytes: 1024, MaxPayloadBytes: 256, MaxEventAge: time.Minute}
	if mutate != nil {
		mutate(&cfg)
	}
	staging, err := NewStaging(cfg)
	if err != nil {
		t.Fatalf("NewStaging: %v", err)
	}
	return staging
}

func TestStagingPublishesOnceAfterCommit(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	staging := newTestStaging(t, nil)
	if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Key: "1", Payload: []byte("aa")}); !ok {
		t.Fatalf("Stage a: %s", reason)
	}
	if ok, reason := staging.Stage(lane, Candidate{EventType: "b", Key: "2", Payload: []byte("bb")}); !ok {
		t.Fatalf("Stage b: %s", reason)
	}
	if count, bytes := staging.Pending(); count != 2 || bytes != 4 {
		t.Fatalf("Pending = %d/%d, want 2/4", count, bytes)
	}
	// Staged candidates hold lane budget before publication.
	if stats := lane.Stats(); stats.CountUsed != 2 {
		t.Fatalf("staged candidates did not reserve lane budget: %+v", stats)
	}

	if published := staging.Publish(); published != 2 {
		t.Fatalf("Publish = %d, want 2", published)
	}
	waitFor(t, time.Second, func() bool { return handler.count() == 2 })
	if count, _ := staging.Pending(); count != 0 {
		t.Fatalf("staging not emptied after publish: %d", count)
	}
	waitFor(t, time.Second, func() bool { return lane.Stats().CountUsed == 0 })
}

func TestStagingDiscardPublishesNothing(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	staging := newTestStaging(t, nil)
	if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("a")}); !ok {
		t.Fatalf("Stage: %s", reason)
	}
	if discarded := staging.Discard(); discarded != 1 {
		t.Fatalf("Discard = %d, want 1", discarded)
	}
	if published := staging.Publish(); published != 0 {
		t.Fatalf("Publish after discard = %d, want 0", published)
	}
	if handler.count() != 0 {
		t.Fatal("discarded candidate reached the handler")
	}
	if stats := lane.Stats(); stats.CountUsed != 0 {
		t.Fatalf("discard leaked lane budget: %+v", stats)
	}
}

func TestStagingSavepointRollbackDiscardsSuffix(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	staging := newTestStaging(t, nil)
	if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Key: "before", Payload: []byte("a")}); !ok {
		t.Fatalf("Stage before: %s", reason)
	}
	mark := staging.Mark()
	if ok, reason := staging.Stage(lane, Candidate{EventType: "b", Key: "after", Payload: []byte("b")}); !ok {
		t.Fatalf("Stage after: %s", reason)
	}

	if discarded := staging.RollbackTo(mark); discarded != 1 {
		t.Fatalf("RollbackTo = %d, want 1", discarded)
	}
	if count, bytes := staging.Pending(); count != 1 || bytes != 1 {
		t.Fatalf("Pending after rollback = %d/%d, want 1/1", count, bytes)
	}
	if stats := lane.Stats(); stats.CountUsed != 1 {
		t.Fatalf("savepoint rollback released the wrong budget: %+v", stats)
	}

	if published := staging.Publish(); published != 1 {
		t.Fatalf("Publish = %d, want 1", published)
	}
	waitFor(t, time.Second, func() bool { return handler.count() == 1 })
	if key := handler.candidates()[0].Key; key != "before" {
		t.Fatalf("published %q, want the pre-savepoint candidate", key)
	}
}

func TestStagingEnforcesPerTransactionLimits(t *testing.T) {
	lane := newTestLane(t, &recordingHandler{}, nil)
	defer func() { _ = lane.Shutdown(context.Background()) }()

	t.Run("event count", func(t *testing.T) {
		staging := newTestStaging(t, func(cfg *StagingConfig) { cfg.MaxEvents = 1 })
		if ok, _ := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("a")}); !ok {
			t.Fatal("first stage rejected")
		}
		if ok, reason := staging.Stage(lane, Candidate{EventType: "b", Payload: []byte("b")}); ok || reason != DropStagingLimit {
			t.Fatalf("expected staging limit, got ok=%v reason=%q", ok, reason)
		}
		staging.Discard()
	})

	t.Run("byte budget", func(t *testing.T) {
		staging := newTestStaging(t, func(cfg *StagingConfig) { cfg.MaxBytes = 2 })
		if ok, _ := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("ab")}); !ok {
			t.Fatal("first stage rejected")
		}
		if ok, reason := staging.Stage(lane, Candidate{EventType: "b", Payload: []byte("c")}); ok || reason != DropStagingLimit {
			t.Fatalf("expected staging limit, got ok=%v reason=%q", ok, reason)
		}
		staging.Discard()
	})

	t.Run("payload size", func(t *testing.T) {
		staging := newTestStaging(t, func(cfg *StagingConfig) { cfg.MaxPayloadBytes = 1 })
		if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("ab")}); ok || reason != DropOversized {
			t.Fatalf("expected oversized, got ok=%v reason=%q", ok, reason)
		}
	})

	t.Run("event age", func(t *testing.T) {
		clock := newFakeClock()
		staging := newTestStaging(t, func(cfg *StagingConfig) {
			cfg.MaxEventAge = time.Second
			cfg.Clock = clock.Now
		})
		candidate := Candidate{EventType: "a", Payload: []byte("a"), OccurredAt: clock.Now().Add(-2 * time.Second)}
		if ok, reason := staging.Stage(lane, candidate); ok || reason != DropExpired {
			t.Fatalf("expected expired, got ok=%v reason=%q", ok, reason)
		}
	})
}

func TestStagingHoldsLaneBudgetUntilPublishOrDiscard(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.Capacity = 1
		cfg.ByteCapacity = 256
	})
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	staging := newTestStaging(t, nil)
	if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("a")}); !ok {
		t.Fatalf("Stage: %s", reason)
	}
	if ok, reason := lane.TryAdmit(Candidate{EventType: "b", Payload: []byte("b")}); ok || reason != DropFull {
		t.Fatalf("expected the staged candidate to hold lane budget, got ok=%v reason=%q", ok, reason)
	}

	staging.Discard()
	if ok, reason := lane.TryAdmit(Candidate{EventType: "b", Payload: []byte("b")}); !ok {
		t.Fatalf("budget not released by discard: %s", reason)
	}
}

func TestStagingPublishDropsWhenLaneClosed(t *testing.T) {
	lane := newTestLane(t, &recordingHandler{}, nil)
	staging := newTestStaging(t, nil)
	if ok, reason := staging.Stage(lane, Candidate{EventType: "a", Payload: []byte("a")}); !ok {
		t.Fatalf("Stage: %s", reason)
	}
	if err := lane.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if published := staging.Publish(); published != 0 {
		t.Fatalf("Publish to a closed lane = %d, want 0", published)
	}
	if count, bytes := staging.Pending(); count != 0 || bytes != 0 {
		t.Fatalf("staging not emptied: %d/%d", count, bytes)
	}
	if stats := lane.Stats(); stats.CountUsed != 0 {
		t.Fatalf("closed-lane publish leaked budget: %+v", stats)
	}
}

func TestStagingRejectsInvalidConfig(t *testing.T) {
	cases := map[string]StagingConfig{
		"zero events":  {MaxBytes: 1, MaxPayloadBytes: 1, MaxEventAge: time.Second},
		"zero bytes":   {MaxEvents: 1, MaxPayloadBytes: 1, MaxEventAge: time.Second},
		"zero payload": {MaxEvents: 1, MaxBytes: 1, MaxEventAge: time.Second},
		"zero age":     {MaxEvents: 1, MaxBytes: 1, MaxPayloadBytes: 1},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewStaging(cfg); err == nil {
				t.Fatalf("NewStaging accepted invalid config %q", name)
			}
		})
	}
}
