//go:build test

package repository

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestAssetSetInitializationUsesOwnedConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase()}
	repo := NewAssetRepository(db)
	id, err := repo.CreateSetAndInitialize(&models.AssetManagementSet{Name: "Owned", IsDefault: true}, 1)
	if err != nil {
		t.Fatalf("initialize set must reuse its transaction: %v", err)
	}
	var name, role string
	var isDefault bool
	if err := db.QueryRow(`SELECT s.name, s.is_default, r.name FROM asset_management_sets s JOIN user_asset_set_roles u ON u.set_id = s.id JOIN asset_roles r ON r.id = u.role_id WHERE s.id = ? AND u.user_id = 1`, id).Scan(&name, &isDefault, &role); err != nil {
		t.Fatal(err)
	}
	if name != "Owned" || !isDefault || role != "Administrator" {
		t.Fatalf("set = %q/%v/%q", name, isDefault, role)
	}
	var statuses int
	if err := db.QueryRow(`SELECT COUNT(*) FROM asset_statuses WHERE set_id = ?`, id).Scan(&statuses); err != nil || statuses != 4 {
		t.Fatalf("default statuses=%d error=%v", statuses, err)
	}
}
