package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"windshift/internal/logger"
	"windshift/internal/restapi"
)

func lifecycleAPIError(t *testing.T, response *http.Response, status int, code, message string) {
	t.Helper()
	defer response.Body.Close()
	AssertStatusCode(t, response, status)
	var result struct {
		Error struct{ Code, Message string }
	}
	DecodeJSON(t, response, &result)
	if result.Error.Code != code || result.Error.Message != message {
		t.Fatalf("error = %+v, want %s / %s", result.Error, code, message)
	}
}

func lifecycleAPIToken(t *testing.T, s *TestServer, cookie string, userID *int) string {
	t.Helper()
	input := map[string]any{"name": "lifecycle", "permissions": []string{"users:read"}}
	if userID != nil {
		input["user_id"] = *userID
	}
	response := MakeAuthRequestWithToken(t, s, cookie, http.MethodPost, "/api-tokens", input)
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusOK)
	var result struct{ Token string }
	DecodeJSON(t, response, &result)
	if result.Token == "" {
		t.Fatal("API did not return a token")
	}
	return result.Token
}

func TestV2AdminUserLifecycleDeactivationRevokesWarmCredentials(t *testing.T) {
	testAdminUserLifecycleDeactivationRevokesWarmCredentials(t, false)
}

func TestV1AdminUserLifecycleDeactivationRevokesWarmCredentials(t *testing.T) {
	testAdminUserLifecycleDeactivationRevokesWarmCredentials(t, true)
}

func testAdminUserLifecycleDeactivationRevokesWarmCredentials(t *testing.T, v1 bool) {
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
	owner, username, password := CreateTestUserWithCredentials(t, s, "lifecycleowner", "lifecycleowner@example.test")
	cookie := CreateBearerTokenForUser(t, s, username, password)
	other, otherName, otherPassword := CreateTestUserWithCredentials(t, s, "lifecycleother", "lifecycleother@example.test")
	otherCookie := CreateBearerTokenForUser(t, s, otherName, otherPassword)
	created := MakeAuthRequestWithToken(t, s, cookie, http.MethodPost, "/me/agents", map[string]any{
		"username": "lifecycleagent", "first_name": "Lifecycle", "last_name": "Agent", "email": "lifecycleagent@example.test",
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var agent struct{ ID int }
	DecodeJSON(t, created, &agent)
	created.Body.Close()
	ownerToken := lifecycleAPIToken(t, s, cookie, nil)
	agentToken := lifecycleAPIToken(t, s, cookie, &agent.ID)
	var revokedTokens int
	if err := s.server.DB().QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE user_id IN (?, ?)`, owner, agent.ID).Scan(&revokedTokens); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{ownerToken, agentToken} {
		response := MakeBearerRequestWithToken(t, s, token, http.MethodGet, "/rest/api/v2/users/me", nil)
		AssertStatusCode(t, response, http.StatusOK)
		response.Body.Close()
	}
	response := MakeAuthRequestWithToken(t, s, cookie, http.MethodGet, "/v2/users/me", nil)
	AssertStatusCode(t, response, http.StatusOK)
	response.Body.Close()

	path := fmt.Sprintf("/v2/admin/users/%d", owner)
	update := func(input map[string]any) *http.Response {
		if v1 {
			return MakeBearerRequest(t, s, http.MethodPut, fmt.Sprintf("/rest/api/v1/admin/users/%d", owner), input)
		}
		return MakeAuthRequest(t, s, http.MethodPatch, path, input)
	}
	response = update(map[string]any{"first_name": "Retained profile", "is_active": false})
	AssertStatusCode(t, response, http.StatusOK)
	var updated struct {
		IsActive  bool   `json:"is_active"`
		FirstName string `json:"first_name"`
	}
	DecodeJSON(t, response, &updated)
	response.Body.Close()
	if updated.IsActive || updated.FirstName != "Retained profile" {
		t.Fatalf("updated user = %+v", updated)
	}
	for action, want := range map[string]int{logger.ActionUserDeactivate: 1, logger.ActionAgentDeactivate: 1, logger.ActionAPITokenAutoRevoke: revokedTokens} {
		var count int
		if err := s.server.DB().QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action_type = ?`, action).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Errorf("%s audit rows = %d, want %d", action, count, want)
		}
	}
	for _, token := range []string{ownerToken, agentToken} {
		lifecycleAPIError(t, MakeBearerRequestWithToken(t, s, token, http.MethodGet, "/rest/api/v2/users/me", nil),
			http.StatusUnauthorized, "invalid_token", "Bearer token is invalid")
	}
	lifecycleAPIError(t, MakeAuthRequestWithToken(t, s, cookie, http.MethodGet, "/v2/users/me", nil),
		http.StatusUnauthorized, "authentication_required", "Authentication is required")
	for _, id := range []int{owner, agent.ID} {
		response := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/v2/admin/api-tokens?user_id=%d", id), nil)
		AssertStatusCode(t, response, http.StatusOK)
		var tokens []map[string]any
		DecodeJSON(t, response, &tokens)
		response.Body.Close()
		if len(tokens) != 0 {
			t.Fatalf("user %d still has tokens: %+v", id, tokens)
		}
	}
	response = MakeAuthRequestWithToken(t, s, otherCookie, http.MethodGet, "/v2/users/me", nil)
	AssertStatusCode(t, response, http.StatusOK)
	var untouched struct {
		ID       int
		IsActive bool `json:"is_active"`
	}
	DecodeJSON(t, response, &untouched)
	response.Body.Close()
	if untouched.ID != other || !untouched.IsActive {
		t.Fatalf("unrelated user changed: %+v", untouched)
	}

	response = update(map[string]any{"is_active": true})
	AssertStatusCode(t, response, http.StatusOK)
	response.Body.Close()
	for _, token := range []string{ownerToken, agentToken} {
		lifecycleAPIError(t, MakeBearerRequestWithToken(t, s, token, http.MethodGet, "/rest/api/v2/users/me", nil),
			http.StatusUnauthorized, "invalid_token", "Bearer token is invalid")
	}
	response = MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/v2/admin/users/%d", agent.ID), nil)
	AssertStatusCode(t, response, http.StatusOK)
	DecodeJSON(t, response, &untouched)
	response.Body.Close()
	if untouched.IsActive {
		t.Fatal("reactivating the owner resurrected their agent")
	}
}

