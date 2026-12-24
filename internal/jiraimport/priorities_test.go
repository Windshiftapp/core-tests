//go:build test

package jiraimport

import (
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/testutils"
)

// TestEnsureImportedPriorityCreatesUnknownAndLinksCuratedConfigSet verifies a
// custom Jira priority is appended to the catalog and linked to a workspace's
// curated configuration set so imported items may use it.
func TestEnsureImportedPriorityCreatesUnknownAndLinksCuratedConfigSet(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	service := New(tdb.Database, blobstore.Disabled())

	configSetID := insertCuratedConfigSet(t, tdb, data.WorkspaceID, data.PriorityID)

	priority, created, err := service.EnsureImportedPriority(
		data.WorkspaceID, "P0", ImportedPriorityIcon, ImportedPriorityColor,
	)
	if err != nil {
		t.Fatalf("EnsureImportedPriority() error = %v", err)
	}
	if !created {
		t.Fatal("EnsureImportedPriority() created = false, want true for an unknown priority")
	}
	if priority.Name != "P0" {
		t.Fatalf("priority name = %q, want P0", priority.Name)
	}

	var maxSortOrder int
	if err := tdb.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM priorities`).Scan(&maxSortOrder); err != nil {
		t.Fatalf("read max sort order: %v", err)
	}
	if priority.SortOrder != maxSortOrder {
		t.Fatalf("priority sort order = %d, want appended value %d", priority.SortOrder, maxSortOrder)
	}

	var linked bool
	if err := tdb.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM configuration_set_priorities
			WHERE configuration_set_id = ? AND priority_id = ?
		)
	`, configSetID, priority.ID).Scan(&linked); err != nil {
		t.Fatalf("check config set link: %v", err)
	}
	if !linked {
		t.Fatal("created priority is not linked to the workspace's curated configuration set")
	}

	// A second call, even with different casing, reuses the same catalog row.
	again, createdAgain, err := service.EnsureImportedPriority(
		data.WorkspaceID, "p0", ImportedPriorityIcon, ImportedPriorityColor,
	)
	if err != nil {
		t.Fatalf("EnsureImportedPriority() reuse error = %v", err)
	}
	if createdAgain {
		t.Fatal("EnsureImportedPriority() created = true on reuse, want false")
	}
	if again.ID != priority.ID {
		t.Fatalf("reused priority ID = %d, want %d", again.ID, priority.ID)
	}
}

// TestEnsureImportedPriorityLeavesUncuratedConfigSetOpen verifies a
// configuration set without an explicit priority list keeps admitting every
// catalog priority; linking one priority there would silently narrow it.
func TestEnsureImportedPriorityLeavesUncuratedConfigSetOpen(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	service := New(tdb.Database, blobstore.Disabled())

	var configSetID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO configuration_sets (name, description) VALUES ('Open', '') RETURNING id
	`).Scan(&configSetID); err != nil {
		t.Fatalf("create configuration set: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)
	`, data.WorkspaceID, configSetID); err != nil {
		t.Fatalf("assign configuration set: %v", err)
	}

	if _, _, err := service.EnsureImportedPriority(
		data.WorkspaceID, "P0", ImportedPriorityIcon, ImportedPriorityColor,
	); err != nil {
		t.Fatalf("EnsureImportedPriority() error = %v", err)
	}

	var associations int
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM configuration_set_priorities WHERE configuration_set_id = ?
	`, configSetID).Scan(&associations); err != nil {
		t.Fatalf("count config set priorities: %v", err)
	}
	if associations != 0 {
		t.Fatalf("configuration set priority associations = %d, want 0 so all priorities stay allowed", associations)
	}
}

func insertCuratedConfigSet(t *testing.T, tdb *testutils.TestDB, workspaceID, priorityID int) int {
	t.Helper()
	var configSetID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO configuration_sets (name, description) VALUES ('Curated', '') RETURNING id
	`).Scan(&configSetID); err != nil {
		t.Fatalf("create configuration set: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)
	`, workspaceID, configSetID); err != nil {
		t.Fatalf("assign configuration set: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO configuration_set_priorities (configuration_set_id, priority_id) VALUES (?, ?)
	`, configSetID, priorityID); err != nil {
		t.Fatalf("curate configuration set priority: %v", err)
	}
	return configSetID
}
