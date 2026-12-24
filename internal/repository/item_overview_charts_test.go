//go:build test

package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"windshift/internal/testutils"
)

type overviewFixture struct {
	tdb                           *testutils.TestDB
	repo                          *ItemRepository
	workspace, open, done, number int
}

func newOverviewFixture(t *testing.T) *overviewFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	f := &overviewFixture{tdb: tdb, repo: NewItemRepository(tdb.GetDatabase()), workspace: data.WorkspaceID}
	for _, target := range []struct {
		completed bool
		id        *int
	}{{false, &f.open}, {true, &f.done}} {
		if err := tdb.QueryRow(`SELECT s.id FROM statuses s JOIN status_categories c ON c.id = s.category_id WHERE c.is_completed = ? ORDER BY s.id LIMIT 1`, target.completed).Scan(target.id); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func overviewTime(raw string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		panic(err)
	}
	return at
}

func (f *overviewFixture) item(t *testing.T, title, created string) int {
	t.Helper()
	f.number++
	return testutils.InsertID(t, f.tdb.GetDatabase(), `INSERT INTO items (workspace_id, workspace_item_number, title, description, status_id, frac_index, created_at, updated_at) VALUES (?, ?, ?, '', ?, ?, ?, ?)`, f.workspace, f.number, title, f.open, testutils.NextTestFracIndex(), overviewTime(created), overviewTime(created))
}

func (f *overviewFixture) event(t *testing.T, id int, at string, old any, newStatus int) {
	t.Helper()
	if _, err := f.tdb.ExecWrite(`INSERT INTO item_history (item_id, user_id, field_name, old_value, new_value, changed_at) VALUES (?, 1, 'status_id', ?, ?, ?)`, id, old, fmt.Sprint(newStatus), overviewTime(at)); err != nil {
		t.Fatal(err)
	}
}

