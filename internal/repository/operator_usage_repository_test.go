//go:build test

package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"windshift/internal/operatorcontrols"
	"windshift/internal/testutils"
)

func TestOperatorUsageConcurrentReservationAndRestart(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	repo := NewOperatorUsageRepository(db.Database)
	const contenders = 16
	var wg sync.WaitGroup
	results := make(chan error, contenders)
	for range contenders {
		wg.Go(func() { results <- repo.Reserve(context.Background(), "test", 42, 1, 1) })
	}
	wg.Wait()
	close(results)
	admitted := 0
	for err := range results {
		if err == nil {
			admitted++
			continue
		}
		var limited *operatorcontrols.LimitError
		if !errors.As(err, &limited) || limited.Resource != "test" {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if admitted != 1 {
		t.Fatalf("admitted %d, want 1", admitted)
	}
	restarted := NewOperatorUsageRepository(db.Database)
	if used, err := restarted.Used(context.Background(), "test", 42); err != nil || used != 1 {
		t.Fatalf("used=%d err=%v", used, err)
	}
	if err := restarted.Refund(context.Background(), "test", 42, 1); err != nil {
		t.Fatal(err)
	}
	if used, err := restarted.Used(context.Background(), "test", 42); err != nil || used != 0 {
		t.Fatalf("after refund used=%d err=%v", used, err)
	}
	if err := restarted.Reserve(context.Background(), "test", 43, 1, 1); err != nil {
		t.Fatalf("new interval: %v", err)
	}
}

func TestOperatorBudgetSettlementIsIdempotentAndSurvivesCanceledCaller(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	repo := NewOperatorUsageRepository(db.Database)
	now := func() time.Time { return time.Unix(1800000000, 0) }
	controls, err := operatorcontrols.NewWithClock(operatorcontrols.Policy{}, repo, now)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	finish, err := controls.Reserve(ctx, "test", 10, 10, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := finish(3); err != nil {
		t.Fatal(err)
	}
	if err := finish(0); err != nil {
		t.Fatal(err)
	}
	if used, err := controls.Used(context.Background(), "test", 24*time.Hour); err != nil || used != 3 {
		t.Fatalf("used=%d err=%v", used, err)
	}
	finish, err = controls.Reserve(context.Background(), "test", 7, 10, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash/ambiguous effect: do not settle this reservation.
	_ = finish
	restarted, err := operatorcontrols.NewWithClock(operatorcontrols.Policy{}, NewOperatorUsageRepository(db.Database), now)
	if err != nil {
		t.Fatal(err)
	}
	if used, err := restarted.Used(context.Background(), "test", 24*time.Hour); err != nil || used != 10 {
		t.Fatalf("restart used=%d err=%v", used, err)
	}
}
