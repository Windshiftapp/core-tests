package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCustomerBoardPolicyProtectsEveryReadSurfaceWithoutBackendBypass(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Customer board", shortKey("CBA"))
	create := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": "Customer board", "ql_query": fmt.Sprintf("workspace_id = %d", workspace), "workspace_id": workspace, "is_public": true, "public_slug": "customer-board",
	})
	AssertStatusCode(t, create, http.StatusCreated)
	var collection struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	DecodeJSON(t, create, &collection)
	create.Body.Close()
	policyURL := fmt.Sprintf("/api/v2/customer-access/board/%d/policy", collection.Data.ID)
	for _, tc := range []struct {
		mode string
		want int
	}{{"public", http.StatusOK}, {"organisations", http.StatusUnauthorized}, {"public", http.StatusOK}} {
		policy := makeSessionRequest(t, http.MethodPut, server.BaseURL+policyURL, server.SessionCookie, map[string]any{"mode": tc.mode, "organisation_ids": []int{}}, nil)
		AssertStatusCode(t, policy, http.StatusOK)
		var saved struct {
			Mode string `json:"mode"`
			IDs  []int  `json:"organisation_ids"`
		}
		DecodeJSON(t, policy, &saved)
		policy.Body.Close()
		if saved.Mode != tc.mode || len(saved.IDs) != 0 {
			t.Fatalf("saved policy=%+v", saved)
		}
		read := makeSessionRequest(t, http.MethodGet, server.BaseURL+policyURL, server.SessionCookie, nil, nil)
		AssertStatusCode(t, read, http.StatusOK)
		var loaded struct {
			Mode string `json:"mode"`
		}
		DecodeJSON(t, read, &loaded)
		read.Body.Close()
		if loaded.Mode != tc.mode {
			t.Fatalf("persisted mode=%q want=%q", loaded.Mode, tc.mode)
		}
		for _, actor := range []struct {
			name, cookie string
			want         int
		}{
			{"anonymous", "", tc.want},
			// Staff read restricted boards through the internal collection and
			// workspace authorization.
			{"staff", server.SessionCookie, http.StatusOK},
		} {
			response := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/customer-board", actor.cookie, nil, nil)
			AssertStatusCode(t, response, actor.want)
			if response.Header.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("cache=%q", response.Header.Get("Cache-Control"))
			}
			response.Body.Close()
		}
		if tc.mode != "organisations" {
			continue
		}
		for _, suffix := range []string{"/items/1", "/attachments/1/download"} {
			response := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/customer-board"+suffix, "", nil, nil)
			AssertStatusCode(t, response, http.StatusUnauthorized)
			var denial struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}
			DecodeJSON(t, response, &denial)
			response.Body.Close()
			if denial.Code != "CUSTOMER_LOGIN_REQUIRED" || denial.Error != "Customer sign-in is required" {
				t.Fatalf("denial=%+v", denial)
			}
		}
		status := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/v2/customer-access/board/customer-board/status", server.SessionCookie, nil, nil)
		AssertStatusCode(t, status, http.StatusOK)
		var shell struct {
			Restricted, Authenticated, Allowed bool
			Providers                          []any `json:"providers"`
		}
		DecodeJSON(t, status, &shell)
		status.Body.Close()
		if !shell.Restricted || shell.Authenticated || shell.Allowed || len(shell.Providers) != 0 {
			t.Fatalf("restricted status=%+v", shell)
		}
	}
	denied := makeRequest(t, http.MethodPut, server.BaseURL+policyURL, "", map[string]any{"mode": "public"}, nil)
	AssertStatusCode(t, denied, http.StatusUnauthorized)
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	DecodeJSON(t, denied, &failure)
	denied.Body.Close()
	if failure.Error.Code != "authentication_required" || failure.RequestID == "" {
		t.Fatalf("v2 denial=%+v", failure)
	}
}
