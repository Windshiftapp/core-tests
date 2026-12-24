//go:build test

package sideeffects

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLaneAdmitsAndExecutes(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	mustAdmit(t, lane, Candidate{EventType: "notification.requested", Key: "k1", Payload: []byte("hello")})
	waitFor(t, time.Second, func() bool { return lane.Stats().CountUsed == 0 })

	stats := lane.Stats()
	if stats.Admitted != 1 || stats.Processed != 1 || stats.Failed != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if stats.CountUsed != 0 || stats.BytesUsed != 0 {
		t.Fatalf("budget not released: count=%d bytes=%d", stats.CountUsed, stats.BytesUsed)
	}
	got := handler.candidates()[0]
	if got.Key != "k1" || string(got.Payload) != "hello" || got.EventType != "notification.requested" {
		t.Fatalf("handler saw %+v", got)
	}
}

func TestLaneCopiesPayload(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	payload := []byte("original")
	mustAdmit(t, lane, Candidate{EventType: "x", Payload: payload})
	payload[0] = 'X'

	waitFor(t, time.Second, func() bool { return handler.count() == 1 })
	if got := string(handler.candidates()[0].Payload); got != "original" {
		t.Fatalf("lane retained caller buffer: got %q", got)
	}
}

func TestLaneDropsWhenFull(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	handler := &recordingHandler{fn: func(ctx context.Context, _ Candidate) error {
		started <- struct{}{}
		<-release
		return nil
	}}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.Capacity = 1
		cfg.ByteCapacity = 256
		cfg.Workers = 1
	})
	lane.Start(context.Background())
	defer func() {
		close(release)
		_ = lane.Shutdown(context.Background())
	}()

	mustAdmit(t, lane, Candidate{EventType: "a", Payload: []byte("a")})
	<-started

	ok, reason := lane.TryAdmit(Candidate{EventType: "b", Payload: []byte("b")})
	if ok || reason != DropFull {
		t.Fatalf("expected full drop, got ok=%v reason=%q", ok, reason)
	}
	stats := lane.Stats()
	if stats.Active != 1 || stats.Queued != 0 {
		t.Fatalf("capacity not held by active work: %+v", stats)
	}
	if stats.Dropped[DropFull] != 1 {
		t.Fatalf("full drop not counted: %+v", stats.Dropped)
	}
}

func TestLaneDropsOversized(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) { cfg.MaxPayloadBytes = 4 })
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	ok, reason := lane.TryAdmit(Candidate{EventType: "x", Payload: []byte("12345")})
	if ok || reason != DropOversized {
		t.Fatalf("expected oversized drop, got ok=%v reason=%q", ok, reason)
	}
	if handler.count() != 0 {
		t.Fatal("oversized candidate reached the handler")
	}
	if lane.Stats().Dropped[DropOversized] != 1 {
		t.Fatalf("oversized drop not counted: %+v", lane.Stats().Dropped)
	}
}

func TestLaneDropsExpiredAtAdmission(t *testing.T) {
	clock := newFakeClock()
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.MaxEventAge = time.Second
		cfg.Clock = clock.Now
	})
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	ok, reason := lane.TryAdmit(Candidate{
		EventType:  "x",
		Payload:    []byte("x"),
		OccurredAt: clock.Now().Add(-2 * time.Second),
	})
	if ok || reason != DropExpired {
		t.Fatalf("expected expired drop, got ok=%v reason=%q", ok, reason)
	}
}

func TestLaneExpiresQueuedEventBeforeExecution(t *testing.T) {
	clock := newFakeClock()
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.MaxEventAge = time.Second
		cfg.Clock = clock.Now
	})

	mustAdmit(t, lane, Candidate{EventType: "x", Payload: []byte("x"), OccurredAt: clock.Now()})
	clock.Advance(2 * time.Second)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	waitFor(t, time.Second, func() bool { return lane.Stats().CountUsed == 0 })
	if got := lane.Stats().Dropped[DropExpired]; got != 1 {
		t.Fatalf("expired drops = %d, want 1", got)
	}
	if handler.count() != 0 {
		t.Fatal("expired queued candidate reached the handler")
	}
	if stats := lane.Stats(); stats.CountUsed != 0 {
		t.Fatalf("expired candidate leaked budget: %+v", stats)
	}
}

func TestLaneRecoversHandlerPanic(t *testing.T) {
	var calls atomic.Int64
	handler := &recordingHandler{fn: func(context.Context, Candidate) error {
		if calls.Add(1) == 1 {
			panic("boom")
		}
		return nil
	}}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	mustAdmit(t, lane, Candidate{EventType: "a", Payload: []byte("1")})
	waitFor(t, time.Second, func() bool { return lane.Stats().Failed == 1 })

	mustAdmit(t, lane, Candidate{EventType: "b", Payload: []byte("2")})
	waitFor(t, time.Second, func() bool { return lane.Stats().Processed == 1 })
}

