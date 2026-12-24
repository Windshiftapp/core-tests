package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"windshift/internal/models"
)

// TestItemIncidentPagesResponder proves the escalation step actually delivers a
// page: a triggered incident with an in-app notification rule targeting an
// on-call responder produces a visible notification for them, even though the
// responder has no workspace role on the item's workspace.
func TestItemIncidentPagesResponder(t *testing.T) {
	t.Run("direct user", func(t *testing.T) { testIncidentPage(t, "user") })
	t.Run("schedule with leave", func(t *testing.T) { testIncidentPage(t, "on_call_schedule") })
}

func testIncidentPage(t *testing.T, targetType string) {
	t.Helper()
	dbType := GetDBType()
	server, cleanup := StartTestServer(t, dbType)
	defer cleanup()
	CreateBearerToken(t, server)

	workspaceID, _ := CreateTestWorkspace(t, server, "Incident paging", shortKey("INP"))
	itemTypes := GetItemTypes(t, server, GetDefaultConfigurationSet(t, server))
	itemTypeID := RequireItemTypeID(t, itemTypes, "Task")

	teamResp := MakeAuthRequest(t, server, http.MethodPost, "/teams", map[string]interface{}{"name": fmt.Sprintf("Paging Team %d", workspaceID)})
	AssertStatusCode(t, teamResp, http.StatusCreated)
	var team map[string]interface{}
	DecodeJSON(t, teamResp, &team)
	teamResp.Body.Close()
	teamID := int(team["id"].(float64))

	policyResp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/teams/%d/on-call/escalation-policies", teamID), map[string]interface{}{
		"name": "Primary", "repeat_count": 1,
	})
	AssertStatusCode(t, policyResp, http.StatusCreated)
	var policy map[string]interface{}
	DecodeJSON(t, policyResp, &policy)
	policyResp.Body.Close()
	policyID := int(policy["id"].(float64))

	responder := fmt.Sprintf("incident-paged-%d", teamID)
	responderID, responderUser, responderPass := CreateTestUserWithCredentials(t, server, responder, responder+"@example.com")
	addResp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/teams/%d/members", teamID), map[string]interface{}{
		"user_ids": []int{responderID}, "role": "member",
	})
	AssertStatusCode(t, addResp, http.StatusOK)
	addResp.Body.Close()
	responderToken := CreateBearerTokenForUser(t, server, responderUser, responderPass)

	targetID := responderID
	var absentToken string
	if targetType == "on_call_schedule" {
		targetID, absentToken = createScheduleWithLeave(t, server, teamID, responderID)
	}

	rulesResp := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/on-call/escalation-policies/%d/rules", policyID), map[string]interface{}{
		"rules": []map[string]interface{}{
			{
				"step_order":               0,
				"escalation_delay_minutes": 30,
				"target_type":              targetType,
				"target_id":                targetID,
				"notification_rules": []map[string]interface{}{
					{"notification_type": "in_app", "delay_minutes": 0, "repeat_count": 1},
				},
			},
		},
	})
	AssertStatusCode(t, rulesResp, http.StatusOK)
	rulesResp.Body.Close()

	createResp := MakeAuthRequest(t, server, http.MethodPost, "/v2/items", map[string]interface{}{
		"workspace_id": workspaceID, "item_type_id": itemTypeID, "title": "Page someone", "team_id": teamID,
	})
	AssertStatusCode(t, createResp, http.StatusCreated)
	var item map[string]interface{}
	DecodeJSON(t, createResp, &item)
	createResp.Body.Close()
	itemID := int(item["id"].(float64))

	triggerResp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/items/%d/incident", itemID), nil)
	AssertStatusCode(t, triggerResp, http.StatusCreated)
	triggerResp.Body.Close()

	if absentToken != "" && hasIncidentPage(t, server, absentToken, itemID) {
		t.Error("incident page was delivered to the user on leave")
	}
	if !hasIncidentPage(t, server, responderToken, itemID) {
		t.Errorf("responder did not receive an incident page for item %d", itemID)
	}
}

func hasIncidentPage(t *testing.T, server *TestServer, token string, itemID int) bool {
	t.Helper()
	notifResp := MakeAuthRequestWithToken(t, server, token, http.MethodGet, "/notifications", nil)
	AssertStatusCode(t, notifResp, http.StatusOK)
	var notifications []map[string]interface{}
	DecodeJSON(t, notifResp, &notifications)
	notifResp.Body.Close()

	for _, notification := range notifications {
		if notification["type"] != "incident" {
			continue
		}
		actionURL, _ := notification["action_url"].(string)
		if !strings.Contains(actionURL, fmt.Sprintf("/items/%d", itemID)) {
			continue
		}
		return true
	}
	return false
}

func createScheduleWithLeave(t *testing.T, server *TestServer, teamID, substituteID int) (int, string) {
	t.Helper()
	request := func(method, path string, body any, status int, result any) {
		t.Helper()
		resp := MakeAuthRequest(t, server, method, path, body)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, status)
		if result != nil {
			DecodeJSON(t, resp, result)
		}
	}
	absent := fmt.Sprintf("absent-responder-%d", teamID)
	absentID, username, password := CreateTestUserWithCredentials(t, server, absent, absent+"@example.com")
	request(http.MethodPost, fmt.Sprintf("/teams/%d/members", teamID), map[string]any{
		"user_ids": []int{absentID}, "role": "member",
	}, http.StatusOK, nil)
	today := time.Now().UTC()
	start := today.AddDate(0, 0, -1).Format(time.DateOnly)
	request(http.MethodPost, fmt.Sprintf("/users/%d/leave", absentID), map[string]any{
		"start_date": start, "end_date": today.AddDate(0, 0, 1).Format(time.DateOnly), "substitute_user_id": substituteID,
	}, http.StatusCreated, nil)
	list := fmt.Sprintf("/teams/%d/on-call/schedules", teamID)
	var schedule models.OnCallSchedule
	request(http.MethodPost, list, map[string]any{"name": "Pager", "timezone": "UTC"}, http.StatusCreated, &schedule)
	base := fmt.Sprintf("/on-call/schedules/%d", schedule.ID)
	var layer models.OnCallScheduleLayer
	request(http.MethodPost, base+"/layers", map[string]any{
		"name": "Primary", "priority": 1, "rotation_type": "daily", "rotation_interval_days": 1,
		"handoff_time": "00:00", "start_date": start,
	}, http.StatusCreated, &layer)
	request(http.MethodPut, fmt.Sprintf("%s/layers/%d/members", base, layer.ID), map[string]any{
		"user_ids": []int{absentID},
	}, http.StatusOK, nil)

	var overview []models.OnCallSchedule
	request(http.MethodGet, list, nil, http.StatusOK, &overview)
	if len(overview) != 1 || overview[0].CurrentOnCall == nil {
		t.Fatalf("missing current roster in overview: %+v", overview)
	}
	var current models.CurrentOnCallResponse
	request(http.MethodGet, base+"/current", nil, http.StatusOK, &current)
	for _, roster := range []*models.CurrentOnCallResponse{overview[0].CurrentOnCall, &current} {
		if roster.ScheduleID != schedule.ID || len(roster.OnCall) != 1 || roster.OnCall[0].UserID != substituteID {
			t.Errorf("current roster = %+v, want only substitute %d", roster, substituteID)
		}
	}
	return schedule.ID, CreateBearerTokenForUser(t, server, username, password)
}
