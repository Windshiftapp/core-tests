//go:build test

package tests

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestRequestTypeAvailableFieldsCreateScreenResolution(t *testing.T) {
	for _, direct := range []bool{true, false} {
		name := "inherited_default"
		if direct {
			name = "direct_item_type_override"
		}
		t.Run(name, func(t *testing.T) {
			server, cleanup := StartIsolatedTestServer(t, GetDBType())
			defer cleanup()
			CreateBearerToken(t, server)

			workspaceID, _ := CreateTestWorkspace(t, server, "Portal screen resolution", shortKey("RTSF"))
			_, channelID := SetupPortalChannel(t, server, workspaceID)
			itemTypeID := RequireItemTypeID(t, GetItemTypes(t, server, GetDefaultConfigurationSet(t, server)), "Task")

			fieldName := "Portal screen text"
			fieldID := createV2CustomField(t, server, fieldName, "text")
			otherFieldID := createV2CustomField(t, server, "Other screen text", "text")
			screenID := createV2ScreenWithFields(t, server, "Portal selected create screen", fieldID)
			otherScreenID := createV2ScreenWithFields(t, server, "Portal other create screen", otherFieldID)

			itemTypeConfig := map[string]interface{}{"item_type_id": itemTypeID}
			defaultScreenID := screenID
			if direct {
				itemTypeConfig["create_screen_id"] = screenID
				defaultScreenID = otherScreenID
			}
			configSetID := createV2ConfigSet(t, server, map[string]interface{}{
				"name":              "Portal screen resolution",
				"workspace_ids":     []int{workspaceID},
				"create_screen_id":  defaultScreenID,
				"item_type_configs": []map[string]interface{}{itemTypeConfig},
			})

			// Verify the stored binding and the normal create-screen resolution
			// without using the fixture that manufactures an item-type override.
			configSet := getV2ConfigurationSet(t, server, configSetID)
			configs, ok := configSet["item_type_configs"].([]interface{})
			if !ok || len(configs) != 1 {
				t.Fatalf("item_type_configs = %#v, want one binding", configSet["item_type_configs"])
			}
			stored := configs[0].(map[string]interface{})
			if direct {
				if got := intField(stored, "create_screen_id"); got != screenID {
					t.Fatalf("stored create screen = %d, want explicit override %d", got, screenID)
				}
			} else if stored["create_screen_id"] != nil {
				t.Fatalf("stored create screen = %#v, want no item-type override", stored["create_screen_id"])
			}

			effectiveResp := MakeBearerRequest(t, server, http.MethodGet,
				fmt.Sprintf("/rest/api/v2/workspaces/%d/effective-config?item_type_id=%d", workspaceID, itemTypeID), nil)
			AssertStatusCode(t, effectiveResp, http.StatusOK)
			var effective struct {
				Screens struct {
					Create int `json:"create"`
				} `json:"screens"`
			}
			DecodeJSON(t, effectiveResp, &effective)
			effectiveResp.Body.Close()
			if effective.Screens.Create != screenID {
				t.Fatalf("effective create screen = %d, want %d", effective.Screens.Create, screenID)
			}

			createResp := MakeAuthRequest(t, server, http.MethodPost,
				fmt.Sprintf("/channels/%d/request-types", channelID), map[string]interface{}{
					"name": "Screen resolution request", "workspace_id": workspaceID,
					"item_type_id": itemTypeID, "is_active": true,
				})
			AssertStatusCode(t, createResp, http.StatusCreated)
			var created map[string]interface{}
			DecodeJSON(t, createResp, &created)
			createResp.Body.Close()
			requestTypeID := ExtractIDFromResponse(t, created)

			t.Run("available_fields", func(t *testing.T) {
				resp := MakeAuthRequest(t, server, http.MethodGet,
					fmt.Sprintf("/request-types/%d/available-fields", requestTypeID), nil)
				defer resp.Body.Close()
				AssertStatusCode(t, resp, http.StatusOK)
				type availableField struct {
					Identifier string `json:"identifier"`
					Name       string `json:"name"`
					Type       string `json:"type"`
					FieldType  string `json:"field_type"`
				}
				var got []availableField
				DecodeJSON(t, resp, &got)
				want := []availableField{
					{Identifier: "title", Name: "Title", Type: "default"},
					{Identifier: "description", Name: "Description", Type: "default"},
					{Identifier: strconv.Itoa(fieldID), Name: fieldName, Type: "custom", FieldType: "text"},
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("available fields = %+v, want %+v", got, want)
				}
			})

			t.Run("save_fields", func(t *testing.T) {
				resp := MakeAuthRequest(t, server, http.MethodPut,
					fmt.Sprintf("/channels/%d/request-types/%d/fields", channelID, requestTypeID), []map[string]interface{}{
						{"field_identifier": "title", "field_type": "default", "display_order": 0, "is_required": true},
						{"field_identifier": strconv.Itoa(fieldID), "field_type": "custom", "display_order": 1},
					})
				defer resp.Body.Close()
				AssertStatusCode(t, resp, http.StatusOK)

				getResp := MakeAuthRequest(t, server, http.MethodGet,
					fmt.Sprintf("/request-types/%d/fields", requestTypeID), nil)
				defer getResp.Body.Close()
				AssertStatusCode(t, getResp, http.StatusOK)
				var fields []struct {
					Identifier string `json:"field_identifier"`
					Type       string `json:"field_type"`
				}
				DecodeJSON(t, getResp, &fields)
				if len(fields) != 2 || fields[0].Identifier != "title" || fields[0].Type != "default" ||
					fields[1].Identifier != strconv.Itoa(fieldID) || fields[1].Type != "custom" {
					t.Fatalf("persisted fields = %+v, want title and custom field %d", fields, fieldID)
				}
			})

			t.Run("reject_other_screen_field", func(t *testing.T) {
				// The title is present so the title-source rule passes and the
				// unavailable-field rule is what rejects the save.
				resp := MakeAuthRequest(t, server, http.MethodPut,
					fmt.Sprintf("/channels/%d/request-types/%d/fields", channelID, requestTypeID), []map[string]interface{}{
						{"field_identifier": "title", "field_type": "default", "display_order": 0, "is_required": true},
						{"field_identifier": strconv.Itoa(otherFieldID), "field_type": "custom", "display_order": 1},
					})
				body := readBody(t, resp)
				if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "is not available on the target create screen") {
					t.Fatalf("other screen field save: status=%d body=%s, want 400 unavailable-field", resp.StatusCode, body)
				}
			})
		})
	}
}

