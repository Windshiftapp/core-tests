package tests

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
)

// staffActor reports whether a test actor is an internal (staff) session.
func staffActor(name string) bool {
	return name == "internal admin" || name == "staff and customer"
}

func TestRestrictedPortalBootstrapRendersShell(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Portal shell", shortKey("PSH"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	_, admittedCookie := CreatePortalCustomerWithSession(t, server, channelID, "Admitted", "shell-admitted@example.test")
	_, deniedCookie := CreatePortalCustomerWithSession(t, server, channelID, "Denied", "shell-denied@other.test")
	// Open registration creates the channel grant through the real sign-in flow.
	grant := MakeUnauthenticatedRequest(t, server, http.MethodPost, "/portal/"+slug+"/auth/request", map[string]any{"email": "shell-admitted@example.test"})
	AssertStatusCode(t, grant, http.StatusOK)
	grant.Body.Close()

	configURL := fmt.Sprintf("/channels/%d/config", channelID)
	policyURL := fmt.Sprintf("/api/v2/customer-access/portal/%d/policy", channelID)
	bootstrap := server.BaseURL + "/api/portal/" + slug + "/bootstrap"
	content := server.BaseURL + "/api/portal/" + slug
	actors := []struct{ name, cookie string }{
		{"anonymous", ""},
		{"internal admin", server.SessionCookie},
		{"inadmissible", deniedCookie},
		{"admitted", admittedCookie},
	}
	for _, restriction := range []struct {
		name   string
		config map[string]any
		policy map[string]any
		// contentSeen is whether the branded bootstrap exposes full config;
		// contentCode is the portal metadata read status.
		contentSeen map[string]bool
		contentCode map[string]int
	}{
		{
			name:        "admission",
			config:      map[string]any{"portal_registration_mode": "manual", "portal_allowed_domains": []string{"example.test"}},
			policy:      map[string]any{"mode": "public", "organisation_ids": []int{}},
			contentSeen: map[string]bool{"anonymous": false, "internal admin": true, "inadmissible": false, "admitted": true},
			contentCode: map[string]int{"anonymous": http.StatusUnauthorized, "internal admin": http.StatusOK, "inadmissible": http.StatusUnauthorized, "admitted": http.StatusOK},
		},
		{
			name:        "audience",
			config:      map[string]any{"portal_registration_mode": "open", "portal_allowed_domains": []string{}},
			policy:      map[string]any{"mode": "organisations", "organisation_ids": []int{}},
			contentSeen: map[string]bool{"anonymous": false, "internal admin": true, "inadmissible": false, "admitted": false},
			// An organisation policy that excludes the customer revokes the portal
			// session at validation, so the read is an unauthenticated 401.
			contentCode: map[string]int{"anonymous": http.StatusUnauthorized, "internal admin": http.StatusOK, "inadmissible": http.StatusUnauthorized, "admitted": http.StatusUnauthorized},
		},
	} {
		t.Run(restriction.name, func(t *testing.T) {
			updated := MakeAuthRequest(t, server, http.MethodPut, configURL, map[string]any{"config": restriction.config})
			AssertStatusCode(t, updated, http.StatusOK)
			updated.Body.Close()
			saved := makeSessionRequest(t, http.MethodPut, server.BaseURL+policyURL, server.SessionCookie, restriction.policy, nil)
			AssertStatusCode(t, saved, http.StatusOK)
			saved.Body.Close()
			for _, actor := range actors {
				t.Run(actor.name, func(t *testing.T) {
					response := makeSessionRequest(t, http.MethodGet, bootstrap, actor.cookie, nil, nil)
					defer response.Body.Close()
					AssertStatusCode(t, response, http.StatusOK)
					var body struct {
						Portal map[string]any `json:"portal"`
					}
					DecodeJSON(t, response, &body)
					if _, hasChannel := body.Portal["channel_id"]; hasChannel != restriction.contentSeen[actor.name] {
						t.Fatalf("bootstrap portal=%+v want content=%v", body.Portal, restriction.contentSeen[actor.name])
					}
					read := makeSessionRequest(t, http.MethodGet, content, actor.cookie, nil, nil)
					defer read.Body.Close()
					AssertStatusCode(t, read, restriction.contentCode[actor.name])
				})
			}
		})
	}
}

