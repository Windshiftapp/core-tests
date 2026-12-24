//go:build test

package services

import (
	"fmt"
	"testing"
	"time"

	"windshift/internal/repository"
)

// TestInactivitySweeperAdvancesPastMarkedRows is the WI-2292 regression guard:
// the batch limit used to apply before the already-fired marks were excluded,
// so once the oldest BatchSize rows were marked, later eligible rows never
// fired. The sweep must keep making progress across more than two batches.
func TestInactivitySweeperAdvancesPastMarkedRows(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	f.insertInactiveAction(t, 24)
	f.sweeper.config.BatchSize = 2

	const items = 5
	for i := 0; i < items; i++ {
		f.insertItem(t, fmt.Sprintf("stale-%d", i), f.openStatus, 0, now.Add(-48*time.Hour))
	}

	// Three batches at two rows each: 2, 2, 1.
	total := 0
	for sweep := 0; sweep < 4; sweep++ {
		total += f.sweeper.SweepOnce(now)
	}
	if total != items {
		t.Fatalf("sweeps emitted %d events, want %d beyond the marked rows", total, items)
	}
	if got := len(f.emitter.emitted); got != items {
		t.Fatalf("emitter saw %d events, want %d", got, items)
	}

	// Every item is marked for the same stale period, so nothing re-fires.
	if emitted := f.sweeper.SweepOnce(now.Add(time.Hour)); emitted != 0 {
		t.Fatalf("re-sweep emitted %d, want 0 for the same stale period", emitted)
	}
}

// TestInactivitySweeperUsesLatestActivityNotOldestComment guards the timestamp
// choice: an edit after an old comment is activity, so the item must not be
// treated as stale based on the older comment.
func TestInactivitySweeperUsesLatestActivityNotOldestComment(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	f.insertInactiveAction(t, 24)

	item := f.insertItem(t, "fresh edit, old comment", f.openStatus, 0, now.Add(-1*time.Hour))
	f.insertComment(t, item, now.Add(-72*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("emitted = %d, want 0: the recent edit is newer than the old comment", emitted)
	}
}

// TestInactivitySweeperNormalizesMixedTimestampFormats guards the comparison
// order: a driver-bound edit ("...T...Z") and a default comment
// ("... ...") are different text shapes, and comparing the raw text can pick
// the earlier instant. The later edit must win after normalization.
func TestInactivitySweeperNormalizesMixedTimestampFormats(t *testing.T) {
	f := newInactivityFixture(t)
	f.insertInactiveAction(t, 4)
	item := f.insertItem(t, "mixed timestamp formats", f.openStatus, 0, time.Now().UTC())
	if _, err := f.db.Exec(`UPDATE items SET updated_at = ? WHERE id = ?`, "2026-11-20 12:00:00", item); err != nil {
		t.Fatalf("set space-format updated_at: %v", err)
	}
	if _, err := f.db.Exec(`
		INSERT INTO comments (item_id, author_id, content, is_private, created_at, updated_at)
		VALUES (?, 1, 'old', false, '2026-11-20T08:00:00Z', '2026-11-20T08:00:00Z')
	`, item); err != nil {
		t.Fatalf("insert T-format comment: %v", err)
	}

	// Cutoff 09:00: the noon edit is the latest activity, so the item is not stale.
	if emitted := f.sweeper.SweepOnce(time.Date(2026, 11, 20, 13, 0, 0, 0, time.UTC)); emitted != 0 {
		t.Fatalf("emitted = %d, want 0: the noon edit is newer than the 08:00 comment", emitted)
	}
	// Cutoff 13:00: both timestamps are stale, so it fires once.
	if emitted := f.sweeper.SweepOnce(time.Date(2026, 11, 20, 17, 0, 0, 0, time.UTC)); emitted != 1 {
		t.Fatalf("emitted = %d, want 1 once the noon edit is past the cutoff", emitted)
	}
}

// TestInactivitySweeperUsesCommentWhenEditTimestampIsNull guards the nullable
// items.updated_at column: SQLite's scalar MAX returns NULL when any argument
// is NULL, which would drop a dated comment. The later of the timestamps that
// exist must win on both engines.
func TestInactivitySweeperUsesCommentWhenEditTimestampIsNull(t *testing.T) {
	f := newInactivityFixture(t)
	f.insertInactiveAction(t, 24)
	item := f.insertItem(t, "null edit", f.openStatus, 0, time.Now().UTC())
	if _, err := f.db.Exec(`UPDATE items SET updated_at = NULL WHERE id = ?`, item); err != nil {
		t.Fatalf("null updated_at: %v", err)
	}
	stale := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	if _, err := f.db.Exec(`
		INSERT INTO comments (item_id, author_id, content, is_private, created_at, updated_at)
		VALUES (?, 1, 'stale', false, ?, ?)
	`, item, stale, stale); err != nil {
		t.Fatalf("insert comment: %v", err)
	}

	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("emitted = %d, want 1: the dated comment is the item's activity", emitted)
	}
}

// TestActionTriggerMarkUpsertOnlyWritesNewerActivity pins the race-safe write:
// only the replica whose activity is newer than the stored mark writes and
// emits; a concurrent sweep with the same or older activity is a no-op.
func TestActionTriggerMarkUpsertOnlyWritesNewerActivity(t *testing.T) {
	f := newInactivityFixture(t)
	action := f.insertInactiveAction(t, 24)
	item := f.insertItem(t, "stale", f.openStatus, 0, time.Now().UTC().Add(-48*time.Hour))
	marks := repository.NewActionTriggerMarkRepository(f.db)

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		at   time.Time
		want bool
	}{
		{at: base, want: true},
		{at: base, want: false},
		{at: base.Add(-time.Hour), want: false},
		{at: base.Add(time.Hour), want: true},
	}
	for i, tc := range cases {
		wrote, err := marks.Upsert(action.ID, item, "item_inactive", tc.at)
		if err != nil {
			t.Fatalf("case %d Upsert: %v", i, err)
		}
		if wrote != tc.want {
			t.Fatalf("case %d wrote = %v, want %v", i, wrote, tc.want)
		}
	}

	mark, err := marks.MarkFor(action.ID, item, "item_inactive")
	if err != nil {
		t.Fatalf("MarkFor: %v", err)
	}
	if !mark.Equal(base.Add(time.Hour)) {
		t.Fatalf("mark = %s, want the newest activity %s", mark, base.Add(time.Hour))
	}
}
