package services

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

type burndownHistoryFixture struct {
	db          database.Database
	service     *PlanningService
	workspaceID int
	iterationID int
	openStatus  int
	doneStatus  int
	userID      int
}

func newBurndownHistoryFixture(t *testing.T) *burndownHistoryFixture {
	t.Helper()
	db := testutils.CreateTestDB(t, false)
	workspaceID := planningScopeInsertID(t, db, `
		INSERT INTO workspaces (name, key, description, active, is_personal)
		VALUES ('Burndown history', 'BDH', '', true, false)
	`)
	userID := planningScopeInsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, password_hash, is_active)
		VALUES ('burndown@example.test', 'burndown', 'Burn', 'Down', '', true)
	`)
	openCategory := planningScopeInsertID(t, db, `
		INSERT INTO status_categories (name, color, description, is_completed)
		VALUES ('Burndown open', '#123456', '', false)
	`)
	doneCategory := planningScopeInsertID(t, db, `
		INSERT INTO status_categories (name, color, description, is_completed)
		VALUES ('Burndown done', '#654321', '', true)
	`)
	openStatus := planningScopeInsertID(t, db, `
		INSERT INTO statuses (name, description, category_id)
		VALUES ('Burndown Open', '', ?)
	`, openCategory)
	doneStatus := planningScopeInsertID(t, db, `
		INSERT INTO statuses (name, description, category_id)
		VALUES ('Burndown Done', '', ?)
	`, doneCategory)
	iterationID := planningScopeInsertID(t, db, `
		INSERT INTO iterations (
			name, description, start_date, end_date, status, is_global, workspace_id
		) VALUES ('Historical iteration', '', '2026-07-01', '2026-07-05', 'completed', false, ?)
	`, workspaceID)
	return &burndownHistoryFixture{
		db:          db,
		service:     NewPlanningService(db),
		workspaceID: workspaceID,
		iterationID: iterationID,
		openStatus:  openStatus,
		doneStatus:  doneStatus,
		userID:      userID,
	}
}

func (f *burndownHistoryFixture) addItem(
	t *testing.T,
	title, createdAt string,
	currentIteration interface{},
	currentStatus int,
) int {
	t.Helper()
	created, err := time.Parse("2006-01-02 15:04:05-07:00", createdAt)
	if err != nil {
		t.Fatalf("parse createdAt %q: %v", createdAt, err)
	}
	var iterationID *int
	if id, ok := currentIteration.(int); ok && id != 0 {
		iterationID = &id
	}
	itemID64, err := CreateItem(f.db, ItemCreationParams{
		WorkspaceID: f.workspaceID,
		Title:       title,
		StatusID:    &currentStatus,
		IterationID: iterationID,
		CreatedAt:   &created,
		UpdatedAt:   &created,
	})
	if err != nil {
		t.Fatalf("create item %q: %v", title, err)
	}
	return int(itemID64)
}

func (f *burndownHistoryFixture) history(
	t *testing.T,
	itemID int,
	changedAt, field, oldValue, newValue string,
) {
	t.Helper()
	if _, err := f.db.ExecWrite(`
		INSERT INTO item_history (
			item_id, user_id, changed_at, field_name, old_value, new_value
		) VALUES (?, ?, ?, ?, ?, ?)
	`, itemID, f.userID, changedAt, field, oldValue, newValue); err != nil {
		t.Fatalf("insert %s history: %v", field, err)
	}
}

func burndownPointsByDate(points []BurndownDataPoint) map[string]BurndownDataPoint {
	result := make(map[string]BurndownDataPoint, len(points))
	for _, point := range points {
		result[point.Date] = point
	}
	return result
}

func TestIterationBurndownReconstructsMembershipAndStatusHistory(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	iterationValue := fmt.Sprintf("%d", f.iterationID)

	carried := f.addItem(t, "Carried after completion", "2026-06-30 09:00:00+00:00", nil, f.openStatus)
	f.history(t, carried, "2026-06-30 09:00:00+00:00", "iteration_id", "", iterationValue)
	f.history(t, carried, "2026-07-06 09:00:00+00:00", "iteration_id", iterationValue, "")

	addedThenRemoved := f.addItem(t, "Scope change", "2026-07-03 08:00:00+00:00", nil, f.openStatus)
	f.history(t, addedThenRemoved, "2026-07-03 10:00:00+00:00", "iteration_id", "", iterationValue)
	f.history(t, addedThenRemoved, "2026-07-04 10:00:00+00:00", "iteration_id", iterationValue, "")

	completed := f.addItem(t, "Completed work", "2026-06-30 09:00:00+00:00", f.iterationID, f.doneStatus)
	f.history(t, completed, "2026-06-30 09:00:00+00:00", "iteration_id", "", iterationValue)
	f.history(
		t, completed, "2026-07-03 12:00:00+00:00", "status_id",
		fmt.Sprintf("%d", f.openStatus), fmt.Sprintf("%d", f.doneStatus),
	)

	result, err := f.service.GetIterationBurndown(f.iterationID, []int{f.workspaceID})
	if err != nil {
		t.Fatalf("GetIterationBurndown: %v", err)
	}
	if result.TotalItems != 3 {
		t.Fatalf("TotalItems = %d, want 3 distinct historical members", result.TotalItems)
	}
	points := burndownPointsByDate(result.DataPoints)
	expected := map[string]BurndownDataPoint{
		"2026-07-01": {Remaining: 2, Completed: 0, Ideal: 2},
		"2026-07-02": {Remaining: 2, Completed: 0, Ideal: 2},
		"2026-07-03": {Remaining: 2, Completed: 1, Ideal: 1},
		"2026-07-04": {Remaining: 1, Completed: 1, Ideal: 1},
		"2026-07-05": {Remaining: 1, Completed: 1, Ideal: 0},
	}
	for date, want := range expected {
		got, ok := points[date]
		if !ok {
			t.Fatalf("missing point for %s: %+v", date, result.DataPoints)
		}
		if got.Remaining != want.Remaining ||
			got.Completed != want.Completed ||
			got.Ideal != want.Ideal {
			t.Fatalf("point %s = %+v, want remaining/completed/ideal %d/%d/%d",
				date, got, want.Remaining, want.Completed, want.Ideal)
		}
	}
}

func TestIterationBurndownRetainsHistoryWhenNoItemsRemainAssigned(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	iterationValue := fmt.Sprintf("%d", f.iterationID)
	itemID := f.addItem(t, "No longer assigned", "2026-06-30 09:00:00+00:00", nil, f.openStatus)
	f.history(t, itemID, "2026-06-30 09:00:00+00:00", "iteration_id", "", iterationValue)
	f.history(t, itemID, "2026-07-06 09:00:00+00:00", "iteration_id", iterationValue, "")

	result, err := f.service.GetIterationBurndown(f.iterationID, []int{f.workspaceID})
	if err != nil {
		t.Fatalf("GetIterationBurndown: %v", err)
	}
	if result.TotalItems != 1 || len(result.DataPoints) != 5 {
		t.Fatalf("historical burndown = %+v, want one item across five days", result)
	}
	for _, point := range result.DataPoints {
		if point.Remaining != 1 || point.Completed != 0 {
			t.Fatalf("point %s = %+v, want one remaining historical item", point.Date, point)
		}
	}
}

func TestIterationBurndownReconstructsStoryPoints(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	item := f.addItem(t, "Reestimated", "2026-06-30 09:00:00+00:00", f.iterationID, f.doneStatus)
	// Historical database fixture reproduces estimates and status changes on fixed dates.
	if _, err := f.db.ExecWrite("UPDATE items SET story_points = ? WHERE id = ?", 8, item); err != nil {
		t.Fatal(err)
	}
	f.history(t, item, "2026-07-03 09:00:00+00:00", "story_points", "2.5", "8")
	f.history(t, item, "2026-07-04 09:00:00+00:00", "status_id", fmt.Sprint(f.openStatus), fmt.Sprint(f.doneStatus))
	f.addItem(t, "Unestimated", "2026-06-30 09:00:00+00:00", f.iterationID, f.openStatus)
	result, err := f.service.GetIterationBurndown(f.iterationID, []int{f.workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result.DataPoints)
	if err != nil {
		t.Fatal(err)
	}
	var points []map[string]any
	if err := json.Unmarshal(data, &points); err != nil {
		t.Fatal(err)
	}
	if len(points) != 5 {
		t.Fatalf("got %d days, want 5", len(points))
	}
	want := [][3]float64{{2.5, 0, 2.5}, {2.5, 0, 1.875}, {8, 0, 1.25}, {0, 8, 0.625}, {0, 8, 0}}
	for i, point := range points {
		got := []any{point["remaining_points"], point["completed_points"], point["ideal_points"]}
		expected := []any{want[i][0], want[i][1], want[i][2]}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("day %d points = %v, want %v", i, got, expected)
		}
	}
}

func TestIterationBurndownStoryPointsRespectHistoricalMembershipAndWorkspace(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	item := f.addItem(t, "Removed estimate", "2026-06-30 09:00:00+00:00", nil, f.openStatus)
	// Reproduce removed membership and a cleared estimate after the iteration ended.
	f.history(t, item, "2026-07-04 09:00:00+00:00", "iteration_id", fmt.Sprint(f.iterationID), "")
	f.history(t, item, "2026-07-06 09:00:00+00:00", "story_points", "3.5", "")
	result, err := f.service.GetIterationBurndown(f.iterationID, []int{f.workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{3.5, 3.5, 3.5, 0, 0}
	if len(result.DataPoints) != len(want) {
		t.Fatalf("got %d days, want %d", len(result.DataPoints), len(want))
	}
	for i, point := range result.DataPoints {
		if point.RemainingPoints != want[i] || point.CompletedPoints != 0 {
			t.Fatalf("day %d = %+v, want %v remaining points and zero completed", i, point, want[i])
		}
	}
	hidden, err := f.service.GetIterationBurndown(f.iterationID, []int{})
	if err != nil {
		t.Fatal(err)
	}
	if hidden.TotalItems != 0 || len(hidden.DataPoints) != 0 {
		t.Fatalf("inaccessible workspace leaked burndown: %+v", hidden)
	}
}

func TestIterationBurndownIgnoresUnrelatedWorkspaceHistory(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	f.addItem(t, "Only member", "2026-06-30 09:00:00+00:00", f.iterationID, f.openStatus)

	// History outside the iteration must not pull unrelated items into the
	// reconstruction, even when their status changes fall inside the window.
	for i := 0; i < 40; i++ {
		other := f.addItem(
			t,
			fmt.Sprintf("Unrelated %d", i),
			"2026-06-30 09:00:00+00:00",
			nil,
			f.openStatus,
		)
		f.history(
			t, other, "2026-07-02 09:00:00+00:00", "status_id",
			fmt.Sprint(f.openStatus), fmt.Sprint(f.doneStatus),
		)
	}

	result, err := f.service.GetIterationBurndown(f.iterationID, []int{f.workspaceID})
	if err != nil {
		t.Fatalf("GetIterationBurndown: %v", err)
	}
	if result.TotalItems != 1 {
		t.Fatalf("TotalItems = %d, want only the iteration member", result.TotalItems)
	}
	for _, point := range result.DataPoints {
		if point.Remaining != 1 || point.Completed != 0 {
			t.Fatalf("point %s = %+v, want one remaining member and no completions", point.Date, point)
		}
	}
}

func burndownPlanText(t *testing.T, db database.Database, query string, args ...any) string {
	t.Helper()
	if db.GetDriverName() == "postgres" {
		rows, err := db.Query("EXPLAIN "+query, args...)
		if err != nil {
			t.Fatalf("explain burndown query: %v", err)
		}
		defer func() { _ = rows.Close() }()
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatalf("scan postgres plan: %v", err)
			}
			plan.WriteString(line + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate postgres plan: %v", err)
		}
		return plan.String()
	}

	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain burndown query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("scan sqlite plan: %v", err)
		}
		plan.WriteString(detail + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite plan: %v", err)
	}
	return plan.String()
}

func TestIterationBurndownParticipantDiscoverySeeksIterationIndexes(t *testing.T) {
	f := newBurndownHistoryFixture(t)
	owner := f.addItem(t, "Unrelated history owner", "2026-01-01 09:00:00+00:00", nil, f.openStatus)

	// 20,000 unrelated iteration membership changes must not turn discovery
	// into a scan just because one of them matches the requested iteration.
	if _, err := f.db.ExecWrite(`
		INSERT INTO item_history (item_id, user_id, changed_at, field_name, old_value, new_value)
		WITH RECURSIVE seq(n) AS (
			SELECT 1
			UNION ALL
			SELECT n + 1 FROM seq WHERE n < 20000
		)
		SELECT ?, ?, '2026-07-02 10:00:00+00:00', 'iteration_id',
		       CAST(9000000 + n AS TEXT), CAST(9000001 + n AS TEXT)
		FROM seq
	`, owner, f.userID); err != nil {
		t.Fatalf("seed unrelated iteration history: %v", err)
	}
	if _, err := f.db.ExecWrite("ANALYZE"); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	iterationValue := fmt.Sprintf("%d", f.iterationID)
	participantsFrom := "FROM participants p CROSS JOIN items i ON i.id = p.id"
	if f.db.GetDriverName() == "postgres" {
		participantsFrom = "FROM participants p JOIN items i ON i.id = p.id"
	}
	plan := burndownPlanText(t, f.db, `
		WITH participants AS (
			SELECT i.id
			FROM items i
			WHERE i.iteration_id = ?
			UNION
			SELECT ih.item_id
			FROM item_history ih
			WHERE ih.field_name = 'iteration_id' AND ih.old_value = ?
			UNION
			SELECT ih.item_id
			FROM item_history ih
			WHERE ih.field_name = 'iteration_id' AND ih.new_value = ?
		)
		SELECT i.id, i.iteration_id, i.status_id, i.created_at, COALESCE(i.story_points, 0)
		`+participantsFrom+`
		AND i.workspace_id IN (?)
	`, f.iterationID, iterationValue, iterationValue, f.workspaceID)

	for _, index := range []string{
		"idx_item_history_iteration_old",
		"idx_item_history_iteration_new",
	} {
		if !strings.Contains(plan, index) {
			t.Fatalf("participant discovery does not use %s:\n%s", index, plan)
		}
	}
	if strings.Contains(plan, "SCAN ih") || strings.Contains(plan, "Seq Scan on item_history") {
		t.Fatalf("participant discovery scans iteration history:\n%s", plan)
	}
}