func TestPortalBoardRequiresAdmittedIdentity(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Board admission", shortKey("ADM"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	_, admittedCookie := CreatePortalCustomerWithSession(t, server, channelID, "Admitted", "admitted@example.test")
	_, deniedCookie := CreatePortalCustomerWithSession(t, server, channelID, "Not admitted", "denied@other.test")
	// Open registration creates the channel grant through the real sign-in flow.
	grant := MakeUnauthenticatedRequest(t, server, http.MethodPost, "/portal/"+slug+"/auth/request", map[string]any{"email": "admitted@example.test"})
	AssertStatusCode(t, grant, http.StatusOK)
	grant.Body.Close()
	itemID := SubmitPortalRequest(t, server, slug, admittedCookie, "Admitted board item")
	itemResponse := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items/%d", itemID), nil)
	AssertStatusCode(t, itemResponse, http.StatusOK)
	var item struct {
		Data models.Item `json:"data"`
	}
	DecodeJSON(t, itemResponse, &item)
	itemResponse.Body.Close()
	upload := makePortalMultipartRequest(t, server, admittedCookie, fmt.Sprintf("/portal/%s/requests/%d/attachments", slug, itemID), "admission.png", validTestPNG(t))
	AssertStatusCode(t, upload, http.StatusCreated)
	var uploaded struct {
		Attachment struct{ ID int } `json:"attachment"`
	}
	DecodeJSON(t, upload, &uploaded)
	upload.Body.Close()
	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": "Admission roadmap", "workspace_id": workspace, "ql_query": fmt.Sprintf("workspace_id = %d", workspace),
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var collection struct {
		Data models.Collection `json:"data"`
	}
	DecodeJSON(t, created, &collection)
	created.Body.Close()
	public := models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}
	published := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/v2/board-publications/%d", collection.Data.ID), services.BoardSharingSave{
		Revision: collection.Data.SharingRevision, Enabled: true, StandaloneEnabled: false, Policy: public,
	})
	AssertStatusCode(t, published, http.StatusOK)
	published.Body.Close()
	linked := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/channels/%d/board-placements", channelID), models.BoardPlacement{
		CollectionID: collection.Data.ID, Label: "Roadmap", Enabled: true, Policy: public,
	})
	AssertStatusCode(t, linked, http.StatusCreated)
	var placement struct {
		Data models.BoardPlacement `json:"data"`
	}
	DecodeJSON(t, linked, &placement)
	linked.Body.Close()
	base := fmt.Sprintf("/api/v2/portal/%s", slug)
	board := base + "/boards/" + placement.Data.ID
	paths := []string{base + "/experience", board, board + "/items/" + item.Data.Key, fmt.Sprintf("%s/attachments/%d/download", board, uploaded.Attachment.ID)}
	for _, config := range []struct {
		name, mode string
		domains    []string
		restricted bool
	}{
		{"manual", "manual", []string{}, true},
		{"domain allowlist", "open", []string{"example.test"}, true},
		{"manual and domain allowlist", "manual", []string{"example.test"}, true},
		{"open", "open", []string{}, false},
		{"legacy open", "", []string{}, false},
	} {
		t.Run(config.name, func(t *testing.T) {
			updated := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/channels/%d/config", channelID), map[string]any{"config": map[string]any{
				"portal_registration_mode": config.mode, "portal_allowed_domains": config.domains,
			}})
			AssertStatusCode(t, updated, http.StatusOK)
			updated.Body.Close()
			for _, actor := range []struct{ name, cookie string }{{"anonymous", ""}, {"internal admin", server.SessionCookie}, {"inadmissible", deniedCookie}, {"admitted", admittedCookie}, {"staff and customer", server.SessionCookie + "; " + admittedCookie}} {
				for _, path := range paths {
					t.Run(actor.name+path, func(t *testing.T) {
						// The experience always renders a shell. A restricted board is
						// listed for admitted customers and for staff with internal
						// collection access; anonymous and denied viewers get no boards.
						if path == base+"/experience" {
							response := makeSessionRequest(t, http.MethodGet, server.BaseURL+path, actor.cookie, nil, nil)
							defer response.Body.Close()
							AssertStatusCode(t, response, http.StatusOK)
							var experience models.CustomerExperience
							DecodeJSON(t, response, &experience)
							wantBoards := !config.restricted || actor.name == "admitted" || staffActor(actor.name)
							if got := len(experience.Boards) == 1 && experience.Boards[0].ID == placement.Data.ID; got != wantBoards {
								t.Fatalf("experience boards=%+v want visible=%v", experience.Boards, wantBoards)
							}
							if wantAuthenticated := actor.name != "anonymous"; experience.Authenticated != wantAuthenticated {
								t.Fatalf("experience authenticated=%v want %v", experience.Authenticated, wantAuthenticated)
							}
							// Staff identity wins when both cookies are present, so the
							// viewer is staff rather than the customer.
							if experience.IsInternal != staffActor(actor.name) {
								t.Fatalf("experience is_internal=%v want %v", experience.IsInternal, staffActor(actor.name))
							}
							return
						}
						status, code := http.StatusOK, ""
						if config.restricted && actor.name != "admitted" && !staffActor(actor.name) {
							status, code = http.StatusUnauthorized, "customer_login_required"
							if actor.name == "inadmissible" {
								status, code = http.StatusForbidden, "insufficient_permission"
							}
						}
						response := makeSessionRequest(t, http.MethodGet, server.BaseURL+path, actor.cookie, nil, nil)
						defer response.Body.Close()
						if response.StatusCode != status {
							AssertStatusCode(t, response, status)
							return
						}
						if code != "" {
							var denial struct {
								Error struct{ Code string } `json:"error"`
							}
							DecodeJSON(t, response, &denial)
							if denial.Error.Code != code {
								t.Fatalf("denial=%+v want %s", denial, code)
							}
						}
					})
				}
			}
		})
	}
}
