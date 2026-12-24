package tests

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

// createMoneyTestItem creates an item carrying custom-field values through the
// session API and returns the raw response.
func createMoneyTestItem(t *testing.T, server *TestServer, workspaceID int, title string, cfv map[string]interface{}) *http.Response {
	t.Helper()
	configSetID := GetDefaultConfigurationSet(t, server)
	itemTypes := GetItemTypes(t, server, configSetID)
	return MakeAuthRequest(t, server, http.MethodPost, "/items", map[string]interface{}{
		"title":               title,
		"workspace_id":        workspaceID,
		"item_type_id":        itemTypes["Task"],
		"custom_field_values": cfv,
	})
}

// TestMoneyCustomFieldRoundTrip covers WI-2271: a money value carries its own
// currency, a pinned field fills an omitted currency, and the definition's
// pinned code is normalized.
func TestMoneyCustomFieldRoundTrip(t *testing.T) {
	server, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	w := SeedWorld(t, server)

	// Lowercase options prove the definition stores a normalized code.
	fieldID := CreateTestCustomField(t, server, "Retainer "+ts(), "money", `{"currency":"chf"}`)
	key := strconv.Itoa(fieldID)

	create := createMoneyTestItem(t, server, w.Alpha.ID, "money round trip "+ts(), map[string]interface{}{
		key: map[string]interface{}{"amount": 42.5},
	})
	defer create.Body.Close()
	AssertStatusCode(t, create, http.StatusCreated)
	var created map[string]interface{}
	DecodeJSON(t, create, &created)
	itemID := ExtractIDFromResponse(t, created)

	stored := getItemCFV(t, server, itemID)
	money, ok := stored[key].(map[string]interface{})
	if !ok {
		t.Fatalf("custom_field_values[%s] = %#v, want a money object", key, stored[key])
	}
	if amount, _ := money["amount"].(float64); amount != 42.5 {
		t.Fatalf("amount = %v, want 42.5", money["amount"])
	}
	if money["currency"] != "CHF" {
		t.Fatalf("currency = %v, want CHF (from the pinned field option)", money["currency"])
	}
}

// TestMoneyCustomFieldRejectsInvalidValues covers the write-time denial
// contract for money values.
func TestMoneyCustomFieldRejectsInvalidValues(t *testing.T) {
	server, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	w := SeedWorld(t, server)

	fieldID := CreateTestCustomField(t, server, "Budget "+ts(), "money", `{"currency":"CHF"}`)
	key := strconv.Itoa(fieldID)

	cases := []struct {
		name  string
		value interface{}
	}{
		{name: "pinned mismatch", value: map[string]interface{}{"amount": 1, "currency": "EUR"}},
		{name: "unknown currency", value: map[string]interface{}{"amount": 1, "currency": "XYZ"}},
		{name: "bare number", value: 5},
		{name: "non-numeric amount", value: map[string]interface{}{"amount": "abc", "currency": "CHF"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := createMoneyTestItem(t, server, w.Alpha.ID, fmt.Sprintf("money reject %s %s", tc.name, ts()), map[string]interface{}{
				key: tc.value,
			})
			defer resp.Body.Close()
			AssertStatusCode(t, resp, http.StatusBadRequest)
		})
	}
}
