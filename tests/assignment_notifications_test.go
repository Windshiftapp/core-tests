package tests

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
)

func TestAssignmentNotificationsThroughInbox(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	workspaceID, key := CreateTestWorkspace(t, ts, "Assignment notification inbox", shortKey("AN"))
	taskType := GetItemTypes(t, ts, GetDefaultConfigurationSet(t, ts))["Task"]

	newUser := func(name string, roleWorkspaceID int) (int, string) {
		t.Helper()
		id, username, password := CreateTestUserWithCredentials(t, ts, name, name+"@test.example")
		AssignWorkspaceRole(t, ts, id, roleWorkspaceID, "Editor")
		return id, CreateBearerTokenForUser(t, ts, username, password)
	}
	firstID, firstSession := newUser("assignment_inbox_first", workspaceID)
	secondID, secondSession := newUser("assignment_inbox_second", workspaceID)
	create := func(title string, assigneeID *int) models.Item {
		t.Helper()
		body := map[string]any{"title": title, "workspace_id": workspaceID, "item_type_id": taskType}
		if assigneeID != nil {
			body["assignee_id"] = *assigneeID
		}
		res := MakeAuthRequest(t, ts, http.MethodPost, "/v2/items", body)
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusCreated)
		var doc struct {
			Data models.Item `json:"data"`
		}
		DecodeJSON(t, res, &doc)
		if doc.Data.ID <= 0 || doc.Data.WorkspaceItemNumber <= 0 {
			t.Fatalf("invalid created item: %+v", doc.Data)
		}
		return doc.Data
	}
	patch := func(item models.Item, body map[string]any) {
		t.Helper()
		res := MakeAuthRequest(t, ts, http.MethodPatch, fmt.Sprintf("/v2/items/%d", item.ID), body)
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
	}
	type notice struct{ url, kind, title, message string }
	itemNotice := func(item models.Item, kind, title, prefix string) notice {
		return notice{
			fmt.Sprintf("/workspaces/%d/items/%d", workspaceID, item.ID),
			kind, title, fmt.Sprintf("%s%s-%d", prefix, key, item.WorkspaceItemNumber),
		}
	}
	assignment := func(item models.Item) notice {
		return itemNotice(item, "assignment", "Item Assigned", "You have been assigned to: ")
	}
	assertInbox := func(session string, want ...notice) {
		t.Helper()
		res := MakeAuthRequestWithToken(t, ts, session, http.MethodGet, "/notifications", nil)
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
		var rows []models.Notification
		DecodeJSON(t, res, &rows)
		got := make(map[notice]int, len(rows))
		for _, row := range rows {
			got[notice{row.ActionURL, row.Type, row.Title, row.Message}]++
		}
		expected := make(map[notice]int, len(want))
		for _, row := range want {
			expected[row]++
		}
		if !maps.Equal(got, expected) {
			t.Fatalf("inbox = %+v, want %+v", got, expected)
		}
	}

	assigned := create("Initially assigned", &firstID)
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned))

	unassigned := create("Initially unassigned", nil)
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned))
	assertInbox(secondSession)

	patch(unassigned, map[string]any{"assignee_id": firstID})
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned), assignment(unassigned))

	patch(unassigned, map[string]any{"assignee_id": secondID, "title": "Reassigned and renamed"})
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned), assignment(unassigned))
	assertInbox(secondSession, assignment(unassigned))

	patch(unassigned, map[string]any{"assignee_id": secondID})
	patch(unassigned, map[string]any{"assignee_id": secondID, "title": "Still assigned to the same person"})
	patch(unassigned, map[string]any{"assignee_id": nil})
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned), assignment(unassigned))
	assertInbox(secondSession, assignment(unassigned))

	auth := MakeAuthRequest(t, ts, http.MethodGet, "/auth/me", nil)
	defer auth.Body.Close()
	AssertStatusCode(t, auth, http.StatusOK)
	var actor struct {
		User models.User `json:"user"`
	}
	DecodeJSON(t, auth, &actor)
	LockDownWorkspace(t, ts, workspaceID)
	otherWorkspaceID, _ := CreateTestWorkspace(t, ts, "Outsider's workspace", shortKey("ANO"))
	outsiderID, outsiderSession := newUser("assignment_inbox_outsider", otherWorkspaceID)
	denied := makeSessionRequest(t, http.MethodGet, fmt.Sprintf("%s/api/v2/items/%d", ts.BaseURL, assigned.ID), outsiderSession, nil, nil)
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusNotFound)

	scheme := models.NotificationSetting{
		Name: "Assignment inbox test", IsActive: true, CreatedBy: actor.User.ID,
		EventRules: []models.NotificationEventRule{
			{EventType: models.EventItemAssigned, IsEnabled: true, NotifyAssignee: true,
				CustomRecipients: fmt.Sprintf("[%d,%d,%d,%d]", firstID, secondID, actor.User.ID, outsiderID)},
			{EventType: models.EventItemUpdated, IsEnabled: true, NotifyAssignee: true},
			{EventType: models.EventStatusChanged, IsEnabled: true, NotifyAssignee: true},
			{EventType: models.EventItemCreated, IsEnabled: true, NotifyAssignee: true},
		},
	}
	configure := MakeAuthRequest(t, ts, http.MethodPost, "/notification-settings", scheme)
	defer configure.Body.Close()
	AssertStatusCode(t, configure, http.StatusCreated)
	DecodeJSON(t, configure, &scheme)
	bind := MakeAuthRequest(t, ts, http.MethodPost,
		fmt.Sprintf("/configuration-sets/%d/notification-settings", GetDefaultConfigurationSet(t, ts)),
		map[string]int{"notification_setting_id": scheme.ID})
	defer bind.Body.Close()
	AssertStatusCode(t, bind, http.StatusCreated)

	configured := create("Assigned with additional rules", &firstID)
	waitForNotificationLane(t, ts)
	createdNotice := itemNotice(configured, "info", "New Item Created", "New work item created: ")
	observerNotice := itemNotice(configured, "assignment", "Item Assigned", "Assignee changed for: ")
	assertInbox(firstSession, assignment(assigned), assignment(unassigned), assignment(configured), createdNotice)
	assertInbox(secondSession, assignment(unassigned), observerNotice)
	assertInbox(outsiderSession)
	assertInbox(ts.SessionCookie)

	patch(configured, map[string]any{"assignee_id": nil})
	waitForNotificationLane(t, ts)
	assertInbox(secondSession, assignment(unassigned), observerNotice)

	statusRes := MakeAuthRequest(t, ts, http.MethodGet, "/statuses", nil)
	defer statusRes.Body.Close()
	AssertStatusCode(t, statusRes, http.StatusOK)
	var statuses []models.Status
	DecodeJSON(t, statusRes, &statuses)
	inProgress := slices.IndexFunc(statuses, func(status models.Status) bool { return status.Name == "In Progress" })
	if inProgress < 0 {
		t.Fatal("default In Progress status is missing")
	}
	transition := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", configured.ID), map[string]any{
		"to_status_id": statuses[inProgress].ID,
		"fields":       map[string]any{"assignee_id": secondID, "title": "Assigned, renamed and transitioned"},
	})
	defer transition.Body.Close()
	AssertStatusCode(t, transition, http.StatusOK)
	waitForNotificationLane(t, ts)
	assertInbox(secondSession, assignment(unassigned), observerNotice, assignment(configured),
		itemNotice(configured, "status_change", "Status Changed", "Status changed to In Progress for: "),
		itemNotice(configured, "info", "Item Updated", "Work item updated: "))
	assertInbox(outsiderSession)
	assertInbox(ts.SessionCookie)

	team := MakeAuthRequest(t, ts, http.MethodPost, "/teams", map[string]any{"name": "Assignment team"})
	defer team.Body.Close()
	AssertStatusCode(t, team, http.StatusCreated)
	var teamData struct {
		ID int `json:"id"`
	}
	DecodeJSON(t, team, &teamData)
	member := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/teams/%d/members", teamData.ID),
		map[string]any{"user_ids": []int{secondID}, "role": "member"})
	defer member.Body.Close()
	AssertStatusCode(t, member, http.StatusOK)
	teamItem := create("Team and assignee edit", nil)
	patch(teamItem, map[string]any{"assignee_id": secondID, "team_id": teamData.ID})
	waitForNotificationLane(t, ts)
	assertInbox(secondSession, assignment(unassigned), observerNotice, assignment(configured),
		itemNotice(configured, "status_change", "Status Changed", "Status changed to In Progress for: "),
		itemNotice(configured, "info", "Item Updated", "Work item updated: "),
		assignment(teamItem), itemNotice(teamItem, "info", "Item Updated", "Work item updated: "))

	scheme.EventRules[0].IsEnabled = false
	disable := MakeAuthRequest(t, ts, http.MethodPut, fmt.Sprintf("/notification-settings/%d", scheme.ID), scheme)
	defer disable.Body.Close()
	AssertStatusCode(t, disable, http.StatusOK)
	disabled := create("Assignment rule disabled", &firstID)
	waitForNotificationLane(t, ts)
	assertInbox(firstSession, assignment(assigned), assignment(unassigned), assignment(configured), createdNotice, observerNotice,
		itemNotice(teamItem, "assignment", "Item Assigned", "Assignee changed for: "),
		itemNotice(disabled, "info", "New Item Created", "New work item created: "))
}

func waitForNotificationLane(t *testing.T, ts *TestServer) {
	t.Helper()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		res := MakeAuthRequest(t, ts, http.MethodGet, "/admin/diagnostics/domain-events", nil)
		AssertStatusCode(t, res, http.StatusOK)
		var doc struct {
			SideEffects struct {
				Notification map[string]int64 `json:"notification"`
			} `json:"side_effects"`
		}
		DecodeJSON(t, res, &doc)
		res.Body.Close()
		stats := doc.SideEffects.Notification
		if stats["events_dropped"] != 0 || stats["errors"] != 0 {
			t.Fatalf("notification lane failed to process events: %v", stats)
		}
		if stats["events_queued"] > 0 && stats["events_processed"] == stats["events_queued"] &&
			stats["pending_events"] == 0 && stats["active_workers"] == 0 {
			return
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatalf("notification lane did not drain: %v", stats)
		}
	}
}
