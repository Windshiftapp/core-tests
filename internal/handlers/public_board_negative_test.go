//go:build test

package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestPublicBoardItemRespectsCollectionWorkspaceScope(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecWrite(`INSERT INTO workspaces (id, name, key, active) VALUES (1, 'W1', 'W1', true), (2, 'W2', 'W2', true)`); err != nil {
		t.Fatal(err)
	}
	f := factory.NewTestFactory(db.GetDatabase())
	for id, title := range []string{"Foreign item", "Owned item"} {
		if _, err := f.CreateItem(factory.CreateItemOpts{WorkspaceID: id + 1, Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecWrite(`
		INSERT INTO collections (name, ql_query, is_public, workspace_id, public_slug)
		VALUES ('Public C', 'workspace_id IN (1, 2)', true, 2, 'test-board')
	`); err != nil {
		t.Fatal(err)
	}
	handler := NewPublicBoardHandler(services.NewPublicBoardService(db.GetDatabase(), nil), blobstore.NewLocal(t.TempDir()))
	get := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/public/board/test-board/items/"+key, nil)
		req.SetPathValue("slug", "test-board")
		req.SetPathValue("key", key)
		rec := httptest.NewRecorder()
		handler.GetPublicBoardItem(rec, req)
		return rec
	}
	owned := get("W2-1")
	var item models.PublicBoardItemResponse
	if owned.Code != http.StatusOK || json.Unmarshal(owned.Body.Bytes(), &item) != nil || item.Title != "Owned item" {
		t.Fatalf("owned item: %d %s", owned.Code, owned.Body)
	}
	if foreign := get("W1-1"); foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign item: %d %s", foreign.Code, foreign.Body)
	}
	if _, err := db.ExecWrite(`UPDATE collections SET public_revoked_at = CURRENT_TIMESTAMP WHERE public_slug = 'test-board'`); err != nil {
		t.Fatal(err)
	}
	if revoked := get("W2-1"); revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked board: %d %s", revoked.Code, revoked.Body)
	}
}
