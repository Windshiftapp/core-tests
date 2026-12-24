//go:build test

package scheduler

import (
	"testing"
	"time"

	"github.com/teambition/rrule-go"
)

// TestNextAfterMatchesRepeatedAfter is the WI-2293 equivalence guard: walking
// one iterator must yield the exact sequence the old per-occurrence r.After
// calls produced, including DST, COUNT/UNTIL, and a non-DTSTART checkpoint.
func TestNextAfterMatchesRepeatedAfter(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	cases := []struct {
		name    string
		rrule   string
		dtstart time.Time
	}{
		{
			name:    "daily across spring DST",
			rrule:   "FREQ=DAILY",
			dtstart: time.Date(2026, 3, 6, 9, 0, 0, 0, newYork),
		},
		{
			name:    "weekly with COUNT",
			rrule:   "FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=9",
			dtstart: time.Date(2025, 1, 6, 8, 30, 0, 0, newYork),
		},
		{
			name:    "daily with UNTIL",
			rrule:   "FREQ=DAILY;UNTIL=20260401T130000Z",
			dtstart: time.Date(2026, 3, 20, 9, 0, 0, 0, newYork),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opt, err := rrule.StrToROption(tc.rrule)
			if err != nil {
				t.Fatalf("parse rrule: %v", err)
			}
			opt.Dtstart = tc.dtstart
			rule, err := rrule.NewRRule(*opt)
			if err != nil {
				t.Fatalf("build rrule: %v", err)
			}

			// Start mid-sequence so the iterator has to advance to a checkpoint
			// that is not DTSTART.
			checkpoint := tc.dtstart.AddDate(0, 0, 5)

			var got []time.Time
			next := rule.Iterator()
			occurrence := nextAfter(next, checkpoint, true)
			for len(got) < 40 && !occurrence.IsZero() {
				got = append(got, occurrence)
				occurrence = nextAfter(next, occurrence, false)
			}

			var want []time.Time
			occurrence = rule.After(checkpoint, true)
			for len(want) < 40 && !occurrence.IsZero() {
				want = append(want, occurrence)
				occurrence = rule.After(occurrence, false)
			}

			if len(got) != len(want) {
				t.Fatalf("single iterator produced %d occurrences, repeated After produced %d", len(got), len(want))
			}
			for i := range want {
				if !got[i].Equal(want[i]) {
					t.Fatalf("occurrence %d = %s, want %s", i, got[i], want[i])
				}
			}
		})
	}
}

// TestNextAfterReturnsZeroWhenExhausted pins the end-of-stream contract the
// scheduler relies on to stop a pass.
func TestNextAfterReturnsZeroWhenExhausted(t *testing.T) {
	opt, err := rrule.StrToROption("FREQ=DAILY;COUNT=2")
	if err != nil {
		t.Fatalf("parse rrule: %v", err)
	}
	opt.Dtstart = time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	rule, err := rrule.NewRRule(*opt)
	if err != nil {
		t.Fatalf("build rrule: %v", err)
	}

	next := rule.Iterator()
	first := nextAfter(next, opt.Dtstart, true)
	if first.IsZero() {
		t.Fatal("first occurrence is zero")
	}
	second := nextAfter(next, first, false)
	if second.IsZero() {
		t.Fatal("second occurrence is zero")
	}
	if third := nextAfter(next, second, false); !third.IsZero() {
		t.Fatalf("third occurrence = %s, want zero after COUNT=2", third)
	}
}

// BenchmarkRecurrenceExpansion measures expansion only, not instance creation,
// for a mature daily rule. The old path called r.After per occurrence, which
// restarted the walk from DTSTART; the iterator advances once.
func BenchmarkRecurrenceExpansion(b *testing.B) {
	opt, err := rrule.StrToROption("FREQ=DAILY")
	if err != nil {
		b.Fatalf("parse rrule: %v", err)
	}
	opt.Dtstart = time.Now().UTC().AddDate(-5, 0, 0)
	rule, err := rrule.NewRRule(*opt)
	if err != nil {
		b.Fatalf("build rrule: %v", err)
	}

	b.Run("repeated After", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			occurrence := rule.After(opt.Dtstart, true)
			for n := 0; n < 100; n++ {
				occurrence = rule.After(occurrence, false)
			}
		}
	})
	b.Run("single iterator", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			next := rule.Iterator()
			occurrence := nextAfter(next, opt.Dtstart, true)
			for n := 0; n < 100; n++ {
				occurrence = nextAfter(next, occurrence, false)
			}
		}
	})
}
