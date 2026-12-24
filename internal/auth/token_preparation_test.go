//go:build test

package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type preparationEntropyBarrier struct {
	io.Reader
	arrived chan struct{}
	release chan struct{}
}

func (r *preparationEntropyBarrier) Read(p []byte) (int, error) {
	if len(p) == 16 {
		r.arrived <- struct{}{}
		<-r.release
	}
	return r.Reader.Read(p)
}

func TestPrepareTokenBoundsHashingAcrossManagersAndReleasesAdmission(t *testing.T) {
	barrier := &preparationEntropyBarrier{
		Reader:  rand.Reader,
		arrived: make(chan struct{}, cap(tokenPreparationSlots)),
		release: make(chan struct{}),
	}
	rand.Reader = barrier
	var release sync.Once
	var workers sync.WaitGroup
	t.Cleanup(func() {
		release.Do(func() { close(barrier.release) })
		workers.Wait()
		rand.Reader = barrier.Reader
	})
	type result struct {
		prepared *PreparedToken
		err      error
	}
	results := make(chan result, cap(tokenPreparationSlots))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for range cap(tokenPreparationSlots) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			// Separate managers must share the process-wide expensive-work bound.
			prepared, err := (&TokenManager{}).PrepareToken(ctx)
			results <- result{prepared, err}
		}()
	}
	for range cap(tokenPreparationSlots) {
		select {
		case <-barrier.arrived:
		case <-time.After(5 * time.Second):
			t.Fatal("hashing workers did not reach the salt barrier")
		}
	}
	if prepared, err := (&TokenManager{}).PrepareToken(context.Background()); prepared != nil || !errors.Is(err, ErrTokenPreparationBusy) {
		t.Fatalf("overload: prepared=%v err=%v", prepared, err)
	}
	cancel()
	release.Do(func() { close(barrier.release) })
	for range cap(tokenPreparationSlots) {
		r := <-results
		if r.prepared != nil || !errors.Is(r.err, context.Canceled) {
			t.Fatalf("cancelled preparation: prepared=%v err=%v", r.prepared, r.err)
		}
	}
	prepared, err := (&TokenManager{}).PrepareToken(context.Background())
	if err != nil {
		t.Fatalf("admission was not released: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(prepared.hash), []byte(prepared.token)); err != nil {
		t.Fatalf("prepared hash does not match credential: %v", err)
	}
}

func TestPrepareTokenRejectsAlreadyCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prepared, err := (&TokenManager{}).PrepareToken(ctx)
	if prepared != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("prepared=%v err=%v", prepared, err)
	}
	if n := len(tokenPreparationSlots); n != 0 {
		t.Fatalf("canceled preparation held %d permits", n)
	}
}
