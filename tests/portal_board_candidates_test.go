package tests

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/services"
)

func TestPortalBoardCandidatesOfferOnlyLinkableBoards(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Candidate boards", shortKey("CND"))
	t.Cleanup(func() {
		response := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/v2/workspaces/%d", workspace), nil)
		AssertStatusCode(t, response, http.StatusNoContent)
		response.Body.Close()
	})
	channelResponse := MakeAuthRequest(t, server, http.MethodPost, "/channels", map[string]any{
		"name": "Candidate portal", "type": "portal", "direction": "inbound", "status": "enabled",
	})
	AssertStatusCode(t, channelResponse, http.StatusCreated)
	var channel struct {
		ID int `json:"id"`
	}
	DecodeJSON(t, channelResponse, &channel)
	channelResponse.Body.Close()
	channelID := channel.ID
	t.Cleanup(func() {
		response := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/channels/%d", channelID), nil)
		AssertStatusCode(t, response, http.StatusNoContent)
		response.Body.Close()
	})

	createBoard := func(name string) int {
		t.Helper()
		response := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
			"name": name, "ql_query": fmt.Sprintf("workspace_id = %d", workspace), "workspace_id": workspace,
		})
		AssertStatusCode(t, response, http.StatusCreated)
		var created struct {
			Data models.Collection `json:"data"`
		}
		DecodeJSON(t, response, &created)
		response.Body.Close()
		t.Cleanup(func() {
			response := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/v2/collections/%d", created.Data.ID), nil)
			AssertStatusCode(t, response, http.StatusNoContent)
			response.Body.Close()
		})
		return created.Data.ID
	}
	publish := func(collectionID int) services.BoardSharing {
		t.Helper()
		response := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/board-publications/%d", collectionID), nil)
		AssertStatusCode(t, response, http.StatusOK)
		var sharing struct {
			Data services.BoardSharing `json:"data"`
		}
		DecodeJSON(t, response, &sharing)
		response.Body.Close()
		slug := fmt.Sprintf("candidate-board-%d", collectionID)
		saved := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/v2/board-publications/%d", collectionID), services.BoardSharingSave{
			Revision: sharing.Data.Revision, Enabled: true, StandaloneEnabled: false, Slug: &slug,
			Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
		})
		AssertStatusCode(t, saved, http.StatusOK)
		DecodeJSON(t, saved, &sharing)
		saved.Body.Close()
		return sharing.Data
	}
	candidates := func(query string) []services.BoardPlacementCandidate {
		t.Helper()
		response := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/channels/%d/board-placements/candidates?q=%s", channelID, url.QueryEscape(query)), nil)
		AssertStatusCode(t, response, http.StatusOK)
		var page struct {
			Data       []services.BoardPlacementCandidate `json:"data"`
			Pagination struct {
				Total int `json:"total_items"`
			} `json:"pagination"`
			Meta struct {
				InstanceEnabled bool `json:"instance_enabled"`
			} `json:"meta"`
		}
		DecodeJSON(t, response, &page)
		response.Body.Close()
		if !page.Meta.InstanceEnabled {
			t.Fatalf("candidate metadata=%+v", page.Meta)
		}
		if page.Pagination.Total != len(page.Data) {
			t.Fatalf("pagination=%+v data=%d", page.Pagination, len(page.Data))
		}
		return page.Data
	}

	key := fmt.Sprintf("%d", time.Now().UnixNano())
	portalName := "Portal-only roadmap " + key
	revokedName := "Revoked roadmap " + key
	portalOnly := createBoard(portalName)
	unpublished := createBoard("Unpublished draft " + key)
	publish(portalOnly)

	found := candidates(portalName)
	if len(found) != 1 || found[0].CollectionID != portalOnly || found[0].Name != portalName || found[0].OwnerName == "" || found[0].WorkspaceName == "" {
		t.Fatalf("initial candidates=%+v", found)
	}
	if matches := candidates("no-such-board-" + key); len(matches) != 0 {
		t.Fatalf("unexpected search matches=%+v", matches)
	}
	link := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: portalOnly, Label: "Roadmap", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
	})
	AssertStatusCode(t, link, http.StatusCreated)
	link.Body.Close()
	if remaining := candidates(portalName); len(remaining) != 0 {
		t.Fatalf("linked board still offered=%+v", remaining)
	}
	duplicate := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: portalOnly, Label: "Duplicate", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
	})
	AssertStatusCode(t, duplicate, http.StatusConflict)
	duplicate.Body.Close()
	draft := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: unpublished, Label: "Draft", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
	})
	AssertStatusCode(t, draft, http.StatusConflict)
	draft.Body.Close()

	revoked := createBoard(revokedName)
	sharing := publish(revoked)
	if offered := candidates(revokedName); len(offered) != 1 || offered[0].CollectionID != revoked {
		t.Fatalf("candidate before revoke=%+v", offered)
	}
	revoke := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/board-publications/%d/revoke", revoked), map[string]any{
		"revision": sharing.Revision, "reason": "Candidate eligibility race",
	})
	AssertStatusCode(t, revoke, http.StatusOK)
	revoke.Body.Close()
	if offered := candidates(revokedName); len(offered) != 0 {
		t.Fatalf("revoked board still offered=%+v", offered)
	}
	denied := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: revoked, Label: "Revoked", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}},
	})
	AssertStatusCode(t, denied, http.StatusConflict)
	denied.Body.Close()
}
