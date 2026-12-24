package tests

import (
	"fmt"
	"io"
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
)

type testBoardPlacement struct {
	collectionID int
	placementID  string
}

// createBoardPlacement publishes a board collection and links it to the portal.
func createBoardPlacement(t *testing.T, server *TestServer, channelID, workspaceID int, name, publicSlug string, policy models.CustomerAccessPolicy) testBoardPlacement {
	t.Helper()
	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": name, "workspace_id": workspaceID, "ql_query": fmt.Sprintf("workspace_id = %d", workspaceID),
		"is_public": true, "public_slug": publicSlug,
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var collection struct {
		Data models.Collection `json:"data"`
	}
	DecodeJSON(t, created, &collection)
	created.Body.Close()
	published := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/v2/board-publications/%d", collection.Data.ID), services.BoardSharingSave{
		Revision: collection.Data.SharingRevision, Enabled: true, StandaloneEnabled: true, Slug: &publicSlug, Policy: policy,
	})
	AssertStatusCode(t, published, http.StatusOK)
	published.Body.Close()
	linked := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: collection.Data.ID, Label: name, Enabled: true, Policy: policy,
	})
	AssertStatusCode(t, linked, http.StatusCreated)
	var placement struct {
		Data models.BoardPlacement `json:"data"`
	}
	DecodeJSON(t, linked, &placement)
	linked.Body.Close()
	return testBoardPlacement{collectionID: collection.Data.ID, placementID: placement.Data.ID}
}

// staffSessionCookie logs in a created user and returns its cookie.
func staffSessionCookie(t *testing.T, server *TestServer, username, password string) string {
	t.Helper()
	response := makeRequest(t, http.MethodPost, server.APIBase+"/auth/login", "", map[string]string{
		"email_or_username": username,
		"password":          password,
	}, nil)
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("staff login %s: %d %s", username, response.StatusCode, body)
	}
	defer response.Body.Close()
	for _, cookie := range response.Cookies() {
		if cookie.Name == "session" || cookie.Name == "windshift_session" {
			return cookie.String()
		}
	}
	t.Fatalf("no session cookie for %s", username)
	return ""
}

// TestStaffBoardReadsMirrorInternalAuthorization verifies that a restricted
// board is readable by staff through the internal collection and workspace
// rules, that a staff user without access is denied everywhere, and that a
// fully public board keeps the anonymous projection for staff.
func TestStaffBoardReadsMirrorInternalAuthorization(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Staff board", shortKey("SBR"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	_, admittedCookie := CreatePortalCustomerWithSession(t, server, channelID, "Admitted", "staff-board@example.test")
	grant := MakeUnauthenticatedRequest(t, server, http.MethodPost, "/portal/"+slug+"/auth/request", map[string]any{"email": "staff-board@example.test"})
	AssertStatusCode(t, grant, http.StatusOK)
	grant.Body.Close()
	itemID := SubmitPortalRequest(t, server, slug, admittedCookie, "Staff board item")
	itemResponse := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items/%d", itemID), nil)
	AssertStatusCode(t, itemResponse, http.StatusOK)
	var item struct {
		Data models.Item `json:"data"`
	}
	DecodeJSON(t, itemResponse, &item)
	itemResponse.Body.Close()
	upload := makePortalMultipartRequest(t, server, admittedCookie, fmt.Sprintf("/portal/%s/requests/%d/attachments", slug, itemID), "staff.png", validTestPNG(t))
	AssertStatusCode(t, upload, http.StatusCreated)
	var uploaded struct {
		Attachment struct{ ID int } `json:"attachment"`
	}
	DecodeJSON(t, upload, &uploaded)
	upload.Body.Close()

	restricted := createBoardPlacement(t, server, channelID, workspace, "Restricted roadmap", "staff-restricted", models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{}})
	createBoardPlacement(t, server, channelID, workspace, "Public roadmap", "staff-public", models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}})

	// A staff user with no role in the workspace.
	_, username, password := CreateTestUserWithCredentials(t, server, "staff-limited", "staff-limited@example.test")
	limitedCookie := staffSessionCookie(t, server, username, password)
	LockDownWorkspace(t, server, workspace)

	base := fmt.Sprintf("/api/v2/portal/%s", slug)
	restrictedBoard := base + "/boards/" + restricted.placementID
	restrictedItem := restrictedBoard + "/items/" + item.Data.Key
	restrictedAttachment := fmt.Sprintf("%s/attachments/%d/download", restrictedBoard, uploaded.Attachment.ID)

	// A denied staff user cannot read the restricted collection anywhere.
	for _, path := range []string{
		server.BaseURL + "/api/public/board/staff-restricted",
		server.BaseURL + restrictedBoard,
		server.BaseURL + restrictedItem,
		server.BaseURL + restrictedAttachment,
	} {
		response := makeSessionRequest(t, http.MethodGet, path, limitedCookie, nil, nil)
		AssertStatusCode(t, response, http.StatusNotFound)
		response.Body.Close()
	}

	// Discovery omits the denied placement.
	experience := makeSessionRequest(t, http.MethodGet, server.BaseURL+base+"/experience", limitedCookie, nil, nil)
	AssertStatusCode(t, experience, http.StatusOK)
	var shell models.CustomerExperience
	DecodeJSON(t, experience, &shell)
	experience.Body.Close()
	for _, board := range shell.Boards {
		if board.ID == restricted.placementID {
			t.Fatalf("denied placement listed: %+v", shell.Boards)
		}
	}

	// Staff with access read the restricted board, item, and attachment.
	for _, path := range []string{
		server.BaseURL + restrictedBoard,
		server.BaseURL + restrictedItem,
		server.BaseURL + restrictedAttachment,
	} {
		response := makeSessionRequest(t, http.MethodGet, path, server.SessionCookie, nil, nil)
		AssertStatusCode(t, response, http.StatusOK)
		response.Body.Close()
	}
	adminExperience := makeSessionRequest(t, http.MethodGet, server.BaseURL+base+"/experience", server.SessionCookie, nil, nil)
	AssertStatusCode(t, adminExperience, http.StatusOK)
	var adminShell models.CustomerExperience
	DecodeJSON(t, adminExperience, &adminShell)
	adminExperience.Body.Close()
	found := false
	for _, board := range adminShell.Boards {
		if board.ID == restricted.placementID {
			found = true
		}
	}
	if !found {
		t.Fatalf("staff discovery=%+v", adminShell.Boards)
	}

	// A fully public board returns the anonymous projection for staff too.
	staffPublic := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/staff-public", server.SessionCookie, nil, nil)
	AssertStatusCode(t, staffPublic, http.StatusOK)
	staffBody, _ := io.ReadAll(staffPublic.Body)
	staffPublic.Body.Close()
	anonymousPublic := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/staff-public", "", nil, nil)
	AssertStatusCode(t, anonymousPublic, http.StatusOK)
	anonymousBody, _ := io.ReadAll(anonymousPublic.Body)
	anonymousPublic.Body.Close()
	if string(staffBody) != string(anonymousBody) {
		t.Fatalf("public board staff=%s anonymous=%s", staffBody, anonymousBody)
	}
}
