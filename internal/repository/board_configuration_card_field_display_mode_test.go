//go:build test

package repository

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestBoardConfigurationRepositoryCardFieldDisplayMode(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	var workspaceID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO workspaces (name, key) VALUES ('Card field board', 'CFD') RETURNING id
	`).Scan(&workspaceID); err != nil {
		t.Fatalf("create workspace: %v", err)
	}

	repo := NewBoardConfigurationRepository(tdb.GetDatabase())
	cardFields := []models.ListColumn{
		{
			FieldIdentifier: "custom_field_12",
			FieldType:       "custom",
			DisplayOrder:    0,
			DisplayMode:     "avatar",
		},
	}
	configID, err := repo.Create(nil, &workspaceID, &models.BoardConfigurationRequest{
		Columns:    []models.BoardColumnRequest{},
		CardFields: cardFields,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	created, err := repo.GetByID(configID)
	if err != nil {
		t.Fatalf("GetByID after create: %v", err)
	}
	if len(created.CardFields) != 1 || created.CardFields[0].DisplayMode != "avatar" {
		t.Fatalf("card fields after create = %+v, want display_mode avatar", created.CardFields)
	}

	cardFields[0].DisplayMode = "text"
	if err := repo.Update(configID, &models.BoardConfigurationRequest{
		Columns:    []models.BoardColumnRequest{},
		CardFields: cardFields,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	updated, err := repo.GetByID(configID)
	if err != nil {
		t.Fatalf("GetByID after update: %v", err)
	}
	if len(updated.CardFields) != 1 || updated.CardFields[0].DisplayMode != "text" {
		t.Fatalf("card fields after update = %+v, want display_mode text", updated.CardFields)
	}
}
