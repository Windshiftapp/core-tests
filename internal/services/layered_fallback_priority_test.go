package services

import (
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// TestCreatePriorityDeduplicatesConfigurationSetMemberships guards the
// layered-fallback audit finding: listing a configuration set twice used to
// trip the membership unique index and surface as "catalog name already
// exists" while the priority and default transfer still landed.
func TestCreatePriorityDeduplicatesConfigurationSetMemberships(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.DB

	csID := testutils.InsertID(t, db, `INSERT INTO configuration_sets (name) VALUES ('Dup membership set')`)
	repo := repository.NewPriorityRepository(db)

	created, err := repo.Create(&models.Priority{
		Name:                "Dup memberships",
		IsDefault:           true,
		ConfigurationSetIDs: []int{csID, csID},
	})
	if err != nil {
		t.Fatalf("Create priority: %v", err)
	}

	var memberships int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM configuration_set_priorities WHERE priority_id = ?`, created,
	).Scan(&memberships); err != nil {
		t.Fatalf("count memberships: %v", err)
	}
	if memberships != 1 {
		t.Fatalf("memberships = %d, want 1", memberships)
	}

	// The save transferred default status in the same transaction.
	var defaults int
	if err := db.QueryRow(`SELECT COUNT(*) FROM priorities WHERE is_default = true`).Scan(&defaults); err != nil {
		t.Fatalf("count defaults: %v", err)
	}
	if defaults != 1 {
		t.Fatalf("defaults = %d, want 1", defaults)
	}
}

// TestPriorityRepositoryEnforcesSingleDefault guards the audit finding that
// two concurrent saves could each become the default. The partial unique index
// makes the invariant hold across transactions, and Create clears the previous
// default before writing the new one.
func TestPriorityRepositoryEnforcesSingleDefault(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.DB
	repo := repository.NewPriorityRepository(db)

	if _, err := repo.Create(&models.Priority{Name: "First default", IsDefault: true}); err != nil {
		t.Fatalf("create first default: %v", err)
	}

	// A second default cannot be written directly; the partial unique index
	// keeps the invariant across transactions.
	if _, err := db.ExecWrite(`INSERT INTO priorities (name, is_default) VALUES ('Second default', true)`); err == nil {
		t.Fatal("expected the single-default unique index to reject a second default")
	} else if !database.IsUniqueConstraintError(err) {
		t.Fatalf("second default error = %v, want a unique constraint error", err)
	}

	// Create clears the previous default in the same transaction, so a normal
	// save still succeeds and leaves exactly one default.
	if _, err := repo.Create(&models.Priority{Name: "Replacement default", IsDefault: true}); err != nil {
		t.Fatalf("create replacement default: %v", err)
	}
	var defaults int
	if err := db.QueryRow(`SELECT COUNT(*) FROM priorities WHERE is_default = true`).Scan(&defaults); err != nil {
		t.Fatalf("count defaults: %v", err)
	}
	if defaults != 1 {
		t.Fatalf("defaults = %d, want 1", defaults)
	}
}

// TestIsPriorityAllowedInWorkspacePropagatesLookupError guards the audit
// finding that a failed workspace-assignment lookup was treated as an
// unrestricted catalog.
func TestIsPriorityAllowedInWorkspacePropagatesLookupError(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.DB

	var workspaceID int
	if err := db.QueryRowWrite(
		`INSERT INTO workspaces (name, key) VALUES ('Lookup error', 'LERR') RETURNING id`,
	).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	priorityID := testutils.InsertID(t, db, `INSERT INTO priorities (name) VALUES ('Lookup error priority')`)

	if _, err := db.ExecWrite(`DROP TABLE workspace_configuration_sets`); err != nil {
		t.Fatalf("drop workspace_configuration_sets: %v", err)
	}

	allowed, err := IsPriorityAllowedInWorkspace(db, workspaceID, priorityID)
	if err == nil {
		t.Fatalf("expected a lookup error, got allowed=%v err=nil", allowed)
	}
	if allowed {
		t.Fatal("a failed workspace lookup must not report the priority as allowed")
	}
}
