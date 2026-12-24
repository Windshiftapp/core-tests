package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// TestCalendarFeedTokenRejectedAfterDeactivation covers WI-2193: a calendar
// feed token must stop working once its owner is deactivated, and the shared
// deactivation cascade must revoke the token row.
func TestCalendarFeedTokenRejectedAfterDeactivation(t *testing.T) {
	s, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	settings := MakeAuthRequest(t, s, http.MethodPut, "/admin/security-settings", map[string]any{
		"calendar_feed_enabled": true, "plugin_cli_exec_enabled": false, "allow_external_images": false,
		"api_key_creation_policy": "all_users", "api_key_allowed_group_ids": []int{},
		"allow_user_managed_agents": true, "max_agents_per_user": 5, "workspace_managed_agents": true,
	})
	AssertStatusCode(t, settings, http.StatusOK)
	settings.Body.Close()

	owner, username, password := CreateTestUserWithCredentials(t, s, "feedowner", "feedowner@example.test")
	cookie := CreateBearerTokenForUser(t, s, username, password)

	create := MakeAuthRequestWithToken(t, s, cookie, http.MethodPost, "/calendar/feed/token", nil)
	AssertStatusCode(t, create, http.StatusCreated)
	var created struct {
		Token string `json:"token"`
	}
	DecodeJSON(t, create, &created)
	create.Body.Close()
	if created.Token == "" {
		t.Fatal("feed token was not returned")
	}

	// The feed is readable while the owner is active.
	feed := MakeUnauthenticatedRequest(t, s, http.MethodGet, "/calendar/feed/"+created.Token, nil)
	AssertStatusCode(t, feed, http.StatusOK)
	feed.Body.Close()

	deactivate := MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/v2/admin/users/%d", owner), map[string]any{"is_active": false})
	AssertStatusCode(t, deactivate, http.StatusOK)
	deactivate.Body.Close()

	var remaining int
	if err := s.server.DB().QueryRow(`SELECT COUNT(*) FROM calendar_feed_tokens WHERE user_id = ?`, owner).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("calendar feed tokens remaining = %d, want 0 after deactivation", remaining)
	}

	// A legacy token inserted for the now-inactive user must still be rejected
	// by the active-user check in the feed handler.
	if _, err := s.server.DB().Exec(`INSERT INTO calendar_feed_tokens (user_id, token, is_active) VALUES (?, ?, true)`, owner, "cft_legacy_inactive"); err != nil {
		t.Fatalf("insert legacy token: %v", err)
	}
	feed = MakeUnauthenticatedRequest(t, s, http.MethodGet, "/calendar/feed/cft_legacy_inactive", nil)
	AssertStatusCode(t, feed, http.StatusUnauthorized)
	feed.Body.Close()
}
