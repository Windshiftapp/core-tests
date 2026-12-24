//go:build test

package services

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// WI-2118: the comment mirror dispatcher bounds concurrency, drops on a full
// queue, and cancels in-flight pushes on shutdown.
func TestCommentSyncDispatcherBoundsConcurrencyAndDrops(t *testing.T) {
	d := &commentSyncDispatcher{}
	release := make(chan struct{})
	atBound := make(chan struct{})
	var boundOnce sync.Once
	var active, maxActive atomic.Int64

	job := func(ctx context.Context) {
		n := active.Add(1)
		for {
			max := maxActive.Load()
			if n <= max || maxActive.CompareAndSwap(max, n) {
				break
			}
		}
		if n >= commentSyncConcurrency {
			boundOnce.Do(func() { close(atBound) })
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		active.Add(-1)
	}

	for i := 0; i < commentSyncConcurrency; i++ {
		if !d.enqueue(job) {
			t.Fatalf("enqueue %d rejected below capacity", i)
		}
	}
	select {
	case <-atBound:
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not reach the concurrency bound")
	}
	if got := maxActive.Load(); got > commentSyncConcurrency {
		t.Fatalf("max concurrent pushes = %d, want <= %d", got, commentSyncConcurrency)
	}

	for i := 0; i < commentSyncQueueSize; i++ {
		d.enqueue(job)
	}
	if d.enqueue(job) {
		t.Fatal("enqueue accepted a push past the queue capacity")
	}
	if d.dropped.Load() == 0 {
		t.Fatal("dropped count did not increase on overload")
	}

	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d.shutdown(ctx)
}

func TestCommentSyncDispatcherShutdownCancelsInFlight(t *testing.T) {
	d := &commentSyncDispatcher{}
	started := make(chan struct{})
	cancelled := make(chan struct{})
	d.enqueue(func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(cancelled)
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("push did not start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d.shutdown(ctx)

	select {
	case <-cancelled:
	default:
		t.Fatal("in-flight push was not cancelled on shutdown")
	}
	if !d.closed {
		t.Fatal("dispatcher not marked closed after shutdown")
	}
}
