//go:build test

package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestPortalRequestStatusDisplay(t *testing.T) {
	t.Parallel()
	f := newPortalVisibilityDraftFixture(t)
	category := testutils.InsertID(t, f.db, `INSERT INTO status_categories (name, color, is_completed) VALUES ('Resolved externally', '#123abc', true)`)
	status := testutils.InsertID(t, f.db, `INSERT INTO statuses (name, category_id) VALUES ('Internal signoff', ?)`, category)
	var workspaceID int
	if err := f.db.QueryRowWrite(`UPDATE items SET status_id = ? WHERE id = ? RETURNING workspace_id`, status, f.requestItemID).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, want string }{
		{"", "Internal signoff"},
		{"category", "Resolved externally"},
		{"status", "Internal signoff"},
	} {
		t.Run("display="+tc.mode, func(t *testing.T) {
			if tc.mode != "" {
				config := fmt.Sprintf(`{"portal_slug":"visibility","portal_workspace_ids":[%d],"portal_status_display":%q}`, workspaceID, tc.mode)
				if _, err := f.db.ExecWrite(`UPDATE channels SET config = ? WHERE id = ?`, config, f.channelID); err != nil {
					t.Fatal(err)
				}
			}
			get := func(path string, handler http.HandlerFunc, dst any) {
				t.Helper()
				req := f.request(http.MethodGet, "/api/portal/visibility/"+path, nil)
				req.SetPathValue("itemId", strconv.Itoa(f.requestItemID))
				rec := httptest.NewRecorder()
				handler(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: status %d, body %s", path, rec.Code, rec.Body)
				}
				if tc.mode == "category" && strings.Contains(rec.Body.String(), "Internal signoff") {
					t.Errorf("%s exposed internal status: %s", path, rec.Body)
				}
				if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
					t.Fatal(err)
				}
			}
			var list []services.PortalRequestSummary
			get("my-requests", f.handler.GetMyRequests, &list)
			if len(list) != 1 {
				t.Fatalf("got %d requests, want 1", len(list))
			}
			var detail services.PortalRequestSummary
			get("requests/"+strconv.Itoa(f.requestItemID), f.handler.GetRequestDetail, &detail)
			for _, got := range []services.PortalRequestSummary{list[0], detail} {
				if got.ID != f.requestItemID || got.Status != tc.want || !got.StatusIsCompleted || got.StatusCategoryColor == nil || *got.StatusCategoryColor != "#123abc" {
					t.Errorf("request = %+v, want %q with completed category and color #123abc", got, tc.want)
				}
			}
		})
	}
}
