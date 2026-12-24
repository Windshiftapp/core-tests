//go:build test

package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestGetScheduleDeniesRosterAccessToUnrelatedUser(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	setup := newServiceSetup(t, tdb)
	memberID := setup.CreateUser("schedule-member@example.test", "schedule-member", "Schedule", "Member")
	outsiderID := setup.CreateUser("schedule-outsider@example.test", "schedule-outsider", "Schedule", "Outsider")
	teamID := testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO teams (name, description, created_by) VALUES (?, '', ?)`, "Private Roster", memberID)
	if _, err := tdb.ExecWrite(`INSERT INTO team_members (team_id, user_id, role) VALUES (?, ?, 'member')`, teamID, memberID); err != nil {
		t.Fatalf("add team member: %v", err)
	}
	scheduleID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO on_call_schedules (team_id, name, description, timezone, created_by)
		VALUES (?, 'Private Schedule', '', 'UTC', ?)
	`, teamID, memberID)
	layerID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO on_call_schedule_layers
			(schedule_id, name, priority, rotation_type, rotation_interval_days, handoff_time, start_date)
		VALUES (?, 'Primary', 1, 'daily', 1, '00:00', '2026-01-01')
	`, scheduleID)
	if _, err := tdb.ExecWrite(`INSERT INTO on_call_schedule_layer_members (layer_id, user_id, position) VALUES (?, ?, 1)`, layerID, memberID); err != nil {
		t.Fatalf("add schedule member: %v", err)
	}

	handler, permissionService := newOnCallAuthorizationHandler(t, tdb)
	t.Cleanup(func() { _ = permissionService.Close() })
	requestFor := func(userID int) *http.Request {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/on-call/schedules/%d", scheduleID), nil)
		req.SetPathValue("id", fmt.Sprintf("%d", scheduleID))
		return testutils.WithAuthContext(req, testutils.TestUserWithID(userID))
	}

	memberRecorder := testutils.ExecuteRequest(t, handler.GetSchedule, requestFor(memberID))
	memberRecorder.AssertStatusCode(http.StatusOK)
	if !strings.Contains(memberRecorder.Body.String(), "schedule-member@example.test") {
		t.Fatalf("authorized schedule response omitted roster member: %s", memberRecorder.Body.String())
	}

	outsiderRecorder := testutils.ExecuteRequest(t, handler.GetSchedule, requestFor(outsiderID))
	outsiderRecorder.AssertStatusCode(http.StatusForbidden)
	if strings.Contains(outsiderRecorder.Body.String(), "schedule-member@example.test") {
		t.Fatalf("forbidden response leaked roster member: %s", outsiderRecorder.Body.String())
	}
}

func TestListIncidentsFiltersUnauthorizedTeamsAndItemWorkspaces(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	setup := newServiceSetup(t, tdb)
	viewerID := setup.CreateUser("incident-viewer@example.test", "incident-viewer", "Incident", "Viewer")
	otherID := setup.CreateUser("incident-other@example.test", "incident-other", "Incident", "Other")

	visibleTeamID := testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO teams (name, description, created_by) VALUES (?, '', ?)`, "Visible Incident Team", viewerID)
	hiddenTeamID := testutils.InsertID(t, tdb.GetDatabase(), `INSERT INTO teams (name, description, created_by) VALUES (?, '', ?)`, "Hidden Incident Team", otherID)
	if _, err := tdb.ExecWrite(`INSERT INTO team_members (team_id, user_id, role) VALUES (?, ?, 'member')`, visibleTeamID, viewerID); err != nil {
		t.Fatalf("add visible team member: %v", err)
	}

	visibleWorkspaceID := setup.CreateWorkspace("Visible Incident Workspace", "VIW")
	hiddenWorkspaceID := setup.CreateWorkspace("Hidden Incident Workspace", "HIW")
	grantViewerRoleForAuthorizationTest(t, tdb, viewerID, visibleWorkspaceID)
	grantViewerRoleForAuthorizationTest(t, tdb, otherID, hiddenWorkspaceID)

	createItem := func(workspaceID, creatorID, teamID int, title string) int {
		t.Helper()
		itemID, err := services.CreateItem(tdb.GetDatabase(), services.ItemCreationParams{
			WorkspaceID: workspaceID,
			Title:       title,
			CreatorID:   &creatorID,
			TeamID:      &teamID,
		})
		if err != nil {
			t.Fatalf("create %q: %v", title, err)
		}
		return int(itemID)
	}
	visibleItemID := createItem(visibleWorkspaceID, viewerID, visibleTeamID, "Visible incident item")
	hiddenTeamItemID := createItem(visibleWorkspaceID, viewerID, hiddenTeamID, "Hidden team incident item")
	hiddenWorkspaceItemID := createItem(hiddenWorkspaceID, otherID, visibleTeamID, "Hidden workspace incident item")

	visiblePolicyID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO on_call_escalation_policies (team_id, name, description, repeat_count, created_by)
		VALUES (?, 'Visible policy', '', 0, ?)
	`, visibleTeamID, viewerID)

	// Incidents are item pager state; the handler-level authorization fixture
	// inserts rows directly because no public create API exists for this shape.
	openIncident := func(itemID, policyID int, label string) {
		t.Helper()
		incidentID := testutils.InsertID(t, tdb.GetDatabase(), `
			INSERT INTO incidents (item_id, escalation_policy_id, status, urgency, source)
			VALUES (?, ?, 'triggered', 'high', 'manual')
		`, itemID, policyID)
		if _, err := tdb.ExecWrite(`UPDATE items SET incident_id = ? WHERE id = ?`, incidentID, itemID); err != nil {
			t.Fatalf("link %s incident: %v", label, err)
		}
	}
	testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO incidents (item_id, escalation_policy_id, status, urgency, source, resolved_at, resolved_by)
		VALUES (?, ?, 'resolved', 'high', 'manual', CURRENT_TIMESTAMP, ?)
	`, visibleItemID, visiblePolicyID, viewerID)
	openIncident(visibleItemID, visiblePolicyID, "visible")
	openIncident(hiddenTeamItemID, visiblePolicyID, "hidden-team")
	openIncident(hiddenWorkspaceItemID, visiblePolicyID, "hidden-workspace")

	handler, permissionService := newOnCallAuthorizationHandler(t, tdb)
	t.Cleanup(func() { _ = permissionService.Close() })
	assertActive := func(query, status string) {
		t.Helper()
		req := testutils.WithAuthContext(
			httptest.NewRequest(http.MethodGet, "/api/on-call/incidents"+query, nil),
			testutils.TestUserWithID(viewerID),
		)
		recorder := testutils.ExecuteRequest(t, handler.ListIncidents, req)
		recorder.AssertStatusCode(http.StatusOK)
		var incidents []models.Incident
		if err := json.NewDecoder(recorder.Body).Decode(&incidents); err != nil {
			t.Fatalf("decode incidents: %v", err)
		}
		if len(incidents) != 1 || incidents[0].Status != status || incidents[0].EscalationPolicyID == nil ||
			*incidents[0].EscalationPolicyID != visiblePolicyID || incidents[0].ItemID != visibleItemID ||
			incidents[0].ItemTitle != "Visible incident item" {
			t.Fatalf("incidents = %+v, want only the authorized %s incident", incidents, status)
		}
	}
	assertActive("", "triggered")
	if _, err := tdb.ExecWrite(`UPDATE incidents SET status = 'acknowledged', acknowledged_by = ?, acknowledged_at = CURRENT_TIMESTAMP
		WHERE item_id = ? AND status = 'triggered'`, viewerID, visibleItemID); err != nil {
		t.Fatal(err)
	}
	assertActive(fmt.Sprintf("?policy_id=%d", visiblePolicyID), "acknowledged")
}

