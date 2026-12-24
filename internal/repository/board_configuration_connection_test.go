//go:build test

package repository

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestBoardConfigurationUpdateUsesOwnedConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase()}
	workspaceID := int(testutils.InsertID(t, tdb, `INSERT INTO workspaces (name, key) VALUES ('Board', 'BOARD')`))
	repo := NewBoardConfigurationRepository(db)
	configID, err := repo.Create(nil, &workspaceID, &models.BoardConfigurationRequest{
		Columns: []models.BoardColumnRequest{{Name: "Before", DisplayOrder: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	columns, err := repo.GetColumns(configID)
	if err != nil || len(columns) != 1 {
		t.Fatalf("initial columns = %+v, error = %v", columns, err)
	}
	days := 90
	if err := repo.Update(configID, &models.BoardConfigurationRequest{
		CompletedItemRetentionDays: &days,
		Columns:                    []models.BoardColumnRequest{{ID: &columns[0].ID, Name: "After", DisplayOrder: 1, StatusIDs: []int{1}}},
	}); err != nil {
		t.Fatalf("Update must reuse its transaction: %v", err)
	}
	config, err := repo.GetByID(configID)
	if err != nil || config.CompletedItemRetentionDays == nil || *config.CompletedItemRetentionDays != days {
		t.Fatalf("updated config = %+v, error = %v", config, err)
	}
	columns, err = repo.GetColumnsWithStatuses(configID)
	if err != nil || len(columns) != 1 || columns[0].Name != "After" || columns[0].DisplayOrder != 1 || len(columns[0].StatusIDs) != 1 || columns[0].StatusIDs[0] != 1 {
		t.Fatalf("updated columns = %+v, error = %v", columns, err)
	}
}
