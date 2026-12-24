//go:build test

package services

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/testutils"
)

func TestActivityTrackerRecentItems(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := testutils.CountQueries(tdb.GetDatabase())
	const users, items = 128, 300
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecWrite(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH RECURSIVE seq(n) AS (SELECT 2 UNION ALL SELECT n+1 FROM seq WHERE n < ?)
		INSERT INTO users (id, username, email, first_name, last_name, password_hash, is_active)
		SELECT n, 'actor' || n, 'actor' || n || '@example.test', 'Activity', 'User', 'unused', true FROM seq`, users)
	ids := make([]int, items)
	for i := range ids {
		ids[i] = createKeyNumberItem(t, tdb.GetDatabase(), seed.WorkspaceID, fmt.Sprintf("Item %d", i+1), nil)
	}
	stamp := `datetime('2026-01-01', '+' || (u.id*1000 + i.id) || ' seconds')`
	if db.GetDriverName() == "postgres" {
		stamp = `TIMESTAMPTZ '2026-01-01 00:00:00+00' + (u.id*1000 + i.id) * interval '1 second'`
	}
	exec(`WITH kinds(kind,weight) AS (VALUES ('view',1),('edit',2),('comment',3))
		INSERT INTO user_item_activities(user_id,item_id,activity_type,last_activity_at,activity_count)
		SELECT u.id,i.id,k.kind,` + stamp + `,i.id*k.weight FROM users u CROSS JOIN items i CROSS JOIN kinds k`)
	exec(`ANALYZE user_item_activities`)
	config := DefaultActivityTrackerConfig()
	tracker, err := NewActivityTracker(db, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tracker.Close(); err != nil {
			t.Error(err)
		}
	})
	kinds := []ActivityType{ActivityView, ActivityEdit, ActivityComment}
	for _, pass := range []string{"cold", "warm"} {
		db.ResetQueries()
		got, err := tracker.GetUserActivity(seed.UserID)
		if err != nil {
			t.Fatal(err)
		}
		for j, kind := range kinds {
			list := got.ItemActivities[kind]
			if len(list) != config.MaxItemActivities {
				t.Fatalf("%s %s rows = %d", pass, kind, len(list))
			}
			for i, row := range list {
				id := ids[items-1-i]
				wantTime := time.Date(2026, 1, 1, 0, 0, 1000+id, 0, time.UTC)
				if row.ItemID != id || row.UserID != seed.UserID || row.ActivityType != kind || row.ActivityCount != id*(j+1) || !row.ActivityAt.Equal(wantTime) {
					t.Fatalf("%s %s row %d: %+v, expected item %d at %s", pass, kind, i, row, id, wantTime)
				}
			}
		}
		if pass == "warm" {
			if db.Queries() != 0 {
				t.Fatalf("warm activity issued %d queries", db.Queries())
			}
			continue
		}
		if n := db.CountQueriesContaining("FROM user_item_activities"); n != 3 {
			t.Fatalf("cold item activity queries = %d", n)
		}
		checkRecentActivityPlan(t, db, seed.UserID, kinds, config.MaxItemActivities)
	}
}

func checkRecentActivityPlan(t *testing.T, db *testutils.QueryCountingDB, userID int, kinds []ActivityType, limit int) {
	t.Helper()
	for _, query := range db.QueryTexts() {
		if !strings.Contains(query, "FROM user_item_activities") {
			continue
		}
		for _, kind := range kinds {
			plan := testutils.ExplainRead(t, db.Database, query, userID, kind, limit)
			if !strings.Contains(plan, "idx_user_item_activities_recent") || strings.Contains(plan, "Sort") || strings.Contains(plan, "TEMP B-TREE") {
				t.Errorf("recent %s activity must seek directly to a user's newest entries: %s", kind, plan)
			}
		}
		return
	}
	t.Fatal("missing recent activity query")
}