func TestV2AdminUserLifecycleDenialsDoNotMutateProfile(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	id, username, password := CreateTestUserWithCredentials(t, s, "lifecycledenied", "lifecycledenied@example.test")
	cookie := CreateBearerTokenForUser(t, s, username, password)
	path := fmt.Sprintf("/v2/admin/users/%d", id)
	lifecycleAPIError(t, MakeAuthRequestWithToken(t, s, cookie, http.MethodPatch, path, map[string]any{"is_active": false, "first_name": "Forbidden"}),
		http.StatusForbidden, "insufficient_permission", "System administrator permission is required")
	current := MakeAuthRequest(t, s, http.MethodGet, "/v2/users/me", nil)
	var admin struct{ ID int }
	DecodeJSON(t, current, &admin)
	current.Body.Close()
	lifecycleAPIError(t, MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/v2/admin/users/%d", admin.ID), map[string]any{"is_active": false}),
		http.StatusConflict, "conflict", "You cannot deactivate your own account")
	deleted := MakeAuthRequest(t, s, http.MethodDelete, fmt.Sprintf("/users/%d", id), nil)
	AssertStatusCode(t, deleted, http.StatusNoContent)
	deleted.Body.Close()
	lifecycleAPIError(t, MakeAuthRequest(t, s, http.MethodPatch, path, map[string]any{"is_active": true, "first_name": "Resurrected"}),
		http.StatusConflict, "conflict", "User has been offboarded and cannot be reactivated")
	read := MakeAuthRequest(t, s, http.MethodGet, path, nil)
	AssertStatusCode(t, read, http.StatusOK)
	var retired struct {
		IsActive  bool   `json:"is_active"`
		FirstName string `json:"first_name"`
	}
	DecodeJSON(t, read, &retired)
	read.Body.Close()
	if retired.IsActive || retired.FirstName == "Resurrected" {
		t.Fatalf("retired profile changed: %+v", retired)
	}

	scimToken := CreateSCIMToken(t, s, "lifecycle-scim")
	scimID := createSCIMUser(t, s, scimToken, "lifecycle-scim@example.test")
	managedID, err := strconv.Atoi(scimID)
	if err != nil {
		t.Fatal(err)
	}
	lifecycleAPIError(t, MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/v2/admin/users/%d", managedID), map[string]any{"is_active": false, "first_name": "Forbidden"}),
		http.StatusForbidden, "insufficient_permission", "user is managed externally")
	read = MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/v2/admin/users/%d", managedID), nil)
	AssertStatusCode(t, read, http.StatusOK)
	DecodeJSON(t, read, &retired)
	read.Body.Close()
	if !retired.IsActive || retired.FirstName == "Forbidden" {
		t.Fatalf("SCIM denial mutated profile: %+v", retired)
	}
}

func TestV1AdminUserLifecycleOffboardedReactivationConflict(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	current := MakeAuthRequest(t, s, http.MethodGet, "/v2/users/me", nil)
	var admin struct{ ID int }
	DecodeJSON(t, current, &admin)
	current.Body.Close()
	self := MakeBearerRequest(t, s, http.MethodPut, fmt.Sprintf("/rest/api/v1/admin/users/%d", admin.ID), map[string]any{"is_active": false})
	AssertStatusCode(t, self, http.StatusConflict)
	var selfError restapi.ErrorResponse
	DecodeJSON(t, self, &selfError)
	self.Body.Close()
	if selfError.Code != restapi.ErrCodeConflict || selfError.Error != "You cannot deactivate your own account" {
		t.Fatalf("unexpected v1 self-deactivation error: %+v", selfError)
	}
	id, _, _ := CreateTestUserWithCredentials(t, s, "v1retired", "v1retired@example.test")
	deleted := MakeAuthRequest(t, s, http.MethodDelete, fmt.Sprintf("/users/%d", id), nil)
	AssertStatusCode(t, deleted, http.StatusNoContent)
	deleted.Body.Close()
	response := MakeBearerRequest(t, s, http.MethodPut, fmt.Sprintf("/rest/api/v1/admin/users/%d", id), map[string]any{
		"is_active": true, "first_name": "Resurrected",
	})
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusConflict)
	var result restapi.ErrorResponse
	DecodeJSON(t, response, &result)
	if result.Code != restapi.ErrCodeConflict || result.Error != "User has been offboarded and cannot be reactivated" {
		t.Fatalf("unexpected v1 error: %+v", result)
	}
	read := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/v2/admin/users/%d", id), nil)
	defer read.Body.Close()
	AssertStatusCode(t, read, http.StatusOK)
	var user struct {
		IsActive  bool   `json:"is_active"`
		FirstName string `json:"first_name"`
	}
	DecodeJSON(t, read, &user)
	if user.IsActive || user.FirstName == "Resurrected" {
		t.Fatalf("v1 denied patch changed profile: %+v", user)
	}
}
