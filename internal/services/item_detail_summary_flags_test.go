//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

func TestItemDetailSummaryExposesOptionalPanelFlagsAndAvoidsWorkspaceLookups(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	base := tdb.GetDatabase()

	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	counting := testutils.CountQueries(base)
	seedApp := NewItemApplicationService(base, permissions,
		NewItemCreationService(base, permissions),
		NewItemUpdateApplicationService(base, permissions),
		NewItemDeletionApplicationService(base, permissions),
	)
	actor := AuditActor{UserID: data.UserID, Username: "testuser"}
	parent, err := seedApp.Create(t.Context(), actor, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Parent target",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	// Personal task presence.
	personalWorkspaceID := testutils.InsertID(t, base,
		`INSERT INTO workspaces (name, key, active, is_personal, owner_id) VALUES ('Personal', 'PERS', TRUE, TRUE, ?)`,
		data.UserID)
	if _, err := CreateItem(base, ItemCreationParams{
		WorkspaceID: personalWorkspaceID, Title: "Linked personal task", IsTask: true,
		RelatedWorkItemID: &parent.ID, CreatorID: &data.UserID, ValidatingUserID: data.UserID,
	}); err != nil {
		t.Fatalf("create personal task: %v", err)
	}

	// Approval history.
	workflowID := testutils.InsertID(t, base, `INSERT INTO workflows (name, description, is_default) VALUES ('detail-summary', '', false)`)
	transitionID := testutils.InsertID(t, base, `
		INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id)
		VALUES (?, ?, ?)
	`, workflowID, data.StatusID, data.StatusID)
	approvalSetID := testutils.InsertID(t, base, `INSERT INTO approval_sets (name, workflow_id) VALUES ('detail-summary', ?)`, workflowID)
	approvalSetStatusID := testutils.InsertID(t, base, `
		INSERT INTO approval_set_statuses (approval_set_id, status_id, approve_transition_id, deny_transition_id)
		VALUES (?, ?, ?, ?)
	`, approvalSetID, data.StatusID, transitionID, transitionID)
	if _, err := base.ExecWrite(`
		INSERT INTO approval_requests (item_id, approval_set_status_id, status_id, triggered_by_user_id, status)
		VALUES (?, ?, ?, ?, 'approved')
	`, parent.ID, approvalSetStatusID, data.StatusID, data.UserID); err != nil {
		t.Fatalf("insert approval history: %v", err)
	}

	// Cross-workspace relatives: visible child in the parent's workspace and a
	// hidden child/ancestor in a workspace the user cannot view.
	otherWorkspaceID := testutils.InsertID(t, base,
		`INSERT INTO workspaces (name, key, active, is_personal) VALUES ('Other', 'OTHER', TRUE, FALSE)`)
	hiddenAncestorID := createKeyNumberItem(t, base, otherWorkspaceID, "Hidden ancestor", nil)
	if _, err := base.ExecWrite(`UPDATE items SET parent_id = ? WHERE id = ?`, hiddenAncestorID, parent.ID); err != nil {
		t.Fatal(err)
	}
	visibleChildID := createKeyNumberItem(t, base, data.WorkspaceID, "Visible child", &parent.ID)
	createKeyNumberItem(t, base, otherWorkspaceID, "Hidden child", &parent.ID)

	application := NewItemApplicationService(counting, permissions,
		NewItemCreationService(counting, permissions),
		NewItemUpdateApplicationService(counting, permissions),
		NewItemDeletionApplicationService(counting, permissions),
	)
	detail := NewItemDetailApplicationService(counting, application, NewItemLinkService(counting), permissions)
	counting.ResetQueries()
	summary, err := detail.Get(t.Context(), data.UserID, parent.ID, "desktop", false)
	if err != nil {
		t.Fatalf("detail.Get: %v", err)
	}
	if !summary.HasApprovalHistory {
		t.Fatal("has_approval_history = false, want true")
	}
	if !summary.HasPersonalTasks || summary.PersonalTaskCount != 1 {
		t.Fatalf("personal task flags = %v count=%d, want true/1", summary.HasPersonalTasks, summary.PersonalTaskCount)
	}
	if summary.SCMAvailable || summary.HasAgentRuns {
		t.Fatalf("panel flags = scm:%v agent:%v, want false", summary.SCMAvailable, summary.HasAgentRuns)
	}
	if len(summary.Children) != 1 || summary.Children[0].ID != visibleChildID {
		t.Fatalf("children = %+v, want only visible child %d", summary.Children, visibleChildID)
	}
	for _, ancestor := range summary.Ancestors {
		if ancestor.ID == hiddenAncestorID || ancestor.WorkspaceID != data.WorkspaceID {
			t.Fatalf("ancestors leaked hidden relative: %+v", summary.Ancestors)
		}
	}
	if got := counting.CountQueriesContaining("SELECT workspace_id FROM items WHERE id = ?"); got != 0 {
		t.Fatalf("summary performed %d redundant item workspace lookups, want 0\n%s", got, queryTexts(counting))
	}
}

func TestItemDetailSummaryKeepsApprovalControlsForApproverWithoutWorkspaceView(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	approverID := testutils.InsertID(t, base, `
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('approver-only@example.com', 'approver-only', 'Approver', 'Only')
	`)
	// Closing the workspace Everyone fallback requires an explicit Viewer role
	// assignment for someone else in the item's workspace.
	viewerUserID := testutils.InsertID(t, base, `
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('workspace-viewer@example.com', 'workspace-viewer', 'Workspace', 'Viewer')
	`)
	var viewerRoleID int
	if err := base.QueryRow(`SELECT id FROM workspace_roles WHERE builtin_key = 'viewer'`).Scan(&viewerRoleID); err != nil {
		t.Fatalf("load viewer role: %v", err)
	}
	if _, err := base.ExecWrite(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, viewerUserID, data.WorkspaceID, viewerRoleID); err != nil {
		t.Fatalf("assign viewer role: %v", err)
	}
	application := NewItemApplicationService(base, permissions,
		NewItemCreationService(base, permissions),
		NewItemUpdateApplicationService(base, permissions),
		NewItemDeletionApplicationService(base, permissions),
	).WithReads(nil, NewApprovalService(base, nil, nil))
	created, err := application.Create(t.Context(), AuditActor{UserID: data.UserID, Username: "testuser"}, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Approver visible item",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	workflowID := testutils.InsertID(t, base, `INSERT INTO workflows (name, description, is_default) VALUES ('approver-summary', '', false)`)
	transitionID := testutils.InsertID(t, base, `
		INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id)
		VALUES (?, ?, ?)
	`, workflowID, data.StatusID, data.StatusID)
	approvalSetID := testutils.InsertID(t, base, `INSERT INTO approval_sets (name, workflow_id) VALUES ('approver-summary', ?)`, workflowID)
	approvalSetStatusID := testutils.InsertID(t, base, `
		INSERT INTO approval_set_statuses (approval_set_id, status_id, approve_transition_id, deny_transition_id)
		VALUES (?, ?, ?, ?)
	`, approvalSetID, data.StatusID, transitionID, transitionID)
	approvalStepID := testutils.InsertID(t, base, `
		INSERT INTO approval_steps (approval_set_status_id, display_order, name, approver_source, approver_user_id)
		VALUES (?, 0, 'Approver', 'user', ?)
	`, approvalSetStatusID, approverID)
	requestID := testutils.InsertID(t, base, `
		INSERT INTO approval_requests (item_id, approval_set_status_id, status_id, triggered_by_user_id, status)
		VALUES (?, ?, ?, ?, 'pending')
	`, created.ID, approvalSetStatusID, data.StatusID, data.UserID)
	stepID := testutils.InsertID(t, base, `
		INSERT INTO approval_step_instances (approval_request_id, approval_step_id, display_order, status)
		VALUES (?, ?, 0, 'pending')
	`, requestID, approvalStepID)
	testutils.InsertID(t, base, `
		INSERT INTO approval_step_approvers (approval_step_instance_id, user_id, is_active)
		VALUES (?, ?, true)
	`, stepID, approverID)

	detail := NewItemDetailApplicationService(base, application, NewItemLinkService(base), permissions)
	summary, err := detail.Get(t.Context(), approverID, created.ID, "desktop", false)
	if err != nil {
		t.Fatalf("detail.Get as approver: %v", err)
	}
	if summary.Item == nil || summary.Item.ID != created.ID {
		t.Fatalf("summary item = %+v, want item %d", summary.Item, created.ID)
	}
	if !summary.HasApprovalHistory {
		t.Fatal("has_approval_history = false, want true for approver-only item view")
	}
	if summary.Transitions.PendingApproval == nil || summary.Transitions.PendingApproval.ID != requestID {
		t.Fatalf("pending approval = %+v, want request %d", summary.Transitions.PendingApproval, requestID)
	}
	if summary.SCMAvailable || summary.HasAgentRuns || summary.HasIntegrationLinks || summary.HasZammadLinks {
		t.Fatalf("approver summary leaked non-approval panel flags: scm=%v agents=%v integration=%v zammad=%v",
			summary.SCMAvailable, summary.HasAgentRuns, summary.HasIntegrationLinks, summary.HasZammadLinks)
	}
}

func TestItemDetailSummaryReportsActiveTeamEscalationPolicy(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	teamID := testutils.InsertID(t, base, `INSERT INTO teams (name, is_active) VALUES ('On-call team', true)`)
	application := NewItemApplicationService(base, permissions,
		NewItemCreationService(base, permissions),
		NewItemUpdateApplicationService(base, permissions),
		NewItemDeletionApplicationService(base, permissions),
	)
	created, err := application.Create(t.Context(), AuditActor{UserID: data.UserID, Username: "testuser"}, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Paged item",
		TeamID:      &teamID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	detail := NewItemDetailApplicationService(base, application, NewItemLinkService(base), permissions)

	summary, err := detail.Get(t.Context(), data.UserID, created.ID, "desktop", false)
	if err != nil {
		t.Fatalf("detail.Get without policy: %v", err)
	}
	if summary.TeamHasActiveEscalationPolicy {
		t.Fatal("team_has_active_escalation_policy = true without an active policy")
	}

	policyID := testutils.InsertID(t, base, `
		INSERT INTO on_call_escalation_policies (team_id, name, repeat_count, is_active)
		VALUES (?, 'Primary', 1, true)
	`, teamID)
	summary, err = detail.Get(t.Context(), data.UserID, created.ID, "desktop", false)
	if err != nil {
		t.Fatalf("detail.Get with active policy: %v", err)
	}
	if !summary.TeamHasActiveEscalationPolicy {
		t.Fatal("team_has_active_escalation_policy = false with an active policy")
	}

	if _, err := base.ExecWrite(`UPDATE on_call_escalation_policies SET is_active = false WHERE id = ?`, policyID); err != nil {
		t.Fatalf("deactivate policy: %v", err)
	}
	summary, err = detail.Get(t.Context(), data.UserID, created.ID, "desktop", false)
	if err != nil {
		t.Fatalf("detail.Get with inactive policy: %v", err)
	}
	if summary.TeamHasActiveEscalationPolicy {
		t.Fatal("team_has_active_escalation_policy = true with only an inactive policy")
	}
}
