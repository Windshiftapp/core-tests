//go:build test

package v2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestTestPlanPageBoundsRepositoryReads(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	permissions, err := services.NewPermissionService(db, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	reads := &testutils.TestManagementReads{Database: db}
	app := services.NewTestManagementApplicationService(reads, permissions, services.NewPagePermissionService(db, permissions))
	// This white-box fixture exercises the repository's query bounds through its
	// route caller; SQL also creates cross-workspace legacy associations.
	foreign := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Other', 'OTHER')`)
	outsider := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name, password_hash, is_active) VALUES ('plan-outsider@example.test', 'plan-outsider', 'Plan', 'Outsider', 'unused', true)`)
	// Assign Viewer explicitly to close the implicit Everyone fallback.
	if _, err := db.Exec(`INSERT INTO user_workspace_roles (user_id, workspace_id, role_id) SELECT ?, ?, id FROM workspace_roles WHERE builtin_key = ?`, seed.UserID, foreign, models.RoleBuiltinViewer); err != nil {
		t.Fatal(err)
	}
	ids := make([]int, 5)
	for i := range ids {
		ids[i] = testutils.InsertID(t, db, `INSERT INTO test_sets (workspace_id, name, description) VALUES (?, ?, '')`, seed.WorkspaceID, fmt.Sprintf("Plan %d", i))
	}
	caseID := testutils.InsertID(t, db, `INSERT INTO test_cases (workspace_id, title) VALUES (?, 'case')`, seed.WorkspaceID)
	for _, id := range ids {
		if _, err := db.Exec(`INSERT INTO set_test_cases (set_id, test_case_id) VALUES (?, ?)`, id, caseID); err != nil {
			t.Fatal(err)
		}
		for _, ended := range []any{nil, "2026-01-02 03:04:05"} {
			if _, err := db.Exec(`INSERT INTO test_runs (workspace_id, set_id, name, started_at, ended_at) VALUES (?, ?, 'run', '2026-01-01 00:00:00', ?)`, seed.WorkspaceID, id, ended); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Large unrelated-workspace data makes unbounded aggregate plans visible.
	for i := 0; i < 600; i++ {
		id := testutils.InsertID(t, db, `INSERT INTO test_sets (workspace_id, name, description) VALUES (?, 'unrelated', '')`, foreign)
		if _, err := db.Exec(`INSERT INTO set_test_cases (set_id, test_case_id) VALUES (?, ?)`, id, caseID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO test_runs (workspace_id, set_id, name) VALUES (?, ?, 'unrelated')`, foreign, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO test_runs (workspace_id, set_id, name) VALUES (?, ?, 'foreign association')`, foreign, ids[4]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	builder := &routeBuilder{}
	registerTestPlanRoutes(builder, app)
	for _, route := range builder.routes {
		if route.Method != http.MethodGet || route.Path != "/workspaces/{workspace_id}/test-plans" {
			continue
		}
		denied := httptest.NewRequest(http.MethodGet, "/api/v2/workspaces/2/test-plans", nil)
		denied.SetPathValue("workspace_id", fmt.Sprint(foreign))
		denied = denied.WithContext(context.WithValue(denied.Context(), contextkeys.User, &models.User{ID: outsider}))
		deniedResponse := httptest.NewRecorder()
		Adapt(route.handler).ServeHTTP(deniedResponse, denied)
		if deniedResponse.Code != http.StatusNotFound {
			t.Fatalf("foreign workspace response = %d %s", deniedResponse.Code, deniedResponse.Body)
		}
		var denial errorBody
		if err := json.Unmarshal(deniedResponse.Body.Bytes(), &denial); err != nil {
			t.Fatal(err)
		}
		if denial.Error.Code != "not_found" || denial.Error.Message != "Test resource was not found" {
			t.Fatalf("foreign workspace error = %+v", denial)
		}
		for _, tc := range []struct {
			page int
			want []int
		}{{1, []int{ids[4], ids[3]}}, {2, []int{ids[2], ids[1]}}, {3, []int{ids[0]}}, {4, nil}} {
			reads.Reads = nil
			req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v2/workspaces/1/test-plans?page=%d&page_size=2", tc.page), nil)
			req.SetPathValue("workspace_id", fmt.Sprint(seed.WorkspaceID))
			req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: seed.UserID}))
			response := httptest.NewRecorder()
			Adapt(route.handler).ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				t.Fatalf("page response = %d %s", response.Code, response.Body)
			}
			var body struct {
				Data       []models.TestSet `json:"data"`
				Pagination struct {
					Total int `json:"total_items"`
				} `json:"pagination"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Pagination.Total != 5 || len(body.Data) != len(tc.want) {
				t.Fatalf("page %d = %s", tc.page, response.Body)
			}
			for i, set := range body.Data {
				if set.ID != tc.want[i] || set.WorkspaceID != seed.WorkspaceID || set.TestCaseCount != 1 || set.TotalRuns != 2 || set.SuccessfulRuns != 1 || set.FailedRuns != 1 || set.LastRunStatus != "completed" {
					t.Fatalf("page %d row = %+v", tc.page, set)
				}
			}
			var queries, rowsRead int
			for _, read := range reads.Reads {
				if !strings.Contains(read.SQL, "FROM test_sets") {
					continue
				}
				queries++
				n, _ := reads.Measure(t, read)
				rowsRead += n
				if tc.page == 1 {
					reads.Explain(t, read)
				}
			}
			t.Logf("plan page %d: queries=%d returned SQL rows=%d", tc.page, queries, rowsRead)
			if rowsRead > 1+2*len(tc.want) || queries > 3 {
				t.Errorf("unbounded plan page %d: queries=%d rows=%d", tc.page, queries, rowsRead)
			}
		}
		return
	}
	t.Fatal("plan list route missing")
}
