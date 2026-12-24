//go:build test

package tests

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
)

// TestV2TeamCalendarCRUD exercises the canonical v2 session surface for
// team-owned service-hours calendars: create, list, update, impact preview, and
// delete, all as a direct team admin.
func TestV2TeamCalendarCRUD(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	_ = CreateBearerToken(t, server)

	adminID, adminName, adminPass := CreateTestUserWithCredentials(t, server, "sla_v2_team_admin", "sla_v2_team_admin@test.com")
	adminCookie, _ := CreateAuthCredentialsForUser(t, server, adminName, adminPass)

	teamResp := MakeAuthRequest(t, server, http.MethodPost, "/teams", map[string]any{"name": "V2 Team Calendar"})
	AssertStatusCode(t, teamResp, http.StatusCreated)
	var team map[string]any
	DecodeJSON(t, teamResp, &team)
	_ = teamResp.Body.Close()
	teamID := int(team["id"].(float64))
	addResp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/teams/%d/members", teamID), map[string]any{"user_ids": []int{adminID}, "role": "admin"})
	AssertStatusCode(t, addResp, http.StatusOK)
	_ = addResp.Body.Close()

	base := fmt.Sprintf("%s/api/v2/teams/%d/working-calendars", server.BaseURL, teamID)

	// Create.
	resp := makeSessionRequest(t, http.MethodPost, base, adminCookie, map[string]any{"name": "Team hours", "timezone": "UTC"}, nil)
	AssertStatusCode(t, resp, http.StatusCreated)
	var calendar models.WorkingCalendar
	DecodeJSON(t, resp, &calendar)
	_ = resp.Body.Close()
	if calendar.ID == 0 || calendar.Name != "Team hours" || calendar.TeamID == nil || *calendar.TeamID != teamID {
		t.Fatalf("created calendar = %#v", calendar)
	}

	// List.
	resp = makeSessionRequest(t, http.MethodGet, base, adminCookie, nil, nil)
	AssertStatusCode(t, resp, http.StatusOK)
	var calendars []models.WorkingCalendar
	DecodeJSON(t, resp, &calendars)
	_ = resp.Body.Close()
	if len(calendars) != 1 || calendars[0].ID != calendar.ID {
		t.Fatalf("listed calendars = %#v", calendars)
	}

	// Update.
	resp = makeSessionRequest(t, http.MethodPut, fmt.Sprintf("%s/%d", base, calendar.ID), adminCookie, map[string]any{"name": "Team hours v2", "timezone": "Europe/Berlin"}, nil)
	AssertStatusCode(t, resp, http.StatusOK)
	var updated models.WorkingCalendar
	DecodeJSON(t, resp, &updated)
	_ = resp.Body.Close()
	if updated.Name != "Team hours v2" || updated.Timezone != "Europe/Berlin" {
		t.Fatalf("updated calendar = %#v", updated)
	}

	// Impact preview is scoped to the owning team.
	resp = makeSessionRequest(t, http.MethodGet, fmt.Sprintf("%s/%d/impact", base, calendar.ID), adminCookie, nil, nil)
	AssertStatusCode(t, resp, http.StatusOK)
	var impact models.SLACalendarImpact
	DecodeJSON(t, resp, &impact)
	_ = resp.Body.Close()
	if impact.CalendarID != calendar.ID {
		t.Fatalf("impact = %#v", impact)
	}

	// Delete.
	resp = makeSessionRequest(t, http.MethodDelete, fmt.Sprintf("%s/%d", base, calendar.ID), adminCookie, nil, nil)
	AssertStatusCode(t, resp, http.StatusNoContent)
	_ = resp.Body.Close()

	resp = makeSessionRequest(t, http.MethodGet, base, adminCookie, nil, nil)
	AssertStatusCode(t, resp, http.StatusOK)
	DecodeJSON(t, resp, &calendars)
	_ = resp.Body.Close()
	if len(calendars) != 0 {
		t.Fatalf("calendars after delete = %#v", calendars)
	}
}

// TestV2TeamCalendarRequiresTeamAdmin pins the denial contract: an unrelated
// user gets 403 (not the legacy 404 "team not found"), while a global team
// manager reaches the route without team membership.
func TestV2TeamCalendarRequiresTeamAdmin(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	_ = CreateBearerToken(t, server)

	_, outsiderName, outsiderPass := CreateTestUserWithCredentials(t, server, "sla_v2_team_outsider", "sla_v2_team_outsider@test.com")
	outsiderCookie, _ := CreateAuthCredentialsForUser(t, server, outsiderName, outsiderPass)

	teamResp := MakeAuthRequest(t, server, http.MethodPost, "/teams", map[string]any{"name": "V2 Team Denial"})
	AssertStatusCode(t, teamResp, http.StatusCreated)
	var team map[string]any
	DecodeJSON(t, teamResp, &team)
	_ = teamResp.Body.Close()
	teamID := int(team["id"].(float64))

	base := fmt.Sprintf("%s/api/v2/teams/%d/working-calendars", server.BaseURL, teamID)

	read := makeSessionRequest(t, http.MethodGet, base, outsiderCookie, nil, nil)
	AssertStatusCode(t, read, http.StatusForbidden)
	var denial struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	DecodeJSON(t, read, &denial)
	_ = read.Body.Close()
	if denial.Error.Code != "insufficient_permission" {
		t.Fatalf("denial = %+v", denial)
	}

	write := makeSessionRequest(t, http.MethodPost, base, outsiderCookie, map[string]any{"name": "Nope", "timezone": "UTC"}, nil)
	AssertStatusCode(t, write, http.StatusForbidden)
	_ = write.Body.Close()

	// The default session user holds global teams.manage and needs no membership.
	list := makeSessionRequest(t, http.MethodGet, base, server.SessionCookie, nil, nil)
	AssertStatusCode(t, list, http.StatusOK)
	_ = list.Body.Close()

	// The legacy session route shares the fixed authorization: 403, not 404.
	legacy := makeSessionRequest(t, http.MethodGet, fmt.Sprintf("%s/api/teams/%d/working-calendars", server.BaseURL, teamID), outsiderCookie, nil, nil)
	AssertStatusCode(t, legacy, http.StatusForbidden)
	_ = legacy.Body.Close()
}
