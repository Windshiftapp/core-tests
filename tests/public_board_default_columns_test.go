package tests

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"windshift/internal/models"
)

func TestPublicBoardUsesDefaultColumnsForSettingsOnlyConfiguration(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Public defaults", "PDEF")
	var itemID int
	for i := range 3 {
		itemID = CreateTestItem(t, server, workspaceID, fmt.Sprintf("Public card %d", i))
	}
	otherWorkspaceID, _ := CreateTestWorkspace(t, server, "Outside public defaults", "OUTDEF")
	CreateTestItem(t, server, otherWorkspaceID, "Outside collection")

	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": "Public defaults", "workspace_id": workspaceID,
		"ql_query":  fmt.Sprintf("workspace_id = %d", workspaceID),
		"is_public": true, "public_slug": "public-defaults",
	})
	defer created.Body.Close()
	AssertStatusCode(t, created, http.StatusCreated)
	var collection struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	DecodeJSON(t, created, &collection)

	type card struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	type column struct {
		Name  string `json:"name"`
		Color string `json:"color"`
		Items []card `json:"items"`
	}
	type board struct {
		Columns     []column            `json:"columns"`
		CardFields  []models.ListColumn `json:"card_fields"`
		TotalItems  int                 `json:"total_items"`
		LoadedItems int                 `json:"loaded_items"`
	}
	readBoard := func(t *testing.T) board {
		t.Helper()
		response := makeRequest(t, http.MethodGet, server.BaseURL+"/api/public/board/public-defaults", "", nil, nil)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusOK)
		var result board
		DecodeJSON(t, response, &result)
		return result
	}

	baseline := readBoard(t)
	wantTitles := map[string]bool{"Public card 0": true, "Public card 1": true, "Public card 2": true}
	gotTitles := make(map[string]bool)
	for _, col := range baseline.Columns {
		for _, item := range col.Items {
			gotTitles[item.Title] = true
		}
	}
	if !reflect.DeepEqual(gotTitles, wantTitles) || baseline.TotalItems != 3 || baseline.LoadedItems != 3 {
		t.Fatalf("default board = %+v, want exactly three public cards", baseline)
	}

	fields := []models.ListColumn{{FieldIdentifier: "title", FieldType: "system", DisplayOrder: 0}}
	for _, explicitEmpty := range []bool{false, true} {
		t.Run(fmt.Sprintf("explicit_empty_columns=%v", explicitEmpty), func(t *testing.T) {
			settings := map[string]any{"card_fields": fields}
			if explicitEmpty {
				settings["columns"] = []any{}
			}
			saved := MakeAuthRequest(t, server, http.MethodPut,
				fmt.Sprintf("/v2/collections/%d/board-configuration", collection.Data.ID), settings)
			defer saved.Body.Close()
			AssertStatusCode(t, saved, http.StatusOK)

			got := readBoard(t)
			want := baseline
			want.CardFields = fields
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("board after saving display settings = %+v, want %+v", got, want)
			}
		})
	}

	t.Run("default columns preserve backlog exclusions", func(t *testing.T) {
		itemResponse := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items/%d", itemID), nil)
		defer itemResponse.Body.Close()
		AssertStatusCode(t, itemResponse, http.StatusOK)
		var item struct {
			Data struct {
				StatusID int `json:"status_id"`
			} `json:"data"`
		}
		DecodeJSON(t, itemResponse, &item)
		if item.Data.StatusID == 0 {
			t.Fatal("created card has no status")
		}
		saved := MakeAuthRequest(t, server, http.MethodPut,
			fmt.Sprintf("/v2/collections/%d/board-configuration", collection.Data.ID), map[string]any{
				"columns": []any{}, "card_fields": fields, "backlog_status_ids": []int{item.Data.StatusID},
			})
		defer saved.Body.Close()
		AssertStatusCode(t, saved, http.StatusOK)

		want := baseline
		want.CardFields = fields
		want.Columns = make([]column, len(baseline.Columns))
		for i, col := range baseline.Columns {
			want.Columns[i] = column{Name: col.Name, Color: col.Color, Items: []card{}}
		}
		if got := readBoard(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("board with backlog exclusions = %+v, want %+v", got, want)
		}
	})
}
