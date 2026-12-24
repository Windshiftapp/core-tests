package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func TestLabelCatalogWrites(t *testing.T) {
	t.Parallel()
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	ws, _ := CreateTestWorkspace(t, s, "Label catalog", shortKey("LCT"))
	workspacePath := fmt.Sprintf("/v2/workspaces/%d/labels", ws)
	name := fmt.Sprintf("catalog-%d", ws)
	create := MakeAuthRequest(t, s, http.MethodPost, "/v2/labels", map[string]string{"name": name})
	defer create.Body.Close()
	AssertStatusCode(t, create, http.StatusCreated)
	var label surfaceLabel
	DecodeJSON(t, create, &label)
	if label.ID == 0 || label.Name != name || label.Color != "#3B82F6" {
		t.Fatalf("created label = %+v", label)
	}
	for _, path := range []string{"/v2/labels", workspacePath} {
		t.Run(path, func(t *testing.T) {
			bad := MakeAuthRequest(t, s, http.MethodPost, path, map[string]string{"name": name + "-invalid", "color": "#123456; extra"})
			defer bad.Body.Close()
			AssertStatusCode(t, bad, http.StatusBadRequest)
			for _, input := range []map[string]any{{"color": "#gggggg"}, {"color": nil}, {"name": nil}} {
				resp := MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("%s/%d", path, label.ID), input)
				AssertStatusCode(t, resp, http.StatusBadRequest)
				resp.Body.Close()
			}
		})
	}
	get := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("%s/%d", workspacePath, label.ID), nil)
	defer get.Body.Close()
	AssertStatusCode(t, get, http.StatusOK)
	var persisted surfaceLabel
	DecodeJSON(t, get, &persisted)
	if persisted != label {
		t.Fatalf("rejected writes changed label: got %+v, want %+v", persisted, label)
	}
}

func TestLabelCatalogRequiresSystemAdmin(t *testing.T) {
	t.Parallel()
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	ws, _ := CreateTestWorkspace(t, s, "Label permissions", shortKey("LPR"))
	label := createLabelFx(t, s, ws, fmt.Sprintf("permissions-%d", ws), "#abcdef")
	detail := fmt.Sprintf("/v2/labels/%d", label.ID)
	_, user, password := CreateTestUserWithCredentials(t, s, "label_viewer", "label_viewer@example.test")
	cookie, token := CreateAuthCredentialsForUser(t, s, user, password)
	for _, tc := range []struct {
		method, path string
		input        any
	}{
		{http.MethodGet, "/v2/labels", nil},
		{http.MethodPost, "/v2/labels", map[string]string{"name": "denied"}},
		{http.MethodPatch, detail, map[string]string{"color": "#112233"}},
		{http.MethodDelete, detail, nil},
	} {
		t.Run(tc.method, func(t *testing.T) {
			anon := MakeUnauthenticatedRequest(t, s, tc.method, tc.path, tc.input)
			defer anon.Body.Close()
			AssertStatusCode(t, anon, http.StatusUnauthorized)
			session := MakeAuthRequestWithToken(t, s, cookie, tc.method, tc.path, tc.input)
			defer session.Body.Close()
			AssertStatusCode(t, session, http.StatusForbidden)
			bearer := MakeBearerRequestWithToken(t, s, token, tc.method, "/rest/api"+tc.path, tc.input)
			defer bearer.Body.Close()
			AssertStatusCode(t, bearer, http.StatusForbidden)
		})
	}
}
