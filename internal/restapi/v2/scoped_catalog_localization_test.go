//go:build test

package v2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
)

type localizedScopedCatalog struct{ catalogFixture }

func (localizedScopedCatalog) ListWorkspaceItemTypes(int, int) ([]services.ItemTypeResult, error) {
	return []services.ItemTypeResult{{ID: 8, Name: "Request", Description: "Request description"}}, nil
}

func (localizedScopedCatalog) ListWorkspacePriorities(int, int) ([]services.PriorityResult, error) {
	return []services.PriorityResult{{ID: 9, Name: "Urgent", Description: "Urgent description"}}, nil
}

func (localizedScopedCatalog) ListWorkspaceWorkflows(int, int) ([]services.WorkflowResult, error) {
	return []services.WorkflowResult{{ID: 10, Name: "Support", Description: "Support description"}}, nil
}

func (localizedScopedCatalog) GetEffectiveConfig(int, int, *int) (*services.EffectiveConfigResult, error) {
	return &services.EffectiveConfigResult{
		Priorities: []models.PriorityDisplay{{ID: 9, Name: "Urgent"}},
		EditScreen: &models.Screen{ID: 10, Name: "Edit screen"},
		ViewScreen: &models.Screen{ID: 11, Name: "View screen"},
	}, nil
}

func (localizedScopedCatalog) LocalizeResponse(_ context.Context, locale, objectType string, value any) error {
	if locale != "de" {
		return fmt.Errorf("locale = %q, want de", locale)
	}
	root := reflect.ValueOf(value).Elem()
	rows := []reflect.Value{root}
	if root.Kind() == reflect.Slice {
		rows = make([]reflect.Value, root.Len())
		for i := 0; i < root.Len(); i++ {
			rows[i] = root.Index(i)
		}
	}
	for _, row := range rows {
		row.FieldByName("DisplayName").SetString("Localized " + objectType)
		if description := row.FieldByName("DisplayDescription"); description.IsValid() {
			description.SetString("Localized description " + objectType)
		}
	}
	return nil
}

func TestEffectiveConfigurationUsesLocaleOverrides(t *testing.T) {
	mux, _ := newTestMuxWithCatalog(t, true, localizedScopedCatalog{})
	request := httptest.NewRequest(http.MethodGet, "/api/v2/workspaces/7/effective-config", nil)
	request.Header.Set("X-Test-Session", "valid")
	request.Header.Set("Accept-Language", "de")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body)
	}
	var body struct {
		Data effectiveConfigDTO `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Priorities) != 1 || body.Data.Priorities[0].Name != "Urgent" ||
		body.Data.Priorities[0].DisplayName != "Localized priority" ||
		body.Data.EditScreen.DisplayName != "Localized screen" || body.Data.ViewScreen.DisplayName != "Localized screen" {
		t.Fatalf("localized configuration = %+v", body.Data)
	}
}

func TestItemDetailCatalogsUseLocaleOverrides(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v2/items/1/detail-summary", nil)
	request.Header.Set("Accept-Language", "de")
	result, err := localizeItemDetail(request, localizedScopedCatalog{}, services.ItemDetailSummary{
		Priorities:            []models.PriorityDisplay{{ID: 9, Name: "Urgent"}},
		LinkTypes:             []models.LinkType{{ID: 10, Name: "Related"}},
		CurrentHierarchyLevel: &models.HierarchyLevel{ID: 11, Name: "Task"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Priorities[0].DisplayName != "Localized priority" || result.Priorities[0].Name != "Urgent" ||
		result.LinkTypes[0].DisplayName != "Localized link_type" || result.LinkTypes[0].Name != "Related" ||
		result.CurrentHierarchyLevel.DisplayName != "Localized hierarchy_level" {
		t.Fatalf("localized detail = %+v", result)
	}
}

func TestWorkspaceCatalogsUseRequestLocaleOverrides(t *testing.T) {
	for _, mount := range []string{"/api/v2", "/rest/api/v2"} {
		for _, tc := range []struct{ path, objectType, canonical string }{
			{"statuses?item_type_id=9", "status", "Open"},
			{"item-types", "item_type", "Request"},
			{"priorities", "priority", "Urgent"},
			{"workflows", "workflow", "Support"},
		} {
			t.Run(mount+"/"+tc.path, func(t *testing.T) {
				mux, _ := newTestMuxWithCatalog(t, true, localizedScopedCatalog{})
				request := httptest.NewRequest(http.MethodGet, mount+"/workspaces/7/"+tc.path, nil)
				if mount == "/api/v2" {
					request.Header.Set("X-Test-Session", "valid")
				} else {
					request.Header.Set("Authorization", "Bearer crw_valid")
				}
				request.Header.Set("Accept-Language", "de")
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, request)
				if response.Code != http.StatusOK {
					t.Fatalf("status = %d: %s", response.Code, response.Body)
				}
				var body struct {
					Data []map[string]any `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if len(body.Data) != 1 || body.Data[0]["name"] != tc.canonical ||
					body.Data[0]["display_name"] != "Localized "+tc.objectType ||
					body.Data[0]["display_description"] != "Localized description "+tc.objectType {
					t.Fatalf("localized catalog = %#v", body.Data)
				}
			})
		}
	}
}
