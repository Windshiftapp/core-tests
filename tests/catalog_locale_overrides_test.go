package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func TestWorkspaceBootstrapUsesCatalogLocaleOverrides(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	cookie := CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Translated catalogs", "LOCL")

	type label struct {
		ID                 int    `json:"id"`
		Name               string `json:"name"`
		DisplayName        string `json:"display_name"`
		Description        string `json:"description"`
		DisplayDescription string `json:"display_description"`
	}
	bootstrapPath := fmt.Sprintf("/workspaces/%d/bootstrap", workspaceID)
	response := MakeAuthRequestWithToken(t, server, cookie, http.MethodGet, bootstrapPath, nil)
	AssertStatusCode(t, response, http.StatusOK)
	var original map[string][]label
	// Decode just the catalog fields; the remaining fields have other shapes.
	var bootstrap struct {
		Statuses   []label `json:"statuses"`
		Categories []label `json:"status_categories"`
		ItemTypes  []label `json:"item_types"`
		Priorities []label `json:"priorities"`
	}
	DecodeJSON(t, response, &bootstrap)
	response.Body.Close()
	original = map[string][]label{
		"status": bootstrap.Statuses, "status_category": bootstrap.Categories,
		"item_type": bootstrap.ItemTypes, "priority": bootstrap.Priorities,
	}
	for objectType, rows := range original {
		if len(rows) == 0 {
			t.Fatalf("missing %s bootstrap catalog", objectType)
		}
		for _, field := range []string{"name", "description"} {
			path := fmt.Sprintf("/v2/admin/object-translations/%s/%d/%s/de", objectType, rows[0].ID, field)
			write := MakeAuthRequestWithToken(t, server, cookie, http.MethodPut, path,
				map[string]any{"value": "Override " + objectType + " " + field})
			AssertStatusCode(t, write, http.StatusOK)
			write.Body.Close()
		}
	}

	localized := makeSessionRequest(t, http.MethodGet, server.APIBase+bootstrapPath, cookie, nil,
		map[string]string{"Accept-Language": "de-CH"})
	defer localized.Body.Close()
	AssertStatusCode(t, localized, http.StatusOK)
	DecodeJSON(t, localized, &bootstrap)
	for objectType, rows := range map[string][]label{
		"status": bootstrap.Statuses, "status_category": bootstrap.Categories,
		"item_type": bootstrap.ItemTypes, "priority": bootstrap.Priorities,
	} {
		if len(rows) == 0 || rows[0].Name != original[objectType][0].Name ||
			rows[0].Description != original[objectType][0].Description ||
			rows[0].DisplayName != "Override "+objectType+" name" ||
			rows[0].DisplayDescription != "Override "+objectType+" description" {
			t.Errorf("%s catalog = %+v", objectType, rows)
		}
	}
}

func TestV2ConfigurationAndLinkTypeReadsUseLocaleOverrides(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	cookie := CreateBearerToken(t, server)
	for _, tc := range []struct{ path, objectType string }{
		{"configuration-sets", "configuration_set"},
		{"link-types", "link_type"},
	} {
		t.Run(tc.objectType, func(t *testing.T) {
			type label struct {
				ID          int    `json:"id"`
				Name        string `json:"name"`
				DisplayName string `json:"display_name"`
			}
			list := MakeAuthRequestWithToken(t, server, cookie, http.MethodGet, "/v2/"+tc.path, nil)
			AssertStatusCode(t, list, http.StatusOK)
			var rows []label
			DecodeJSON(t, list, &rows)
			list.Body.Close()
			if len(rows) == 0 {
				t.Fatal("expected seeded catalog")
			}
			original := rows[0]
			write := MakeAuthRequestWithToken(t, server, cookie, http.MethodPut,
				fmt.Sprintf("/v2/admin/object-translations/%s/%d/name/de", tc.objectType, original.ID),
				map[string]any{"value": "Eigene Bezeichnung"})
			AssertStatusCode(t, write, http.StatusOK)
			write.Body.Close()

			for _, path := range []string{"/v2/" + tc.path, fmt.Sprintf("/v2/%s/%d", tc.path, original.ID)} {
				response := makeSessionRequest(t, http.MethodGet, server.APIBase+path, cookie, nil,
					map[string]string{"Accept-Language": "de"})
				AssertStatusCode(t, response, http.StatusOK)
				var got label
				if path == "/v2/"+tc.path {
					DecodeJSON(t, response, &rows)
					got = rows[0]
				} else {
					DecodeJSON(t, response, &got)
				}
				response.Body.Close()
				if got.Name != original.Name || got.DisplayName != "Eigene Bezeichnung" {
					t.Errorf("%s = %+v", path, got)
				}
			}
		})
	}
}
