package tests

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
)

func TestBoardPublicationPortalOnlyLifecycleAndContextIsolation(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Composable board", shortKey("CMP"))
	portalSlug, channelID := SetupPortalChannel(t, server, workspace)
	otherSlug, _ := SetupPortalChannel(t, server, workspace)
	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": "Composable roadmap", "ql_query": fmt.Sprintf("workspace_id = %d", workspace), "workspace_id": workspace,
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var collection struct {
		Data models.Collection `json:"data"`
	}
	DecodeJSON(t, created, &collection)
	created.Body.Close()
	sharingURL := fmt.Sprintf("/v2/board-publications/%d", collection.Data.ID)
	get := MakeAuthRequest(t, server, http.MethodGet, sharingURL, nil)
	AssertStatusCode(t, get, http.StatusOK)
	var sharing struct {
		Data services.BoardSharing `json:"data"`
	}
	DecodeJSON(t, get, &sharing)
	get.Body.Close()
	slug := "composed-roadmap"
	saveInput := services.BoardSharingSave{Revision: sharing.Data.Revision, Enabled: true, StandaloneEnabled: false, Slug: &slug,
		Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}}
	save := MakeAuthRequest(t, server, http.MethodPut, sharingURL, saveInput)
	AssertStatusCode(t, save, http.StatusOK)
	DecodeJSON(t, save, &sharing)
	save.Body.Close()
	link := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: collection.Data.ID, Label: "Roadmap", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
	})
	AssertStatusCode(t, link, http.StatusCreated)
	var placement struct {
		Data models.BoardPlacement `json:"data"`
	}
	DecodeJSON(t, link, &placement)
	link.Body.Close()
	portalPath := fmt.Sprintf("/api/v2/portal/%s/boards/%s", portalSlug, placement.Data.ID)
	for _, scenario := range []struct {
		name, path string
		status     int
	}{
		{"portal-only standalone unavailable", "/api/public/board/" + slug, http.StatusNotFound},
		{"native portal board accessible", portalPath, http.StatusOK},
		{"cross-portal placement is masked", fmt.Sprintf("/api/v2/portal/%s/boards/%s", otherSlug, placement.Data.ID), http.StatusNotFound},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			response := makeSessionRequest(t, http.MethodGet, server.BaseURL+scenario.path, "", nil, nil)
			AssertStatusCode(t, response, scenario.status)
			defer response.Body.Close()
			if scenario.status == http.StatusOK {
				var board struct {
					Collection struct {
						Name string `json:"name"`
					} `json:"collection"`
					Columns []any `json:"columns"`
				}
				DecodeJSON(t, response, &board)
				if board.Collection.Name != "Composable roadmap" || len(board.Columns) == 0 {
					t.Fatalf("native board=%+v", board)
				}
			}
		})
	}
	saveInput.Revision = sharing.Data.Revision
	saveInput.Policy.Mode = "organisations"
	restrict := MakeAuthRequest(t, server, http.MethodPut, sharingURL, saveInput)
	AssertStatusCode(t, restrict, http.StatusOK)
	DecodeJSON(t, restrict, &sharing)
	restrict.Body.Close()
	for _, suffix := range []string{"", "/items/UNKNOWN-1", "/attachments/1/download"} {
		denied := makeSessionRequest(t, http.MethodGet, server.BaseURL+portalPath+suffix, "", nil, nil)
		AssertStatusCode(t, denied, http.StatusUnauthorized)
		var body struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		DecodeJSON(t, denied, &body)
		denied.Body.Close()
		if body.Error.Code != "customer_login_required" || body.Error.Message != "Customer sign-in is required" {
			t.Fatalf("denial=%+v", body)
		}
	}
	// Staff read restricted boards through the internal authorization.
	staffBoard := makeSessionRequest(t, http.MethodGet, server.BaseURL+portalPath, server.SessionCookie, nil, nil)
	AssertStatusCode(t, staffBoard, http.StatusOK)
	staffBoard.Body.Close()
	saveInput.Revision, saveInput.Enabled = sharing.Data.Revision, false
	disable := MakeAuthRequest(t, server, http.MethodPut, sharingURL, saveInput)
	AssertStatusCode(t, disable, http.StatusOK)
	disable.Body.Close()
	denied := makeSessionRequest(t, http.MethodGet, server.BaseURL+portalPath, "", nil, nil)
	AssertStatusCode(t, denied, http.StatusNotFound)
	denied.Body.Close()
	inventory := MakeAuthRequest(t, server, http.MethodGet, "/v2/admin/board-publications?state=disabled", nil)
	AssertStatusCode(t, inventory, http.StatusOK)
	var rows struct {
		Data       []services.BoardSharing `json:"data"`
		Pagination struct {
			Total int `json:"total_items"`
		} `json:"pagination"`
	}
	DecodeJSON(t, inventory, &rows)
	inventory.Body.Close()
	if rows.Pagination.Total != 1 || len(rows.Data) != 1 || rows.Data[0].CollectionID != collection.Data.ID {
		t.Fatalf("retained inventory=%+v", rows)
	}

	_, username, password := CreateTestUserWithCredentials(t, server, "unrelated-board-user", "unrelated-board-user@example.test")
	cookie, _ := CreateAuthCredentialsForUser(t, server, username, password)
	for _, scenario := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v2/admin/board-publications", nil},
		{http.MethodGet, "/api" + sharingURL, nil},
		{http.MethodPut, "/api" + sharingURL, saveInput},
		{http.MethodGet, "/api" + sharingURL + "/history", nil},
		{http.MethodPost, "/api" + sharingURL + "/revoke", map[string]any{"revision": sharing.Data.Revision, "reason": "Not authorized"}},
		{http.MethodGet, fmt.Sprintf("/api/v2/channels/%d/board-placements", channelID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v2/channels/%d/board-placements", channelID), models.BoardPlacement{CollectionID: collection.Data.ID, Label: "Unauthorized link", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public"}}},
	} {
		t.Run("unrelated user denied "+scenario.method+" "+scenario.path, func(t *testing.T) {
			response := makeSessionRequest(t, scenario.method, server.BaseURL+scenario.path, cookie, scenario.body, nil)
			AssertStatusCode(t, response, http.StatusForbidden)
			var denial struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			DecodeJSON(t, response, &denial)
			response.Body.Close()
			if denial.Error.Code != "permission_denied" {
				t.Fatalf("denial=%+v", denial)
			}
		})
	}
	unauthenticated := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/v2/board-publications", "", nil, nil)
	AssertStatusCode(t, unauthenticated, http.StatusUnauthorized)
	unauthenticated.Body.Close()
}