// WI-2346: fields and available-fields share one managed request-type
// resolver, so both conceal an unmanaged type as 404.
func TestRequestTypeFieldReadsConcealUnmanagedTypes(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)

	workspace, _ := CreateTestWorkspace(t, server, "Conceal fields", shortKey("CNF"))
	_, channelID := SetupPortalChannel(t, server, workspace)

	var requestTypeID int
	if err := server.DB().QueryRow(`SELECT id FROM request_types WHERE channel_id = ? LIMIT 1`, channelID).Scan(&requestTypeID); err != nil {
		t.Fatalf("load request type: %v", err)
	}

	_, username, password := CreateTestUserWithCredentials(t, server, "conceal_fields", "conceal-fields@test.com")
	token := CreateBearerTokenForUser(t, server, username, password)

	for _, endpoint := range []string{
		fmt.Sprintf("/request-types/%d/fields", requestTypeID),
		fmt.Sprintf("/request-types/%d/available-fields", requestTypeID),
	} {
		resp := MakeAuthRequestWithToken(t, server, token, http.MethodGet, endpoint, nil)
		if resp.StatusCode != http.StatusNotFound {
			resp.Body.Close()
			t.Fatalf("%s status = %d, want 404", endpoint, resp.StatusCode)
		}
		resp.Body.Close()
	}
}