func TestLaneHandlerTimeout(t *testing.T) {
	handler := &recordingHandler{fn: func(ctx context.Context, _ Candidate) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) { cfg.ExecutionTimeout = 20 * time.Millisecond })
	lane.Start(context.Background())
	defer func() { _ = lane.Shutdown(context.Background()) }()

	mustAdmit(t, lane, Candidate{EventType: "x", Payload: []byte("x")})
	waitFor(t, time.Second, func() bool { return lane.Stats().CountUsed == 0 })
	if got := lane.Stats().TimedOut; got != 1 {
		t.Fatalf("timeouts = %d, want 1", got)
	}
	if stats := lane.Stats(); stats.CountUsed != 0 {
		t.Fatalf("timed-out candidate leaked budget: %+v", stats)
	}
}

func TestLaneShutdownDiscardsQueued(t *testing.T) {
	handler := &recordingHandler{fn: func(ctx context.Context, _ Candidate) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.Capacity = 8
		cfg.ByteCapacity = 1024
		cfg.Workers = 1
		cfg.ExecutionTimeout = time.Hour
	})
	lane.Start(context.Background())

	for i := 0; i < 4; i++ {
		mustAdmit(t, lane, Candidate{EventType: "x", Payload: []byte("x")})
	}
	waitFor(t, time.Second, func() bool { return lane.Stats().Active == 1 })

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := lane.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	stats := lane.Stats()
	if stats.CountUsed != 0 || stats.BytesUsed != 0 {
		t.Fatalf("shutdown leaked budget: count=%d bytes=%d", stats.CountUsed, stats.BytesUsed)
	}
	if stats.ShutdownDiscarded != 3 {
		t.Fatalf("expected 3 queued candidates discarded, got %d (%+v)", stats.ShutdownDiscarded, stats)
	}
	if stats.TimedOut != 1 {
		t.Fatalf("expected the active handler to be canceled, got timedOut=%d", stats.TimedOut)
	}
}

func TestLaneRejectsInvalidConfig(t *testing.T) {
	base := func() LaneConfig {
		return LaneConfig{
			Name: "test", Capacity: 1, ByteCapacity: 1, MaxPayloadBytes: 1,
			MaxEventAge: time.Second, Workers: 1, ExecutionTimeout: time.Second,
			Handler: HandlerFunc(func(context.Context, Candidate) error { return nil }),
		}
	}
	cases := map[string]func(*LaneConfig){
		"no name":           func(cfg *LaneConfig) { cfg.Name = "" },
		"zero capacity":     func(cfg *LaneConfig) { cfg.Capacity = 0 },
		"zero bytes":        func(cfg *LaneConfig) { cfg.ByteCapacity = 0 },
		"zero payload":      func(cfg *LaneConfig) { cfg.MaxPayloadBytes = 0 },
		"zero age":          func(cfg *LaneConfig) { cfg.MaxEventAge = 0 },
		"zero workers":      func(cfg *LaneConfig) { cfg.Workers = 0 },
		"zero exec timeout": func(cfg *LaneConfig) { cfg.ExecutionTimeout = 0 },
		"missing handler":   func(cfg *LaneConfig) { cfg.Handler = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := base()
			mutate(&cfg)
			if _, err := NewLane(cfg); err == nil {
				t.Fatalf("NewLane accepted invalid config %q", name)
			}
		})
	}
}

func TestLaneConcurrentAdmissionAndShutdown(t *testing.T) {
	handler := &recordingHandler{fn: func(context.Context, Candidate) error { return nil }}
	lane := newTestLane(t, handler, func(cfg *LaneConfig) {
		cfg.Capacity = 64
		cfg.ByteCapacity = 4096
		cfg.Workers = 4
	})
	lane.Start(context.Background())

	var producers sync.WaitGroup
	for i := 0; i < 8; i++ {
		producers.Add(1)
		go func() {
			defer producers.Done()
			for j := 0; j < 50; j++ {
				lane.TryAdmit(Candidate{EventType: "x", Payload: []byte("x")})
			}
		}()
	}

	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- lane.Shutdown(context.Background()) }()
	producers.Wait()
	if err := <-shutdownDone; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if stats := lane.Stats(); stats.CountUsed != 0 || stats.BytesUsed != 0 {
		t.Fatalf("concurrent shutdown leaked budget: %+v", stats)
	}
}

func TestLaneRepeatedShutdownIsSafe(t *testing.T) {
	handler := &recordingHandler{}
	lane := newTestLane(t, handler, nil)
	lane.Start(context.Background())

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := lane.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		}()
	}
	wg.Wait()
	if _, reason := lane.TryAdmit(Candidate{EventType: "x", Payload: []byte("x")}); reason != DropClosed {
		t.Fatalf("expected closed drop after shutdown, got %q", reason)
	}
}
