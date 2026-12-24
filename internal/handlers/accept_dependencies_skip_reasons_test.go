//go:build test

package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

type acceptDependenciesFixture struct {
	db         database.Database
	seed       testutils.TestDataSet
	perm       *services.PermissionService
	handler    *AIHandler
	linkTypeID int
}

func newAcceptDependenciesFixture(t *testing.T) *acceptDependenciesFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	config := services.DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	perm, err := services.NewPermissionService(db, config)
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = perm.Close() })

	linkTypeID := testutils.InsertID(t, db,
		`INSERT INTO link_types (name, forward_label, reverse_label) VALUES (?, ?, ?)`,
		"dependency skip reasons", "depends on", "blocks")

	return &acceptDependenciesFixture{
		db:         db,
		seed:       seed,
		perm:       perm,
		handler:    &AIHandler{db: db, permService: perm},
		linkTypeID: linkTypeID,
	}
}

func (f *acceptDependenciesFixture) createItem(t *testing.T, number int) int {
	t.Helper()
	id, err := services.CreateItem(f.db, services.ItemCreationParams{
		WorkspaceID: f.seed.WorkspaceID, PinnedItemNumber: &number,
		Title:    fmt.Sprintf("dependency item %d", number),
		StatusID: &f.seed.StatusID, PriorityID: &f.seed.PriorityID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return int(id)
}

func (f *acceptDependenciesFixture) accept(t *testing.T, userID int, suggestions []map[string]any) AcceptDependenciesResponse {
	t.Helper()
	body, err := json.Marshal(AcceptDependenciesRequest{
		Suggestions: func() []AcceptSuggestion {
			out := make([]AcceptSuggestion, 0, len(suggestions))
			for _, suggestion := range suggestions {
				out = append(out, AcceptSuggestion{
					SourceItemID: int(suggestion["source_item_id"].(int)),
					TargetItemID: int(suggestion["target_item_id"].(int)),
					LinkTypeID:   int(suggestion["link_type_id"].(int)),
				})
			}
			return out
		}(),
	})
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/ai/iterations/1/accept-dependencies", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "1")
	req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: userID}))
	recorder := httptest.NewRecorder()
	f.handler.AcceptDependencies(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response AcceptDependenciesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, recorder.Body.String())
	}
	return response
}

func TestAcceptDependenciesReportsUnavailableSkips(t *testing.T) {
	f := newAcceptDependenciesFixture(t)

	viewerID := testutils.InsertID(t, f.db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('dep-viewer@example.test', 'dep-viewer', 'Dependency', 'Viewer', true)
	`)
	var viewerRoleID int
	if err := f.db.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Viewer'`).Scan(&viewerRoleID); err != nil {
		t.Fatalf("load Viewer role: %v", err)
	}
	if _, err := f.db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, viewerID, f.seed.WorkspaceID, viewerRoleID); err != nil {
		t.Fatalf("assign Viewer role: %v", err)
	}

	sourceID := f.createItem(t, 101)
	targetID := f.createItem(t, 102)
	response := f.accept(t, viewerID, []map[string]any{{
		"source_item_id": sourceID,
		"target_item_id": targetID,
		"link_type_id":   f.linkTypeID,
	}})

	if response.Created != 0 || response.Skipped != 1 || response.Unavailable != 1 ||
		response.Duplicate != 0 || response.Failed != 0 {
		t.Fatalf("response = %+v, want one unavailable skip", response)
	}
}

func TestAcceptDependenciesSeparatesDuplicateAndUnavailableSkips(t *testing.T) {
	f := newAcceptDependenciesFixture(t)
	grantSystemAdminForBatchTest(t, f.db, f.seed.UserID)

	sourceID := f.createItem(t, 201)
	targetID := f.createItem(t, 202)
	suggestion := map[string]any{
		"source_item_id": sourceID,
		"target_item_id": targetID,
		"link_type_id":   f.linkTypeID,
	}
	first := f.accept(t, f.seed.UserID, []map[string]any{suggestion})
	if first.Created != 1 || first.Skipped != 0 {
		t.Fatalf("first accept = %+v, want one created link", first)
	}

	second := f.accept(t, f.seed.UserID, []map[string]any{
		suggestion,
		{"source_item_id": sourceID, "target_item_id": 999999, "link_type_id": f.linkTypeID},
	})
	if second.Created != 0 || second.Skipped != 2 || second.Duplicate != 1 ||
		second.Unavailable != 1 || second.Failed != 0 {
		t.Fatalf("second accept = %+v, want one duplicate and one unavailable skip", second)
	}
}

func TestAcceptDependenciesMissingAndInaccessibleTargetsAreIndistinguishable(t *testing.T) {
	f := newAcceptDependenciesFixture(t)

	otherUserID := testutils.InsertID(t, f.db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('dep-other@example.test', 'dep-other', 'Other', 'Owner', true)
	`)
	created, err := services.NewWorkspaceService(f.db).Create(t.Context(), services.CreateWorkspaceParams{
		Name:      "Dependency Private Workspace",
		Key:       "DPW",
		CreatorID: otherUserID,
	})
	if err != nil {
		t.Fatalf("create restricted workspace: %v", err)
	}
	restrictedWorkspaceID := created.Workspace.ID
	var viewerRoleID int
	if err := f.db.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Viewer'`).Scan(&viewerRoleID); err != nil {
		t.Fatalf("load Viewer role: %v", err)
	}
	if _, err := f.db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, otherUserID, restrictedWorkspaceID, viewerRoleID); err != nil {
		t.Fatalf("restrict workspace: %v", err)
	}

	targetCreator := otherUserID
	targetID64, err := services.CreateItem(f.db, services.ItemCreationParams{
		WorkspaceID:      restrictedWorkspaceID,
		Title:            "Private dependency target",
		CreatorID:        &targetCreator,
		ValidatingUserID: otherUserID,
		PermService:      f.perm,
	})
	if err != nil {
		t.Fatalf("create private target item: %v", err)
	}
	sourceID := f.createItem(t, 301)
	visibleTargetID := f.createItem(t, 302)
	userID := testutils.InsertID(t, f.db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('dep-editor@example.test', 'dep-editor', 'Dependency', 'Editor', true)
	`)
	var editorRoleID int
	if err := f.db.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Editor'`).Scan(&editorRoleID); err != nil {
		t.Fatalf("load Editor role: %v", err)
	}
	if _, err := f.db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, userID, f.seed.WorkspaceID, editorRoleID); err != nil {
		t.Fatalf("assign Editor role: %v", err)
	}

	baseline := f.accept(t, userID, []map[string]any{{
		"source_item_id": sourceID,
		"target_item_id": visibleTargetID,
		"link_type_id":   f.linkTypeID,
	}})
	if baseline.Created != 1 || baseline.Skipped != 0 {
		t.Fatalf("visible target baseline = %+v, want one created link", baseline)
	}

	missingResponse := f.accept(t, userID, []map[string]any{{
		"source_item_id": sourceID,
		"target_item_id": 999999,
		"link_type_id":   f.linkTypeID,
	}})
	inaccessibleResponse := f.accept(t, userID, []map[string]any{{
		"source_item_id": sourceID,
		"target_item_id": int(targetID64),
		"link_type_id":   f.linkTypeID,
	}})
	if missingResponse != inaccessibleResponse {
		t.Fatalf("missing response %+v differs from inaccessible target response %+v", missingResponse, inaccessibleResponse)
	}
	if missingResponse.Unavailable != 1 || missingResponse.Skipped != 1 {
		t.Fatalf("response = %+v, want one unavailable skip", missingResponse)
	}
}