func TestOverviewChartBucketsCompleteBeyondItemPage(t *testing.T) {
	f := newOverviewFixture(t)
	for i := 0; i < 1007; i++ {
		id := f.item(t, "Included", "2030-01-02T12:00:00Z")
		f.event(t, id, "2030-01-02T13:00:00Z", fmt.Sprint(f.open), f.done)
	}
	f.item(t, "Excluded", "2030-01-02T12:00:00Z")
	otherWorkspace := testutils.InsertID(t, f.tdb.GetDatabase(), `INSERT INTO workspaces (name, key) VALUES ('Foreign', 'FOREIGN')`)
	f.workspace = otherWorkspace
	f.item(t, "Included", "2030-01-02T12:00:00Z")
	q := OverviewChartQuery{WorkspaceID: 1, FilterSQL: "i.title = ?", FilterArgs: []any{"Included"}, From: overviewTime("2030-01-01T00:00:00Z"), To: overviewTime("2030-01-04T00:00:00Z"), Created: true, Completed: true}
	buckets, err := f.repo.OverviewChartBuckets(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	type bucket struct {
		Date               string
		Created, Completed int
	}
	var got []bucket
	for _, b := range buckets {
		got = append(got, bucket{b.Date, *b.Created, *b.Completed})
	}
	want := []bucket{{"2030-01-01", 0, 0}, {"2030-01-02", 1007, 1007}, {"2030-01-03", 0, 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buckets = %+v, want %+v", got, want)
	}
}

func TestOverviewChartBucketsFirstCompletionSurvivesEditsAndRecompletion(t *testing.T) {
	f := newOverviewFixture(t)
	id := f.item(t, "Reopened", "2029-12-01T00:00:00Z")
	f.event(t, id, "2029-12-30T12:00:00Z", fmt.Sprint(f.open), f.done)
	f.event(t, id, "2030-01-02T12:00:00Z", fmt.Sprint(f.done), f.open)
	f.event(t, id, "2030-01-03T12:00:00Z", fmt.Sprint(f.open), f.done)
	q := OverviewChartQuery{WorkspaceID: f.workspace, From: overviewTime("2029-12-30T00:00:00Z"), To: overviewTime("2030-01-04T00:00:00Z"), Completed: true}
	before, err := f.repo.OverviewChartBuckets(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tdb.ExecWrite("UPDATE items SET title = 'Edited later', updated_at = ? WHERE id = ?", overviewTime("2030-01-04T00:00:00Z"), id); err != nil {
		t.Fatal(err)
	}
	after, err := f.repo.OverviewChartBuckets(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("edit moved buckets: before=%+v after=%+v", before, after)
	}
	for i, b := range after {
		want := 0
		if i == 0 {
			want = 1
		}
		if b.Created != nil || b.Completed == nil || *b.Completed != want {
			t.Fatalf("bucket %s = %+v, want completed=%d and no created series", b.Date, b, want)
		}
	}
	q.From = overviewTime("2030-01-01T00:00:00Z")
	window, err := f.repo.OverviewChartBuckets(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range window {
		if *b.Completed != 0 {
			t.Fatalf("recompletion counted again: %+v", b)
		}
	}
}

func TestOverviewChartBucketsUTCDateEdgesAndMissingHistory(t *testing.T) {
	f := newOverviewFixture(t)
	for _, at := range []string{"2030-03-10T23:59:59Z", "2030-03-11T00:00:00Z", "2030-03-11T23:00:00-02:00", "2030-03-12T00:00:00+02:00", "2030-03-12T00:00:00Z"} {
		id := f.item(t, at, at)
		f.event(t, id, at, fmt.Sprint(f.open), f.done)
	}
	createdDone := f.item(t, "Created complete", "2030-03-11T10:00:00Z")
	f.event(t, createdDone, "2030-03-11T10:00:00Z", nil, f.done)
	f.event(t, createdDone, "2030-03-11T11:00:00Z", fmt.Sprint(f.done), f.done)
	if _, err := f.tdb.ExecWrite("UPDATE items SET status_id = ? WHERE id = ?", f.done, createdDone); err != nil {
		t.Fatal(err)
	}
	merged := f.item(t, "Merged", "2030-03-11T12:00:00Z")
	f.event(t, merged, "2030-03-11T12:00:00Z", fmt.Sprint(f.open), f.done)
	if _, err := f.tdb.ExecWrite("UPDATE items SET merged_into_item_id = ? WHERE id = ?", createdDone, merged); err != nil {
		t.Fatal(err)
	}
	buckets, err := f.repo.OverviewChartBuckets(context.Background(), OverviewChartQuery{WorkspaceID: f.workspace, From: overviewTime("2030-03-11T00:00:00Z"), To: overviewTime("2030-03-12T00:00:00Z"), Created: true, Completed: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 1 || buckets[0].Date != "2030-03-11" || *buckets[0].Created != 3 || *buckets[0].Completed != 2 {
		t.Fatalf("UTC bucket = %+v", buckets)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = f.repo.OverviewChartBuckets(ctx, OverviewChartQuery{WorkspaceID: f.workspace, From: overviewTime("2030-03-11T00:00:00Z"), To: overviewTime("2030-03-12T00:00:00Z"), Created: true})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query = %v", err)
	}
}

func TestOverviewChartBucketsDoesNotRoundLastMicrosecondIntoTomorrow(t *testing.T) {
	f := newOverviewFixture(t)
	id := f.item(t, "Last instant", "2030-03-11T23:59:59.999999Z")
	f.event(t, id, "2030-03-11T23:59:59.999999Z", fmt.Sprint(f.open), f.done)
	buckets, err := f.repo.OverviewChartBuckets(context.Background(), OverviewChartQuery{WorkspaceID: f.workspace, From: overviewTime("2030-03-11T00:00:00Z"), To: overviewTime("2030-03-12T00:00:00Z"), Created: true, Completed: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 1 || *buckets[0].Created != 1 || *buckets[0].Completed != 1 {
		t.Fatalf("last instant must stay on March 11: %+v", buckets)
	}
}
