package tests

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
)

func TestPortalBoardSignedAudienceIntersectionAndLiveRevocation(t *testing.T) {
	server, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Audience intersection", shortKey("INT"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	otherSlug, otherChannel := SetupPortalChannel(t, server, workspace)
	orgs := []int{}
	for _, name := range []string{"Allowed organisation", "Other organisation"} {
		response := MakeAuthRequest(t, server, http.MethodPost, "/customer-organisations", map[string]any{"name": name, "active": true})
		AssertStatusCode(t, response, http.StatusCreated)
		var value struct {
			ID int `json:"id"`
		}
		DecodeJSON(t, response, &value)
		response.Body.Close()
		orgs = append(orgs, value.ID)
	}
	customerID, cookie := CreatePortalCustomerWithSession(t, server, channelID, "Allowed viewer", "allowed-viewer@example.test")
	update := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/portal-customers/%d", customerID), map[string]any{"name": "Allowed viewer", "email": "allowed-viewer@example.test", "customer_organisation_id": orgs[0]})
	AssertStatusCode(t, update, http.StatusOK)
	update.Body.Close()
	_, wrongCookie := CreatePortalCustomerWithSession(t, server, otherChannel, "Other portal viewer", "other-portal@example.test")
	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{"name": "Restricted roadmap", "workspace_id": workspace, "ql_query": fmt.Sprintf("workspace_id = %d", workspace)})
	AssertStatusCode(t, created, http.StatusCreated)
	var collection struct {
		Data models.Collection `json:"data"`
	}
	DecodeJSON(t, created, &collection)
	created.Body.Close()
	sharingPath := fmt.Sprintf("/v2/board-publications/%d", collection.Data.ID)
	policy := func(ids ...int) models.CustomerAccessPolicy {
		return models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: ids}
	}
	public := models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}
	boardSlug := "signed-roadmap"
	sharing := services.BoardSharingSave{Revision: collection.Data.SharingRevision, Enabled: true, StandaloneEnabled: true, Slug: &boardSlug, Policy: public}
	saveBoard := func(value models.CustomerAccessPolicy) {
		sharing.Policy = value
		response := MakeAuthRequest(t, server, http.MethodPut, sharingPath, sharing)
		AssertStatusCode(t, response, http.StatusOK)
		var result struct {
			Data services.BoardSharing `json:"data"`
		}
		DecodeJSON(t, response, &result)
		response.Body.Close()
		sharing.Revision = result.Data.Revision
	}
	saveBoard(public)
	placement := models.BoardPlacement{CollectionID: collection.Data.ID, Label: "Roadmap", Enabled: true, Policy: public}
	response := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), placement)
	AssertStatusCode(t, response, http.StatusCreated)
	var placed struct {
		Data models.BoardPlacement `json:"data"`
	}
	DecodeJSON(t, response, &placed)
	response.Body.Close()
	placement = placed.Data
	savePlacement := func(value models.CustomerAccessPolicy) {
		placement.Policy = value
		response := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/v2/channels/%d/board-placements/%s", channelID, placement.ID), placement)
		AssertStatusCode(t, response, http.StatusOK)
		DecodeJSON(t, response, &placed)
		response.Body.Close()
		placement = placed.Data
	}
	portalPolicy := func(value models.CustomerAccessPolicy) {
		response := makeSessionRequest(t, http.MethodPut, fmt.Sprintf("%s/api/v2/customer-access/portal/%d/policy", server.BaseURL, channelID), server.SessionCookie, value, nil)
		AssertStatusCode(t, response, http.StatusOK)
		response.Body.Close()
	}
	path := fmt.Sprintf("/api/v2/portal/%s/boards/%s", slug, placement.ID)
	check := func(path, session string, status int, code string) {
		t.Helper()
		response := makeSessionRequest(t, http.MethodGet, server.BaseURL+path, session, nil, nil)
		AssertStatusCode(t, response, status)
		defer response.Body.Close()
		if status != http.StatusOK {
			var value struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			DecodeJSON(t, response, &value)
			if value.Error.Code != code {
				t.Fatalf("%s denial=%+v want %s", path, value, code)
			}
		}
	}
	for _, scenario := range []struct {
		name                     string
		portal, board, placement models.CustomerAccessPolicy
		want                     int
	}{
		{"restricted board public portal", public, policy(orgs[0]), public, http.StatusOK},
		{"restricted portal public board", policy(orgs[0]), public, public, http.StatusOK},
		{"overlapping any-of rules", policy(orgs[0], orgs[1]), policy(orgs[0]), policy(orgs[0], orgs[1]), http.StatusOK},
		{"disjoint placement", policy(orgs[0]), policy(orgs[0]), policy(orgs[1]), http.StatusForbidden},
		{"disjoint board", policy(orgs[0]), policy(orgs[1]), public, http.StatusForbidden},
		{"empty allowlist", public, policy(), public, http.StatusForbidden},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			portalPolicy(scenario.portal)
			saveBoard(scenario.board)
			savePlacement(scenario.placement)
			code := ""
			if scenario.want == http.StatusForbidden {
				code = "insufficient_permission"
			}
			check(path, cookie, scenario.want, code)
		})
	}
	portalPolicy(policy(orgs[0]))
	saveBoard(policy(orgs[0]))
	savePlacement(policy(orgs[0]))
	itemID := SubmitPortalRequest(t, server, slug, cookie, "Externally projected request")
	upload := makePortalMultipartRequest(t, server, cookie, fmt.Sprintf("/portal/%s/requests/%d/attachments", slug, itemID), "public.png", validTestPNG(t))
	AssertStatusCode(t, upload, http.StatusCreated)
	var uploaded struct {
		Attachment struct {
			ID int `json:"id"`
		} `json:"attachment"`
	}
	DecodeJSON(t, upload, &uploaded)
	upload.Body.Close()
	attachmentID := uploaded.Attachment.ID
	edited := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/v2/items/%d", itemID), map[string]any{"description": fmt.Sprintf("Visible image ![](/api/attachments/%d/download)", attachmentID)})
	AssertStatusCode(t, edited, http.StatusOK)
	edited.Body.Close()
	for _, private := range []bool{false, true} {
		content := "Public comment"
		if private {
			content = "Private staff-only comment"
		}
		response := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/items/%d/comments", itemID), map[string]any{"content": content, "is_private": private})
		AssertStatusCode(t, response, http.StatusCreated)
		response.Body.Close()
	}
	itemResponse := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items/%d", itemID), nil)
	AssertStatusCode(t, itemResponse, http.StatusOK)
	var item struct {
		Data models.Item `json:"data"`
	}
	DecodeJSON(t, itemResponse, &item)
	itemResponse.Body.Close()
	detail := makeSessionRequest(t, http.MethodGet, server.BaseURL+path+"/items/"+item.Data.Key, cookie, nil, nil)
	AssertStatusCode(t, detail, http.StatusOK)
	content, err := io.ReadAll(detail.Body)
	detail.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), path+fmt.Sprintf("/attachments/%d/download", attachmentID)) || !strings.Contains(string(content), "Public comment") || strings.Contains(string(content), "Private staff-only comment") || strings.Contains(string(content), "/api/attachments/") {
		t.Fatalf("external projection=%s", content)
	}
	attachmentPath := path + fmt.Sprintf("/attachments/%d/download", attachmentID)
	check(attachmentPath, cookie, http.StatusOK, "")
	hide := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/v2/attachments/%d", attachmentID), map[string]any{"is_internal": true})
	AssertStatusCode(t, hide, http.StatusOK)
	hide.Body.Close()
	check(attachmentPath, cookie, http.StatusNotFound, "not_found")
	viewerID, viewerCookie := CreatePortalCustomerWithSession(t, server, channelID, "Board-only viewer", "board-only-viewer@example.test")
	viewerUpdate := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/portal-customers/%d", viewerID), map[string]any{"name": "Board-only viewer", "email": "board-only-viewer@example.test", "customer_organisation_id": orgs[0]})
	AssertStatusCode(t, viewerUpdate, http.StatusOK)
	viewerUpdate.Body.Close()
	check(path, viewerCookie, http.StatusOK, "")
	requestDetail := makeSessionRequest(t, http.MethodGet, fmt.Sprintf("%s/api/portal/%s/requests/%d", server.BaseURL, slug, itemID), viewerCookie, nil, nil)
	AssertStatusCode(t, requestDetail, http.StatusNotFound)
	var requestDenial struct {
		Code string `json:"code"`
	}
	DecodeJSON(t, requestDetail, &requestDenial)
	requestDetail.Body.Close()
	if requestDenial.Code != "ITEM_NOT_FOUND" {
		t.Fatalf("board access granted requester privileges: %+v", requestDenial)
	}
	loggedOut := makeSessionRequest(t, http.MethodPost, fmt.Sprintf("%s/api/v2/customer-access/portal/%s/auth/logout", server.BaseURL, slug), viewerCookie, nil, nil)
	AssertStatusCode(t, loggedOut, http.StatusOK)
	loggedOut.Body.Close()
	check(path, viewerCookie, http.StatusUnauthorized, "customer_login_required")
	check(path, wrongCookie, http.StatusUnauthorized, "customer_login_required")
	check(strings.Replace(path, slug, otherSlug, 1), cookie, http.StatusNotFound, "not_found")
	// A valid portal session never becomes a standalone board grant.
	standalone := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/"+boardSlug, cookie, nil, nil)
	AssertStatusCode(t, standalone, http.StatusUnauthorized)
	standalone.Body.Close()
	for _, suffix := range []string{"/items/UNKNOWN-1", "/attachments/1/download"} {
		check(path+suffix, wrongCookie, http.StatusUnauthorized, "customer_login_required")
	}
	placement.Enabled = false
	savePlacement(placement.Policy)
	check(path, cookie, http.StatusNotFound, "not_found")
	placement.Enabled = true
	savePlacement(placement.Policy)
	check(path, cookie, http.StatusOK, "")
	for _, enabled := range []bool{false, true} {
		response := MakeAuthRequest(t, server, http.MethodPut, "/admin/security-settings", map[string]any{"api_key_creation_policy": "all_users", "public_boards_enabled": enabled})
		AssertStatusCode(t, response, http.StatusOK)
		response.Body.Close()
		if enabled {
			check(path, cookie, http.StatusOK, "")
		} else {
			for _, suffix := range []string{"", "/items/UNKNOWN-1", "/attachments/1/download"} {
				check(path+suffix, cookie, http.StatusNotFound, "not_found")
			}
		}
	}
	// A disabled portal masks its placements without changing the independent publication.
	for _, want := range []int{http.StatusNotFound, http.StatusOK} {
		response := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/channels/%d/toggle", channelID), nil)
		AssertStatusCode(t, response, http.StatusOK)
		response.Body.Close()
		code := ""
		if want == http.StatusNotFound {
			code = "not_found"
		}
		check(path, cookie, want, code)
	}
	deactivated := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/portal-customers/%d/deactivate", customerID), nil)
	AssertStatusCode(t, deactivated, http.StatusOK)
	deactivated.Body.Close()
	check(path, cookie, http.StatusUnauthorized, "customer_login_required")
}
