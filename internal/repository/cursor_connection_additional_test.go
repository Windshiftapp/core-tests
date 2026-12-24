//go:build test

package repository

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	"windshift/internal/testutils"
)

func TestApprovalHydrationWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	w := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Approvals', 'APP')`)
	item := testutils.InsertID(t, db, `INSERT INTO items (workspace_id, title, frac_index) VALUES (?, 'Approval', 'a0')`, w)
	wf := testutils.InsertID(t, db, `INSERT INTO workflows (name) VALUES ('Approval workflow')`)
	transition := testutils.InsertID(t, db, `INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id) VALUES (?, 1, 3)`, wf)
	set := testutils.InsertID(t, db, `INSERT INTO approval_sets (name, workflow_id) VALUES ('Approval', ?)`, wf)
	status := testutils.InsertID(t, db, `INSERT INTO approval_set_statuses (approval_set_id, status_id, approve_transition_id, deny_transition_id) VALUES (?, 1, ?, ?)`, set, transition, transition)
	request := testutils.InsertID(t, db, `INSERT INTO approval_requests (item_id, approval_set_status_id, status_id, triggered_by_user_id) VALUES (?, ?, 1, 1)`, item, status)
	var wantSteps []int
	var wantApprovers []int
	for _, order := range []int{2, 1} {
		step := testutils.InsertID(t, db, `INSERT INTO approval_steps (approval_set_status_id, display_order, name, approver_source) VALUES (?, ?, ?, 'user')`, status, order, fmt.Sprintf("Step %d", order))
		instance := testutils.InsertID(t, db, `INSERT INTO approval_step_instances (approval_request_id, approval_step_id, display_order) VALUES (?, ?, ?)`, request, step, order)
		approver := testutils.InsertID(t, db, `INSERT INTO approval_step_approvers (approval_step_instance_id, user_id) VALUES (?, 1)`, instance)
		wantSteps = append([]int{int(instance)}, wantSteps...)
		wantApprovers = append([]int{int(approver)}, wantApprovers...)
	}
	repo := NewApprovalRepository(db)
	got, err := repo.FindFullRequestByID(t.Context(), int(request))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != int(request) || got.ItemID != int(item) || len(got.StepInstances) != 2 {
		t.Fatalf("request = %+v", got)
	}
	for i, step := range got.StepInstances {
		if step.ID != wantSteps[i] || len(step.Approvers) != 1 || step.Approvers[0].ID != wantApprovers[i] || step.Approvers[0].UserID == nil || *step.Approvers[0].UserID != 1 {
			t.Fatalf("step %d = %+v", i, step)
		}
	}
	if _, err := repo.FindFullRequestByIDInChannel(t.Context(), int(request), 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong channel error = %v, want ErrNotFound", err)
	}
}

func TestZammadScopesWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	w := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Zammad', 'ZAM')`)
	credential := testutils.InsertID(t, db, `INSERT INTO action_credentials (name, credential_type, encrypted_secret, applies_to_all_workspaces) VALUES ('Zammad', 'bearer_token', 'unused', false)`)
	for _, stmt := range []string{
		`INSERT INTO integration_providers (id, slug, name, provider_type) VALUES ('zammad-one', 'zammad-one', 'One', 'zammad')`,
		`INSERT INTO integration_providers (id, slug, name, provider_type) VALUES ('zammad-two', 'zammad-two', 'Two', 'zammad')`,
	} {
		if _, err := db.ExecWrite(stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, provider := range []string{"zammad-one", "zammad-two"} {
		if _, err := db.ExecWrite(`INSERT INTO zammad_connections (provider_id, credential_id, base_url, default_customer, default_group_id) VALUES (?, ?, 'https://support.example', 'customer@example.test', 1)`, provider, credential); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecWrite(`INSERT INTO action_credential_workspaces (credential_id, workspace_id) VALUES (?, ?)`, credential, w); err != nil {
		t.Fatal(err)
	}
	repo := NewZammadRepository(db)
	connections, err := repo.ListConnections()
	if err != nil {
		t.Fatal(err)
	}
	if len(connections) != 2 || connections[0].ProviderID != "zammad-one" || connections[1].ProviderID != "zammad-two" {
		t.Fatalf("connections = %+v", connections)
	}
	for _, connection := range connections {
		if !reflect.DeepEqual(connection.WorkspaceIDs, []int{int(w)}) {
			t.Fatalf("scopes for %s = %v", connection.ProviderID, connection.WorkspaceIDs)
		}
	}
	denied, err := repo.ListConnectionsForWorkspace(int(w) + 1)
	if err != nil || len(denied) != 0 {
		t.Fatalf("other workspace connections = %+v, error = %v", denied, err)
	}
}

func TestCustomerNamesWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	field := testutils.InsertID(t, db, `INSERT INTO custom_field_definitions (name, field_type, applies_to_customer_organisations) VALUES ('Region', 'text', true)`)
	if _, err := db.ExecWrite(`INSERT INTO customer_organisations (name, custom_field_values) VALUES ('Customer', ?)`, `{"Region":"West"}`); err != nil {
		t.Fatal(err)
	}
	customers, err := NewCustomerOrganisationRepository(db).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(customers) != 2 || customers[0].Name != "Customer" || customers[1].BuiltinKey != "no_customer" || !reflect.DeepEqual(customers[0].CustomFieldValues, map[string]any{strconv.Itoa(field): "West"}) {
		t.Fatalf("customers = %+v", customers)
	}
}
