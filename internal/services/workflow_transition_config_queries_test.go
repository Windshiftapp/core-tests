//go:build test

package services

import (
	"context"
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// maxOrdinaryTransitionReads bounds the read statements of one non-noop
// transition with a condition set configured and no approval gate, including
// reads issued inside its transaction. WI-2385 measured 22 reads when condition
// and approval lookup each loaded the full configuration bundle and 11 after
// the narrow configuration resolution. Reusing the item, the resolved
// configuration, the post-transition snapshot, and one status-category lookup
// bring it to 9 (7 top-level, 2 transaction reads).
const maxOrdinaryTransitionReads = 9

type transitionQueryEnv struct {
	db             database.Database
	userID         int
	workspaceID    int
	statusOpenID   int
	statusReviewID int
	transitionID   int
	itemID         int
}

// newTransitionQueryEnv builds one workspace with a single review -> open
// transition, a condition set on the assigned configuration set, and an item in
// review.
func newTransitionQueryEnv(t *testing.T) *transitionQueryEnv {
	t.Helper()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.DB
	insertID := func(query string, args ...any) int {
		t.Helper()
		return testutils.InsertID(t, db, query, args...)
	}

	var categoryID int
	if err := db.QueryRow(`SELECT id FROM status_categories LIMIT 1`).Scan(&categoryID); err != nil {
		t.Fatalf("load status category: %v", err)
	}
	userID := insertID(`
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('wi-2385@example.com', 'wi-2385', 'WI', '2385')
	`)
	workspaceID := insertID(`
		INSERT INTO workspaces (name, key, active, is_personal)
		VALUES ('WI-2385 transition', 'WI2385', true, false)
	`)
	statusOpenID := insertID(`INSERT INTO statuses (name, category_id) VALUES ('WI-2385 open', ?)`, categoryID)
	statusReviewID := insertID(`INSERT INTO statuses (name, category_id) VALUES ('WI-2385 review', ?)`, categoryID)
	workflowID := insertID(`
		INSERT INTO workflows (name, description, is_default)
		VALUES ('WI-2385 workflow', '', false)
	`)
	transitionID := insertID(`
		INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id)
		VALUES (?, ?, ?)
	`, workflowID, statusReviewID, statusOpenID)

	// A condition set on the assigned configuration set exercises the
	// configured condition-resolution path.
	conditionSetID := insertID(`
		INSERT INTO condition_sets (name, workflow_id) VALUES ('WI-2385 conditions', ?)
	`, workflowID)
	configurationSetID := insertID(`
		INSERT INTO configuration_sets (name, workflow_id, condition_set_id)
		VALUES ('WI-2385 config set', ?, ?)
	`, workflowID, conditionSetID)
	itemTypeID := insertID(`
		INSERT INTO item_types (name, hierarchy_level) VALUES ('WI-2385 task', 3)
	`)
	insertID(`
		INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id)
		VALUES (?, ?)
	`, workspaceID, configurationSetID)
	insertID(`
		INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id)
		VALUES (?, ?)
	`, configurationSetID, itemTypeID)

	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: workspaceID,
		ItemTypeID:  &itemTypeID,
		Title:       "WI-2385 transition item",
		StatusID:    &statusReviewID,
		CreatorID:   &userID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	return &transitionQueryEnv{
		db:             db,
		userID:         userID,
		workspaceID:    workspaceID,
		statusOpenID:   statusOpenID,
		statusReviewID: statusReviewID,
		transitionID:   transitionID,
		itemID:         int(itemID64),
	}
}

// TestPerformTransitionResolvesConfigurationNarrowly is the WI-2385 guard.
// An ordinary transition resolves condition, approval, and workflow IDs through
// the narrow configuration query. It must not load the full configuration
// bundle: workspace mappings, screens, the item-type catalog, and priorities.
func TestPerformTransitionResolvesConfigurationNarrowly(t *testing.T) {
	env := newTransitionQueryEnv(t)

	counting := testutils.CountQueriesWithTransactions(env.db)
	workflowService := NewWorkflowService(counting)
	approvalService := NewApprovalService(counting, repository.NewLeaveRepository(counting), workflowService)
	conditionService := NewConditionService(counting, nil, nil)
	itemRepo := repository.NewItemRepository(counting)

	counting.ResetQueries()
	result, err := workflowService.PerformTransition(context.Background(), PerformTransitionRequest{
		ItemID:      env.itemID,
		ToStatusID:  env.statusOpenID,
		ActorUserID: env.userID,
	}, itemRepo, conditionService, approvalService)
	if err != nil {
		t.Fatalf("perform transition: %v", err)
	}
	if result.NoOp || result.NewStatusID == nil || *result.NewStatusID != env.statusOpenID {
		t.Fatalf("transition result = %+v, want a real move to %d", result, env.statusOpenID)
	}

	for _, marker := range []string{
		"FROM workspace_configuration_sets wcs",
		"FROM configuration_set_screens css",
		"FROM configuration_set_item_types csit",
		"FROM configuration_set_priorities csp",
	} {
		if got := counting.CountQueriesContaining(marker); got != 0 {
			t.Fatalf("configuration bundle loads (%q) = %d, want 0\nqueries:\n%s",
				marker, got, queryTexts(counting))
		}
	}
	if got := counting.CountQueriesContaining("LEFT JOIN workspace_configuration_sets wcs"); got != 1 {
		t.Fatalf("configuration resolutions = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
	}
	// One unlocked pre-gate load and one locked read in the commit transaction.
	if got := counting.CountQueriesContaining("FROM items WHERE id = ?"); got != 2 {
		t.Fatalf("item reads = %d, want 2 (pre-gate load and locked commit read)\nqueries:\n%s", got, queryTexts(counting))
	}
	if got := counting.CountQueriesContaining("FROM item_milestones im"); got != 1 {
		t.Fatalf("milestone hydration = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
	}
	if got := counting.CountQueriesContaining("INSERT INTO domain_events"); got != 0 {
		t.Fatalf("transaction writes counted as reads = %d, want 0\nqueries:\n%s", got, queryTexts(counting))
	}
	if got := int(counting.Queries()); got > maxOrdinaryTransitionReads {
		t.Fatalf("transition reads = %d, want <= %d\nqueries:\n%s",
			got, maxOrdinaryTransitionReads, queryTexts(counting))
	}
}

// TestPerformTransitionScreenReusesGoverningEdge exercises the EnforceScreen
// path: the screen gate and condition validation share one governing transition
// row and one configuration resolution, and the required-field gate still
// rejects a missing value.
func TestPerformTransitionScreenReusesGoverningEdge(t *testing.T) {
	env := newTransitionQueryEnv(t)

	screenID := testutils.InsertID(t, env.db, `INSERT INTO screens (name) VALUES ('WI-2385 transition screen')`)
	if _, err := env.db.Exec(`
		INSERT INTO screen_fields (screen_id, field_type, field_identifier, display_order, is_required)
		VALUES (?, 'system', 'description', 0, true)
	`, screenID); err != nil {
		t.Fatalf("insert screen field: %v", err)
	}
	if _, err := env.db.Exec(`UPDATE workflow_transitions SET screen_id = ? WHERE id = ?`, screenID, env.transitionID); err != nil {
		t.Fatalf("bind transition screen: %v", err)
	}

	counting := testutils.CountQueriesWithTransactions(env.db)
	workflowService := NewWorkflowService(counting)
	conditionService := NewConditionService(counting, nil, nil)
	itemRepo := repository.NewItemRepository(counting)

	counts := func(t *testing.T) {
		t.Helper()
		if got := counting.CountQueriesContaining("SELECT id FROM workflow_transitions"); got != 1 {
			t.Fatalf("governing transition resolutions = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
		}
		if got := counting.CountQueriesContaining("LEFT JOIN workspace_configuration_sets wcs"); got != 1 {
			t.Fatalf("configuration resolutions = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
		}
	}

	counting.ResetQueries()
	_, err := workflowService.PerformTransition(context.Background(), PerformTransitionRequest{
		ItemID:        env.itemID,
		ToStatusID:    env.statusOpenID,
		ActorUserID:   env.userID,
		EnforceScreen: true,
	}, itemRepo, conditionService, nil)
	var rejection *TransitionRejection
	if !errors.As(err, &rejection) || rejection.Code != "screen_required" {
		t.Fatalf("missing required screen field error = %v, want screen_required", err)
	}
	counts(t)

	counting.ResetQueries()
	result, err := workflowService.PerformTransition(context.Background(), PerformTransitionRequest{
		ItemID:        env.itemID,
		ToStatusID:    env.statusOpenID,
		ActorUserID:   env.userID,
		EnforceScreen: true,
		Fields:        map[string]any{"description": "provided with the transition"},
	}, itemRepo, conditionService, nil)
	if err != nil {
		t.Fatalf("perform transition with screen fields: %v", err)
	}
	if result.NoOp || result.NewStatusID == nil || *result.NewStatusID != env.statusOpenID {
		t.Fatalf("transition result = %+v, want a real move to %d", result, env.statusOpenID)
	}
	counts(t)
}
