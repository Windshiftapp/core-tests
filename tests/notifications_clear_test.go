package tests

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
)

func TestClearNotificationsPersistsAcrossReload(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)

	for _, title := range []string{"First", "Second"} {
		response := MakeAuthRequest(t, server, http.MethodPost, "/notifications", map[string]any{
			"title":   title,
			"message": "Persistent notification",
			"type":    "info",
		})
		AssertStatusCode(t, response, http.StatusCreated)
		response.Body.Close()
	}

	unauthenticated := makeSessionRequest(t, http.MethodDelete, server.APIBase+"/notifications", "", nil, nil)
	AssertStatusCode(t, unauthenticated, http.StatusUnauthorized)
	unauthenticated.Body.Close()

	clearResponse := MakeAuthRequest(t, server, http.MethodDelete, "/notifications", nil)
	AssertStatusCode(t, clearResponse, http.StatusNoContent)
	clearResponse.Body.Close()

	reloadResponse := MakeAuthRequest(t, server, http.MethodGet, "/notifications", nil)
	defer reloadResponse.Body.Close()
	AssertStatusCode(t, reloadResponse, http.StatusOK)

	var notifications []models.Notification
	DecodeJSON(t, reloadResponse, &notifications)
	if len(notifications) != 0 {
		t.Fatalf("notifications after clear and reload = %d, want 0", len(notifications))
	}
}

func TestDeleteNotificationPersistsAcrossReload(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)

	created := MakeAuthRequest(t, server, http.MethodPost, "/notifications", map[string]any{
		"title":   "Dismiss me",
		"message": "Persistent notification",
		"type":    "info",
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var dismissed models.Notification
	DecodeJSON(t, created, &dismissed)
	created.Body.Close()

	kept := MakeAuthRequest(t, server, http.MethodPost, "/notifications", map[string]any{
		"title":   "Keep me",
		"message": "Persistent notification",
		"type":    "info",
	})
	AssertStatusCode(t, kept, http.StatusCreated)
	kept.Body.Close()

	deleteResponse := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/notifications/%d", dismissed.ID), nil)
	AssertStatusCode(t, deleteResponse, http.StatusNoContent)
	deleteResponse.Body.Close()

	reloadResponse := MakeAuthRequest(t, server, http.MethodGet, "/notifications", nil)
	defer reloadResponse.Body.Close()
	AssertStatusCode(t, reloadResponse, http.StatusOK)

	var notifications []models.Notification
	DecodeJSON(t, reloadResponse, &notifications)
	if len(notifications) != 1 || notifications[0].Title != "Keep me" {
		t.Fatalf("notifications after dismiss and reload = %+v, want only the kept notification", notifications)
	}
}

func TestNotificationSeenSnapshotLeavesLaterNotificationsUnseen(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	create := func(session, title string) models.Notification {
		t.Helper()
		response := MakeAuthRequestWithToken(t, ts, session, http.MethodPost, "/notifications", map[string]string{
			"title": title, "message": title, "type": "info",
		})
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
		var row models.Notification
		DecodeJSON(t, response, &row)
		return row
	}
	inbox := func(session string) []models.Notification {
		t.Helper()
		response := MakeAuthRequestWithToken(t, ts, session, http.MethodGet, "/notifications", nil)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusOK)
		var rows []models.Notification
		DecodeJSON(t, response, &rows)
		return rows
	}

	displayed := create(ts.SessionCookie, "Displayed")
	snapshot := inbox(ts.SessionCookie)
	if len(snapshot) != 1 || snapshot[0].ID != displayed.ID || snapshot[0].SeenAt != nil {
		t.Fatalf("displayed snapshot = %+v", snapshot)
	}
	later := create(ts.SessionCookie, "Arrived after snapshot")
	_, username, password := CreateTestUserWithCredentials(t, ts, "seen_other_inbox", "seen_other_inbox@test.example")
	otherSession := CreateBearerTokenForUser(t, ts, username, password)
	other := create(otherSession, "Another user's notification")

	write := MakeAuthRequest(t, ts, http.MethodPatch, "/notifications/seen-all",
		map[string][]int{"notification_ids": {snapshot[0].ID, other.ID}})
	defer write.Body.Close()
	AssertStatusCode(t, write, http.StatusOK)
	rows := inbox(ts.SessionCookie)
	if len(rows) != 2 {
		t.Fatalf("reloaded inbox = %+v, want two rows", rows)
	}
	for _, row := range rows {
		if row.Read || (row.ID == displayed.ID && row.SeenAt == nil) || (row.ID == later.ID && row.SeenAt != nil) {
			t.Errorf("row %d read=%t seen=%v; only displayed row %d should be seen and neither read", row.ID, row.Read, row.SeenAt, displayed.ID)
		}
	}
	if rows := inbox(otherSession); len(rows) != 1 || rows[0].ID != other.ID || rows[0].SeenAt != nil {
		t.Fatalf("another user's inbox changed: %+v", rows)
	}
	// Check storage as well as the HTTP response, which can come from the inbox cache.
	var seenCount, seenID int
	err := ts.DB().QueryRow(`SELECT COUNT(*), COALESCE(MIN(id), 0) FROM notifications
		WHERE id IN (?, ?, ?) AND seen_at IS NOT NULL`, displayed.ID, later.ID, other.ID).Scan(&seenCount, &seenID)
	if err != nil || seenCount != 1 || seenID != displayed.ID {
		t.Fatalf("persisted seen count=%d, first ID=%d, err=%v; want only ID %d", seenCount, seenID, err, displayed.ID)
	}
}
