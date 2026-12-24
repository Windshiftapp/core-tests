//go:build test

package repository

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// runWithOneReadConn runs fn against a read pool of exactly one connection and
// fails if it does not finish. A path that keeps its cursor open while it
// acquires a second read connection deadlocks, so the watchdog is the
// regression signal rather than a hang.
func runWithOneReadConn(t *testing.T, name string, fn func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%s did not complete with a one-connection read pool: cursor held across a nested acquisition", name)
	}
}

// TestPriorityRepositoryListWithOneReadConnection proves the configuration-set
// associations are loaded without holding the priority cursor.
func TestPriorityRepositoryListWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for _, name := range []string{"t-set-a", "t-set-b"} {
		if _, err := db.ExecWrite(`INSERT INTO configuration_sets (name) VALUES (?)`, name); err != nil {
			t.Fatalf("seed configuration set %q: %v", name, err)
		}
	}
	var setA, setB int
	if err := db.QueryRow(`SELECT id FROM configuration_sets WHERE name = 't-set-a'`).Scan(&setA); err != nil {
		t.Fatalf("read set-a: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM configuration_sets WHERE name = 't-set-b'`).Scan(&setB); err != nil {
		t.Fatalf("read set-b: %v", err)
	}

	for _, p := range []struct {
		name  string
		order int
	}{{"t-high", 1}, {"t-low", 2}} {
		if _, err := db.ExecWrite(`INSERT INTO priorities (name, sort_order) VALUES (?, ?)`, p.name, p.order); err != nil {
			t.Fatalf("seed priority %q: %v", p.name, err)
		}
	}
	var high, low int
	if err := db.QueryRow(`SELECT id FROM priorities WHERE name = 't-high'`).Scan(&high); err != nil {
		t.Fatalf("read High: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM priorities WHERE name = 't-low'`).Scan(&low); err != nil {
		t.Fatalf("read Low: %v", err)
	}
	for _, link := range [][2]int{{setB, high}, {setA, high}, {setA, low}} {
		if _, err := db.ExecWrite(`INSERT INTO configuration_set_priorities (configuration_set_id, priority_id) VALUES (?, ?)`, link[0], link[1]); err != nil {
			t.Fatalf("seed priority link: %v", err)
		}
	}

	repo := NewPriorityRepository(db)
	var got []models.Priority
	runWithOneReadConn(t, "PriorityRepository.List", func() error {
		var err error
		got, err = repo.List(nil)
		return err
	})

	highRow := priorityByName(got, "t-high")
	lowRow := priorityByName(got, "t-low")
	if highRow == nil || lowRow == nil {
		t.Fatalf("List missing seeded priorities; got %d rows", len(got))
	}
	if want := []int{setA, setB}; !equalInts(highRow.ConfigurationSetIDs, want) {
		t.Fatalf("t-high configuration sets = %v, want %v", highRow.ConfigurationSetIDs, want)
	}
	if want := []string{"t-set-a", "t-set-b"}; !equalStrings(highRow.ConfigurationSetNames, want) {
		t.Fatalf("t-high configuration set names = %v, want %v", highRow.ConfigurationSetNames, want)
	}
	if want := []int{setA}; !equalInts(lowRow.ConfigurationSetIDs, want) {
		t.Fatalf("t-low configuration sets = %v, want %v", lowRow.ConfigurationSetIDs, want)
	}
}

// TestItemTypeRepositoryListWithOneReadConnection covers the two-level helper
// chain (List -> populateConfigurationSets -> loadConfigurationSets).
func TestItemTypeRepositoryListWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO configuration_sets (name) VALUES ('t-set-a')`); err != nil {
		t.Fatalf("seed configuration set: %v", err)
	}
	var setA int
	if err := db.QueryRow(`SELECT id FROM configuration_sets WHERE name = 't-set-a'`).Scan(&setA); err != nil {
		t.Fatalf("read set-a: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO item_types (name, sort_order) VALUES ('t-bug', 1)`); err != nil {
		t.Fatalf("seed item type: %v", err)
	}
	var bug int
	if err := db.QueryRow(`SELECT id FROM item_types WHERE name = 't-bug'`).Scan(&bug); err != nil {
		t.Fatalf("read Bug: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id) VALUES (?, ?)`, setA, bug); err != nil {
		t.Fatalf("seed item type link: %v", err)
	}

	repo := NewItemTypeRepository(db)
	var got []models.ItemType
	runWithOneReadConn(t, "ItemTypeRepository.List", func() error {
		var err error
		got, err = repo.List(nil)
		return err
	})

	var bugRow *models.ItemType
	for i := range got {
		if got[i].Name == "t-bug" {
			bugRow = &got[i]
		}
	}
	if bugRow == nil {
		t.Fatalf("List missing seeded item type; got %d rows", len(got))
	}
	if want := []int{setA}; !equalInts(bugRow.ConfigurationSetIDs, want) {
		t.Fatalf("configuration sets = %v, want %v", bugRow.ConfigurationSetIDs, want)
	}
	if bugRow.ConfigurationSetID != setA {
		t.Fatalf("deprecated ConfigurationSetID = %d, want %d", bugRow.ConfigurationSetID, setA)
	}
}

