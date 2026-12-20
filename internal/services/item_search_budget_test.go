//go:build test

package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestItemSearchRecordsCancellationAndDeadlineSeparately(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	permissions, err := NewPermissionService(tdb.GetDatabase(), DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	app := NewItemApplicationService(tdb.GetDatabase(), permissions, nil, nil, nil)
	request := ItemListRequest{UserID: data.UserID, WorkspaceID: data.WorkspaceID, Pagination: PaginationParams{Limit: 10}}

	// Request outcome counters are process-wide.
	before := database.RequestQueryStats()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := app.Search(canceled, request, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
	if _, err := app.Search(t.Context(), request, time.Nanosecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired search budget: %v", err)
	}
	if _, err := app.Search(t.Context(), request, 0); err != nil {
		t.Fatalf("default search budget: %v", err)
	}
	after := database.RequestQueryStats()
	if after.Canceled != before.Canceled+1 || after.Deadlines != before.Deadlines+1 || after.Errors != before.Errors {
		t.Fatalf("search outcome counters: before=%+v after=%+v", before, after)
	}
}
