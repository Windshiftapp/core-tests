package middleware

import (
	"testing"
	"time"
)

func testLockoutClock(now *time.Time) *LoginLockout {
	lockout := NewLoginLockout()
	lockout.now = func() time.Time { return *now }
	return lockout
}

func recordAccountFailures(lockout *LoginLockout, userID, count int) {
	for i := 0; i < count; i++ {
		lockout.RecordFailedAccountLogin(userID)
	}
}

func requireAccountLockDuration(t *testing.T, lockout *LoginLockout, userID int, want time.Duration) {
	t.Helper()
	locked, duration := lockout.IsAccountLockedOut(userID)
	if !locked {
		t.Fatalf("account %d is not locked, want %s", userID, want)
	}
	if duration < want-time.Second || duration > want {
		t.Fatalf("lockout duration = %s, want %s", duration, want)
	}
}

func TestLoginLockoutAccountThresholdsAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	lockout := testLockoutClock(&now)

	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts-1)
	if locked, _ := lockout.IsAccountLockedOut(7); locked {
		t.Fatalf("account locked after %d failures, want the first threshold at %d", accountLockoutFirstAttempts-1, accountLockoutFirstAttempts)
	}
	if got := lockout.GetAccountFailedAttemptCount(7); got != accountLockoutFirstAttempts-1 {
		t.Fatalf("account failures = %d, want %d", got, accountLockoutFirstAttempts-1)
	}

	recordAccountFailures(lockout, 7, 1)
	requireAccountLockDuration(t, lockout, 7, time.Minute)

	if locked, _ := lockout.IsAccountLockedOut(8); locked {
		t.Fatal("unrelated account was locked")
	}

	lockout.RecordSuccessfulAccountLogin(7)
	if locked, _ := lockout.IsAccountLockedOut(7); locked {
		t.Fatal("successful login did not clear the account lockout")
	}
	if got := lockout.GetAccountFailedAttemptCount(7); got != 0 {
		t.Fatalf("account failures after success = %d, want 0", got)
	}
}

func TestLoginLockoutAccountExpiryStartsFreshWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	lockout := testLockoutClock(&now)

	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts)
	requireAccountLockDuration(t, lockout, 7, time.Minute)

	now = now.Add(time.Minute + time.Second)
	if locked, _ := lockout.IsAccountLockedOut(7); locked {
		t.Fatal("expired lockout still reports locked")
	}

	// One failure after expiry starts a new window and is tolerated; the
	// cumulative total still carries into the next cooldown tier.
	recordAccountFailures(lockout, 7, 1)
	if locked, _ := lockout.IsAccountLockedOut(7); locked {
		t.Fatal("one failure after an expired lockout re-locked the account")
	}
	if got := lockout.GetAccountFailedAttemptCount(7); got != 1 {
		t.Fatalf("account failures after expiry = %d, want 1", got)
	}

	lockout.mu.Lock()
	total := lockout.accounts[7].total
	lockout.mu.Unlock()
	if total != accountLockoutFirstAttempts+1 {
		t.Fatalf("account escalation total = %d, want %d", total, accountLockoutFirstAttempts+1)
	}
}

func TestLoginLockoutAccountEscalationAcrossWindows(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	lockout := testLockoutClock(&now)

	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts)
	requireAccountLockDuration(t, lockout, 7, time.Minute)

	lockout.mu.Lock()
	expiry := lockout.accounts[7].lockedUntil
	lockout.mu.Unlock()

	// Move partway into the cooldown, then prove attempts during it neither
	// extend the deadline nor advance the history.
	now = now.Add(20 * time.Second)
	recordAccountFailures(lockout, 7, 4)
	lockout.mu.Lock()
	count, total := lockout.accounts[7].count, lockout.accounts[7].total
	afterAttempts := lockout.accounts[7].lockedUntil
	lockout.mu.Unlock()
	if count != accountLockoutFirstAttempts || total != accountLockoutFirstAttempts {
		t.Fatalf("attempts during lock changed count/total = %d/%d, want %d/%d", count, total, accountLockoutFirstAttempts, accountLockoutFirstAttempts)
	}
	if !afterAttempts.Equal(expiry) {
		t.Fatalf("attempts during lock moved the expiry from %s to %s", expiry, afterAttempts)
	}
	requireAccountLockDuration(t, lockout, 7, 40*time.Second)

	now = now.Add(41 * time.Second)
	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts)
	requireAccountLockDuration(t, lockout, 7, 5*time.Minute)

	now = now.Add(5*time.Minute + time.Second)
	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts)
	requireAccountLockDuration(t, lockout, 7, 5*time.Minute)

	now = now.Add(5*time.Minute + time.Second)
	recordAccountFailures(lockout, 7, accountLockoutFirstAttempts)
	requireAccountLockDuration(t, lockout, 7, 15*time.Minute)
}

func TestLoginLockoutAccountReservationBoundsConcurrentVerifications(t *testing.T) {
	lockout := NewLoginLockout()

	for i := 0; i < accountLockoutFirstAttempts; i++ {
		if reserved, _ := lockout.ReserveAccountAttempt(7); !reserved {
			t.Fatalf("reservation %d denied below the threshold", i+1)
		}
	}
	if reserved, _ := lockout.ReserveAccountAttempt(7); reserved {
		t.Fatal("reserved more concurrent verifications than the threshold")
	}

	lockout.FinishAccountAttempt(7, false)
	if reserved, _ := lockout.ReserveAccountAttempt(7); reserved {
		t.Fatal("reserved another slot while the window was still full")
	}

	lockout.FinishAccountAttempt(7, true)
	if reserved, _ := lockout.ReserveAccountAttempt(7); !reserved {
		t.Fatal("success did not free the account window")
	}
	lockout.AbortAccountAttempt(7)
}

func TestLoginLockoutAccountIgnoresInvalidUser(t *testing.T) {
	lockout := NewLoginLockout()
	lockout.RecordFailedAccountLogin(0)
	lockout.RecordFailedAccountLogin(-1)
	if got := lockout.GetAccountFailedAttemptCount(0); got != 0 {
		t.Fatalf("invalid account recorded %d failures", got)
	}
	if locked, _ := lockout.IsAccountLockedOut(0); locked {
		t.Fatal("invalid account reported locked")
	}
	if reserved, _ := lockout.ReserveAccountAttempt(0); !reserved {
		t.Fatal("invalid account was denied reservation")
	}
}