func newOnCallAuthorizationHandler(t *testing.T, tdb *testutils.TestDB) (*OnCallHandler, *services.PermissionService) {
	t.Helper()
	permissionService, err := services.NewPermissionService(tdb.GetDatabase(), services.PermissionCacheConfig{
		TTL: 0, MaxCacheSize: 8, WarmupOnStartup: false, PreWarmActive: false, BatchSize: 10,
	})
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	repo := repository.NewOnCallRepository(tdb.GetDatabase())
	itemRepo := repository.NewItemRepository(tdb.GetDatabase())
	teamRepo := repository.NewTeamRepository(tdb.GetDatabase())
	onCallService := services.NewOnCallService(tdb.GetDatabase(), repo, repository.NewLeaveRepository(tdb.GetDatabase()))
	return NewOnCallHandler(
		repo,
		teamRepo,
		itemRepo,
		onCallService,
		services.NewIncidentService(tdb.GetDatabase(), repo, itemRepo, onCallService, teamRepo, nil),
		permissionService,
		logger.NewAuditor(tdb.GetDatabase()),
	), permissionService
}

func grantViewerRoleForAuthorizationTest(t *testing.T, tdb *testutils.TestDB, userID, workspaceID int) {
	t.Helper()
	var roleID int
	if err := tdb.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Viewer'`).Scan(&roleID); err != nil {
		t.Fatalf("find Viewer role: %v", err)
	}
	if _, err := tdb.ExecWrite(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_by)
		VALUES (?, ?, ?, 1)
	`, userID, workspaceID, roleID); err != nil {
		t.Fatalf("grant Viewer role: %v", err)
	}
}
