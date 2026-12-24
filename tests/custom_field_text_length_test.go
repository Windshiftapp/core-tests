package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

func TestCustomFieldTextLength(t *testing.T) {
	server, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	world := SeedWorld(t, server)

	t.Run("legacy empty options remain unlimited", func(t *testing.T) {
		id := CreateTestCustomField(t, server, "Legacy notes", "text", `[]`)
		key := strconv.Itoa(id)
		read := MakeBearerRequest(t, server, http.MethodGet, "/rest/api/v2/custom-fields/"+key, nil)
		defer read.Body.Close()
		AssertStatusCode(t, read, http.StatusOK)
		itemID := createItemWithCFV(t, server, world.Alpha.ID, "Legacy field", map[string]any{key: "Still editable"})
		if got := getItemCFV(t, server, itemID)[key]; got != "Still editable" {
			t.Fatalf("stored legacy field = %v, want Still editable", got)
		}
	})

	for _, fieldType := range []string{"text", "textarea"} {
		t.Run(fieldType, func(t *testing.T) {
			id := CreateTestCustomField(t, server, "Limited "+fieldType, fieldType, `{"max_length":2}`)
			key := strconv.Itoa(id)
			path := "/rest/api/v2/custom-fields/" + key
			read := MakeBearerRequest(t, server, http.MethodGet, path, nil)
			defer read.Body.Close()
			AssertStatusCode(t, read, http.StatusOK)
			var field struct {
				Data struct {
					Options map[string]int `json:"options"`
				} `json:"data"`
			}
			DecodeJSON(t, read, &field)
			if field.Data.Options["max_length"] != 2 {
				t.Fatalf("reloaded options = %v, want max_length 2", field.Data.Options)
			}

			itemID := createItemWithCFV(t, server, world.Alpha.ID, "Limited "+fieldType, map[string]any{key: "é😀"})
			update := func(wantStatus int, wantValue string) {
				t.Helper()
				resp := MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/items/%d", itemID), map[string]any{
					"custom_field_values": map[string]any{key: "é😀x"},
				})
				defer resp.Body.Close()
				AssertStatusCode(t, resp, wantStatus)
				if got := getItemCFV(t, server, itemID)[key]; got != wantValue {
					t.Fatalf("stored value = %v, want %q", got, wantValue)
				}
			}
			update(http.StatusBadRequest, "é😀")
			clearLimit := MakeBearerRequest(t, server, http.MethodPatch, path, map[string]any{"options": map[string]any{}})
			defer clearLimit.Body.Close()
			AssertStatusCode(t, clearLimit, http.StatusOK)
			update(http.StatusOK, "é😀x")
		})
	}

	for _, limit := range []any{0, -1, 1.5, "2"} {
		t.Run(fmt.Sprintf("invalid_%v", limit), func(t *testing.T) {
			resp := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2/custom-fields", map[string]any{
				"name": "Invalid " + t.Name(), "field_type": "text", "options": map[string]any{"max_length": limit},
			})
			defer resp.Body.Close()
			AssertStatusCode(t, resp, http.StatusBadRequest)
		})
	}
}
