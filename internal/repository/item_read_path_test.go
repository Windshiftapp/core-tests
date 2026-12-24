//go:build test

package repository

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// readPathRecorder counts statements sent through the explicit reader path.
// The classifier still routes a leading WITH to the writer, so these reads
// only reach the reader pool because the repository calls QueryReadContext.
type readPathRecorder struct {
	database.Database
	reads atomic.Int64
}

func (r *readPathRecorder) QueryReadContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	r.reads.Add(1)
	return r.Database.QueryReadContext(ctx, query, args...)
}

func (r *readPathRecorder) queryReads() int64 { return r.reads.Load() }

// TestKnownReadsUseExplicitReaderPath guards the wiring for the three reads
// that serialize on the single writer when classified by statement text: the
// paged item list, the recursive hierarchy, and the overview charts (WI-2378).
func TestKnownReadsUseExplicitReaderPath(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)

	recorder := &readPathRecorder{Database: tdb.GetDatabase()}
	repo := NewItemRepository(recorder)
	ctx := context.Background()

	before := recorder.queryReads()
	if _, err := repo.FindAllWithDetailsPageContext(ctx, ItemListParams{
		WorkspaceIDs: []int{seed.WorkspaceID},
		Pagination:   PaginationParams{Limit: 5},
	}); err != nil {
		t.Fatalf("item list: %v", err)
	}
	if recorder.queryReads() == before {
		t.Error("item list did not use the explicit reader path")
	}

	now := time.Now().UTC()
	root := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO items (
			workspace_id, workspace_item_number, title, description, status_id,
			frac_index, created_at, updated_at
		) VALUES (?, 1, 'root', '', ?, ?, ?, ?)`,
		seed.WorkspaceID, seed.StatusID, testutils.NextTestFracIndex(), now, now)

	before = recorder.queryReads()
	if _, err := repo.HierarchyDescendantsContext(ctx, HierarchyReadParams{
		RootIDs:      []int{root},
		WorkspaceIDs: []int{seed.WorkspaceID},
		PerRootLimit: 10,
	}); err != nil {
		t.Fatalf("hierarchy: %v", err)
	}
	if recorder.queryReads() == before {
		t.Error("hierarchy read did not use the explicit reader path")
	}

	before = recorder.queryReads()
	if _, err := repo.OverviewChartBuckets(ctx, OverviewChartQuery{
		WorkspaceID: seed.WorkspaceID,
		From:        now.Add(-24 * time.Hour),
		To:          now.Add(24 * time.Hour),
		Completed:   true,
	}); err != nil {
		t.Fatalf("overview charts: %v", err)
	}
	if recorder.queryReads() == before {
		t.Error("overview charts did not use the explicit reader path")
	}
}
