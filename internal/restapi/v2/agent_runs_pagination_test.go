//go:build test

package v2

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestAgentRunHistoryMaximumPage(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := factory.NewTestFactory(db).CreateItem(factory.CreateItemOpts{WorkspaceID: seed.WorkspaceID})
	if err != nil {
		t.Fatal(err)
	}
	permissions, err := services.NewPermissionService(db, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	runs := repository.NewAgentRunRepository(db)
	app := services.NewAgentRunReadService(repository.NewItemRepository(db), runs, permissions)
	ids := make([]int, 201)
	for i := range ids {
		ids[i], err = runs.Insert(t.Context(), &models.AgentRun{WorkspaceID: seed.WorkspaceID, ItemID: &itemID})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		param string
		id    int
		list  readOperation[agentRunPage]
	}{
		{"workspace_id", seed.WorkspaceID, listWorkspaceAgentRuns(app)},
		{"item_id", itemID, listItemAgentRuns(app)},
	} {
		t.Run(tc.param, func(t *testing.T) {
			get := func(query string) (agentRunPage, error) {
				ctx := context.WithValue(t.Context(), contextkeys.User, &models.User{ID: seed.UserID})
				req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/?"+query, nil)
				req.SetPathValue(tc.param, strconv.Itoa(tc.id))
				return tc.list(req)
			}
			first, err := get("page_size=200")
			if err != nil || len(first.Runs) != 200 || !first.HasMore || first.NextCursor == "" {
				t.Fatalf("first page: count=%d more=%t cursor=%q err=%v", len(first.Runs), first.HasMore, first.NextCursor, err)
			}
			for i, run := range first.Runs {
				if run.ID != ids[200-i] {
					t.Fatalf("row %d: got %d, want %d", i, run.ID, ids[200-i])
				}
			}
			last, err := get("page_size=200&cursor=" + url.QueryEscape(first.NextCursor))
			if err != nil || len(last.Runs) != 1 || last.Runs[0].ID != ids[0] || last.HasMore || last.NextCursor != "" {
				t.Fatalf("last page: %+v, err=%v", last, err)
			}
			_, err = get("page_size=201")
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest || apiErr.Code != "invalid_request" || apiErr.Message != "page_size is out of range" {
				t.Fatalf("oversized page: %v", err)
			}
		})
	}
}