// TestConfigurationSetRepositoryListWithOneReadConnection covers the four
// relation loaders reached through loadRelations.
func TestConfigurationSetRepositoryListWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO workspaces (name, key) VALUES ('Workspace', 'TWS')`); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	var workspaceID int
	if err := db.QueryRow(`SELECT id FROM workspaces WHERE key = 'TWS'`).Scan(&workspaceID); err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_sets (name) VALUES ('t-set-a')`); err != nil {
		t.Fatalf("seed configuration set: %v", err)
	}
	var setA int
	if err := db.QueryRow(`SELECT id FROM configuration_sets WHERE name = 't-set-a'`).Scan(&setA); err != nil {
		t.Fatalf("read set-a: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO priorities (name, sort_order) VALUES ('t-high', 1)`); err != nil {
		t.Fatalf("seed priority: %v", err)
	}
	var high int
	if err := db.QueryRow(`SELECT id FROM priorities WHERE name = 't-high'`).Scan(&high); err != nil {
		t.Fatalf("read High: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, setA); err != nil {
		t.Fatalf("seed workspace set link: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_priorities (configuration_set_id, priority_id) VALUES (?, ?)`, setA, high); err != nil {
		t.Fatalf("seed priority link: %v", err)
	}

	repo := NewConfigurationSetRepository(db)
	var got []models.ConfigurationSet
	var total int
	runWithOneReadConn(t, "ConfigurationSetRepository.List", func() error {
		var err error
		got, total, err = repo.List(1, 10, "")
		return err
	})

	var setRow *models.ConfigurationSet
	for i := range got {
		if got[i].Name == "t-set-a" {
			setRow = &got[i]
		}
	}
	if setRow == nil {
		t.Fatalf("List missing seeded configuration set; total=%d len=%d", total, len(got))
	}
	if want := []int{workspaceID}; !equalInts(setRow.WorkspaceIDs, want) {
		t.Fatalf("workspace ids = %v, want %v", setRow.WorkspaceIDs, want)
	}
	if want := []int{high}; !equalInts(setRow.PriorityIDs, want) {
		t.Fatalf("priority ids = %v, want %v", setRow.PriorityIDs, want)
	}
}

// TestActionRepositoryListEnabledWithOneReadConnection covers the node/edge
// loaders that run per action in both list entry points.
func TestActionRepositoryListEnabledWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO workspaces (name, key) VALUES ('Workspace', 'TWS')`); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	var workspaceID int
	if err := db.QueryRow(`SELECT id FROM workspaces WHERE key = 'TWS'`).Scan(&workspaceID); err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO actions (workspace_id, name, trigger_type, is_enabled) VALUES (?, 't-notify', 'item_created', true)`, workspaceID); err != nil {
		t.Fatalf("seed action: %v", err)
	}
	var actionID int
	if err := db.QueryRow(`SELECT id FROM actions WHERE name = 't-notify'`).Scan(&actionID); err != nil {
		t.Fatalf("read action: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO action_nodes (action_id, node_type, node_config, position_x, position_y) VALUES (?, 'trigger', '{}', 0, 0)`, actionID); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	var nodeID int
	if err := db.QueryRow(`SELECT id FROM action_nodes WHERE action_id = ?`, actionID).Scan(&nodeID); err != nil {
		t.Fatalf("read node: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO action_edges (action_id, source_node_id, target_node_id, edge_type) VALUES (?, ?, ?, 'default')`, actionID, nodeID, nodeID); err != nil {
		t.Fatalf("seed edge: %v", err)
	}

	repo := NewActionRepository(db)
	var byTrigger, byWorkspace []*models.Action
	runWithOneReadConn(t, "ActionRepository.ListEnabledByTrigger", func() error {
		var err error
		byTrigger, err = repo.ListEnabledByTrigger(models.ActionTriggerType("item_created"))
		return err
	})
	runWithOneReadConn(t, "ActionRepository.ListEnabledByWorkspace", func() error {
		var err error
		byWorkspace, err = repo.ListEnabledByWorkspace(workspaceID)
		return err
	})

	for name, actions := range map[string][]*models.Action{"trigger": byTrigger, "workspace": byWorkspace} {
		var found *models.Action
		for _, a := range actions {
			if a.ID == actionID {
				found = a
			}
		}
		if found == nil {
			t.Fatalf("%s did not return seeded action %d", name, actionID)
		}
		if len(found.Nodes) != 1 || len(found.Edges) != 1 {
			t.Fatalf("%s nodes/edges = %d/%d, want 1/1", name, len(found.Nodes), len(found.Edges))
		}
	}
}

// TestAssetActionRepositoryListEnabledBySetWithOneReadConnection mirrors the
// action case for asset actions.
func TestAssetActionRepositoryListEnabledBySetWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO asset_management_sets (name) VALUES ('t-asset-set')`); err != nil {
		t.Fatalf("seed asset set: %v", err)
	}
	var setID int
	if err := db.QueryRow(`SELECT id FROM asset_management_sets WHERE name = 't-asset-set'`).Scan(&setID); err != nil {
		t.Fatalf("read asset set: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO asset_actions (set_id, name, trigger_type, is_enabled) VALUES (?, 't-on-create', 'asset_created', true)`, setID); err != nil {
		t.Fatalf("seed asset action: %v", err)
	}
	var actionID int
	if err := db.QueryRow(`SELECT id FROM asset_actions WHERE name = 't-on-create'`).Scan(&actionID); err != nil {
		t.Fatalf("read asset action: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO asset_action_nodes (action_id, node_type, node_config) VALUES (?, 'trigger', '{}')`, actionID); err != nil {
		t.Fatalf("seed asset node: %v", err)
	}
	var nodeID int
	if err := db.QueryRow(`SELECT id FROM asset_action_nodes WHERE action_id = ?`, actionID).Scan(&nodeID); err != nil {
		t.Fatalf("read asset node: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO asset_action_edges (action_id, source_node_id, target_node_id, edge_type) VALUES (?, ?, ?, 'default')`, actionID, nodeID, nodeID); err != nil {
		t.Fatalf("seed asset edge: %v", err)
	}

	repo := NewAssetActionRepository(db)
	var got []*models.AssetAction
	runWithOneReadConn(t, "AssetActionRepository.ListEnabledBySet", func() error {
		var err error
		got, err = repo.ListEnabledBySet(setID)
		return err
	})

	if len(got) != 1 {
		t.Fatalf("ListEnabledBySet returned %d actions, want 1", len(got))
	}
	if len(got[0].Nodes) != 1 || len(got[0].Edges) != 1 {
		t.Fatalf("nodes/edges = %d/%d, want 1/1", len(got[0].Nodes), len(got[0].Edges))
	}
}

// TestOnCallRepositoryReadsWithOneReadConnection covers the layer-member and
// escalation-rule notification chains.
func TestOnCallRepositoryReadsWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO teams (name) VALUES ('t-ops')`); err != nil {
		t.Fatalf("seed team: %v", err)
	}
	var teamID int
	if err := db.QueryRow(`SELECT id FROM teams WHERE name = 't-ops'`).Scan(&teamID); err != nil {
		t.Fatalf("read team: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO on_call_schedules (team_id, name) VALUES (?, 't-primary')`, teamID); err != nil {
		t.Fatalf("seed schedule: %v", err)
	}
	var scheduleID int
	if err := db.QueryRow(`SELECT id FROM on_call_schedules WHERE name = 't-primary'`).Scan(&scheduleID); err != nil {
		t.Fatalf("read schedule: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO on_call_schedule_layers (schedule_id, name, start_date) VALUES (?, 't-l1', '2026-01-01')`, scheduleID); err != nil {
		t.Fatalf("seed layer: %v", err)
	}
	var layerID int
	if err := db.QueryRow(`SELECT id FROM on_call_schedule_layers WHERE schedule_id = ?`, scheduleID).Scan(&layerID); err != nil {
		t.Fatalf("read layer: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO on_call_schedule_layer_members (layer_id, user_id, position) VALUES (?, 1, 1)`, layerID); err != nil {
		t.Fatalf("seed member: %v", err)
	}

	if _, err := db.ExecWrite(`INSERT INTO on_call_escalation_policies (team_id, name) VALUES (?, 't-default')`, teamID); err != nil {
		t.Fatalf("seed policy: %v", err)
	}
	var policyID int
	if err := db.QueryRow(`SELECT id FROM on_call_escalation_policies WHERE name = 't-default'`).Scan(&policyID); err != nil {
		t.Fatalf("read policy: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO on_call_escalation_rules (policy_id, step_order, target_type, target_id) VALUES (?, 1, 'user', 1)`, policyID); err != nil {
		t.Fatalf("seed escalation rule: %v", err)
	}
	var ruleID int
	if err := db.QueryRow(`SELECT id FROM on_call_escalation_rules WHERE policy_id = ?`, policyID).Scan(&ruleID); err != nil {
		t.Fatalf("read escalation rule: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO on_call_notification_rules (escalation_rule_id, notification_type, delay_minutes) VALUES (?, 'email', 0)`, ruleID); err != nil {
		t.Fatalf("seed notification rule: %v", err)
	}

	repo := NewOnCallRepository(db)
	var layers []models.OnCallScheduleLayer
	var rules []models.OnCallEscalationRule
	runWithOneReadConn(t, "OnCallRepository.GetLayersForSchedule", func() error {
		var err error
		layers, err = repo.GetLayersForSchedule(scheduleID)
		return err
	})
	runWithOneReadConn(t, "OnCallRepository.GetEscalationRules", func() error {
		var err error
		rules, err = repo.GetEscalationRules(policyID)
		return err
	})

	if len(layers) != 1 || len(layers[0].Members) != 1 {
		t.Fatalf("layers/members = %d/%d, want 1/1", len(layers), len(layers[0].Members))
	}
	if len(rules) != 1 || len(rules[0].NotificationRules) != 1 {
		t.Fatalf("rules/notification rules = %d/%d, want 1/1", len(rules), len(rules[0].NotificationRules))
	}
}

// TestPriorityRepositoryConcurrentReadersAtOneConnection releases several
// readers at once from a barrier; each needs the single read connection, so a
// held cursor would wedge the pool.
func TestPriorityRepositoryConcurrentReadersAtOneConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.ExecWrite(`INSERT INTO configuration_sets (name) VALUES ('t-set-a')`); err != nil {
		t.Fatalf("seed configuration set: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO priorities (name, sort_order) VALUES ('t-high', 1)`); err != nil {
		t.Fatalf("seed priority: %v", err)
	}
	var high, setA int
	if err := db.QueryRow(`SELECT id FROM priorities WHERE name = 't-high'`).Scan(&high); err != nil {
		t.Fatalf("read High: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM configuration_sets WHERE name = 't-set-a'`).Scan(&setA); err != nil {
		t.Fatalf("read set-a: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_priorities (configuration_set_id, priority_id) VALUES (?, ?)`, setA, high); err != nil {
		t.Fatalf("seed priority link: %v", err)
	}

	repo := NewPriorityRepository(db)
	const readers = 8
	start := make(chan struct{})
	errs := make(chan error, readers)
	var wg sync.WaitGroup
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			priorities, err := repo.List(nil)
			if err != nil {
				errs <- err
				return
			}
			row := priorityByName(priorities, "t-high")
			if row == nil || len(row.ConfigurationSetIDs) != 1 {
				errs <- fmt.Errorf("t-high missing or missing associations: %d priorities", len(priorities))
			}
		}()
	}
	close(start)

	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(30 * time.Second):
		t.Fatal("concurrent priority readers deadlocked with a one-connection read pool")
	}
	close(errs)
	for err := range errs {
		t.Errorf("concurrent reader: %v", err)
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func priorityByName(priorities []models.Priority, name string) *models.Priority {
	for i := range priorities {
		if priorities[i].Name == name {
			return &priorities[i]
		}
	}
	return nil
}
