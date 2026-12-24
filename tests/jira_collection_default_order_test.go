package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// TestCollectionDefaultSortOrdersPerViewer is the WI-2371 release gate at the
// HTTP contract: two viewers read the same collection ID, each sees only their
// own assigned items, and the persisted multi-key default orders them before
// paging. The read is one row per page so a priority/timestamp tie lands across
// a page boundary, and an unassigned item never appears.
func TestCollectionDefaultSortOrdersPerViewer(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "JQL import order", shortKey("JIO"))
	LockDownWorkspace(t, server, workspaceID)

	priorityIDs := map[string]int{}
	rows, err := server.server.DB().Query(`SELECT id, name FROM priorities`)
	if err != nil {
		t.Fatalf("load priorities: %v", err)
	}
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			t.Fatalf("scan priority: %v", err)
		}
		priorityIDs[name] = id
	}
	rows.Close()
	criticalID, highID, lowID := priorityIDs["Critical"], priorityIDs["High"], priorityIDs["Low"]
	if criticalID == 0 || highID == 0 || lowID == 0 {
		t.Fatalf("default priorities missing: %v", priorityIDs)
	}

	aliceID, aliceName, alicePassword := CreateTestUserWithCredentials(t, server, "jql_order_alice", "jql_order_alice@example.com")
	bobID, bobName, bobPassword := CreateTestUserWithCredentials(t, server, "jql_order_bob", "jql_order_bob@example.com")
	AssignWorkspaceRole(t, server, aliceID, workspaceID, "Viewer")
	AssignWorkspaceRole(t, server, bobID, workspaceID, "Viewer")
	_, aliceBearer := CreateAuthCredentialsForUser(t, server, aliceName, alicePassword)
	_, bobBearer := CreateAuthCredentialsForUser(t, server, bobName, bobPassword)

	base := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	seedItem := func(title string, assigneeID *int, priorityID int, updatedAt time.Time, rank string) int {
		t.Helper()
		id := CreateTestItem(t, server, workspaceID, title)
		if _, err := server.server.DB().ExecWrite(`
			UPDATE items SET assignee_id = ?, priority_id = ?, updated_at = ?, rank = ? WHERE id = ?
		`, assigneeID, priorityID, updatedAt.Format(time.RFC3339Nano), rank, id); err != nil {
			t.Fatalf("seed %s: %v", title, err)
		}
		return id
	}

	// Alice: Critical newest, Critical older, then Low. The two Critical rows
	// tie on priority and are separated by updated_at.
	aliceA := seedItem("alice-crit-new", &aliceID, criticalID, base.Add(2*time.Hour), "a")
	aliceB := seedItem("alice-crit-old", &aliceID, criticalID, base.Add(1*time.Hour), "b")
	aliceC := seedItem("alice-low", &aliceID, lowID, base.Add(3*time.Hour), "a")
	// Bob: two High rows tie on priority and updated_at, so rank decides.
	bobA := seedItem("bob-high-a", &bobID, highID, base.Add(2*time.Hour), "a")
	bobB := seedItem("bob-high-b", &bobID, highID, base.Add(2*time.Hour), "b")
	// An unassigned item must not match either viewer.
	seedItem("unassigned", nil, criticalID, base.Add(4*time.Hour), "a")

	collectionID := createOrderedCollection(t, server, workspaceID)
	setCollectionDefaultSort(t, server, collectionID, []map[string]string{
		{"field": "priority", "direction": "desc"},
		{"field": "updated_at", "direction": "desc"},
		{"field": "rank", "direction": "asc"},
	})

	readKeys := func(token string, total int) []int {
		t.Helper()
		var ids []int
		for page := 1; page <= total; page++ {
			response := MakeBearerRequestWithToken(t, server, token, http.MethodGet,
				fmt.Sprintf("/rest/api/v2/items?collection_id=%d&limit=1&page=%d", collectionID, page), nil)
			defer response.Body.Close()
			AssertStatusCode(t, response, http.StatusOK)
			var document struct {
				Data []struct {
					ID int `json:"id"`
				} `json:"data"`
			}
			DecodeJSON(t, response, &document)
			for _, item := range document.Data {
				ids = append(ids, item.ID)
			}
		}
		return ids
	}

	aliceOrder := readKeys(aliceBearer, 3)
	expectIntSequence(t, aliceOrder, []int{aliceA, aliceB, aliceC})
	bobOrder := readKeys(bobBearer, 2)
	expectIntSequence(t, bobOrder, []int{bobA, bobB})
}

func createOrderedCollection(t *testing.T, server *TestServer, workspaceID int) int {
	t.Helper()
	body := map[string]any{
		"name":         "Imported ordered filter",
		"ql_query":     fmt.Sprintf("workspace_id = %d AND assignee = currentUser()", workspaceID),
		"workspace_id": workspaceID,
	}
	response := MakeAuthRequestWithToken(t, server, server.SessionCookie, http.MethodPost, "/v2/collections", body)
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusCreated)
	var document struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	DecodeJSON(t, response, &document)
	return document.Data.ID
}

func setCollectionDefaultSort(t *testing.T, server *TestServer, collectionID int, terms []map[string]string) {
	t.Helper()
	encoded, err := json.Marshal(terms)
	if err != nil {
		t.Fatalf("encode default sort: %v", err)
	}
	if _, err := server.server.DB().ExecWrite(`UPDATE collections SET default_sort = ? WHERE id = ?`, string(encoded), collectionID); err != nil {
		t.Fatalf("set collection default sort: %v", err)
	}
}

func expectIntSequence(t *testing.T, got, want []int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

// TestBoardConfigurationBootstrapExposesCollectionDefaultSort proves the board
// bootstrap projection carries the saved sort. The board component reads it to
// decide whether a same-column drop may write a manual rank move.
func TestBoardConfigurationBootstrapExposesCollectionDefaultSort(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Bootstrap sort", shortKey("BSS"))

	collectionID := createOrderedCollection(t, server, workspaceID)
	setCollectionDefaultSort(t, server, collectionID, []map[string]string{
		{"field": "priority", "direction": "desc"},
		{"field": "updated_at", "direction": "desc"},
	})

	response := MakeAuthRequestWithToken(t, server, server.SessionCookie, http.MethodGet,
		fmt.Sprintf("/v2/collections/%d/board-configuration/bootstrap", collectionID), nil)
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusOK)

	var document struct {
		Data struct {
			Collection struct {
				ID          int `json:"id"`
				DefaultSort []struct {
					Field     string `json:"field"`
					Direction string `json:"direction"`
				} `json:"default_sort"`
			} `json:"collection"`
		} `json:"data"`
	}
	DecodeJSON(t, response, &document)
	if document.Data.Collection.ID != collectionID {
		t.Fatalf("bootstrap collection id = %d, want %d", document.Data.Collection.ID, collectionID)
	}
	if len(document.Data.Collection.DefaultSort) != 2 ||
		document.Data.Collection.DefaultSort[0].Field != "priority" ||
		document.Data.Collection.DefaultSort[0].Direction != "desc" {
		t.Fatalf("bootstrap default_sort = %+v, want the saved vector", document.Data.Collection.DefaultSort)
	}
}
