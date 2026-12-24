//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

// TestCreateItemResolvesTextPriorityByName is a regression test for the Jira
// importer creating items with an inverted priority. The legacy text mapper
// assumed priority IDs 1..4 were Low..Critical, but the seeded catalog is
// Critical..Low, so every imported text priority landed on its opposite.
func TestCreateItemResolvesTextPriorityByName(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)

	cases := []struct {
		text string
		name string
	}{
		{"Critical", "Critical"},
		{"High", "High"},
		{"Medium", "Medium"},
		{"Low", "Low"},
		{"urgent", "Critical"},
	}

	for _, tc := range cases {
		t.Run(tc.text, func(t *testing.T) {
			var wantID int
			if err := tdb.QueryRow(`SELECT id FROM priorities WHERE name = ?`, tc.name).Scan(&wantID); err != nil {
				t.Fatalf("resolve expected priority %q: %v", tc.name, err)
			}

			itemID, err := CreateItem(tdb.GetDatabase(), ItemCreationParams{
				WorkspaceID: data.WorkspaceID,
				Title:       "Priority " + tc.text,
				StatusID:    &data.StatusID,
				Priority:    tc.text,
				CreatorID:   &data.UserID,
			})
			if err != nil {
				t.Fatalf("CreateItem() error = %v", err)
			}

			var gotID int
			if err := tdb.QueryRow(`SELECT priority_id FROM items WHERE id = ?`, itemID).Scan(&gotID); err != nil {
				t.Fatalf("read persisted priority: %v", err)
			}
			if gotID != wantID {
				t.Fatalf("persisted priority_id = %d, want %d for text %q", gotID, wantID, tc.text)
			}
		})
	}
}

// TestCreateItemUnknownTextPriorityFallsBackToDefault verifies an unmapped text
// priority still produces an item using the workspace default.
func TestCreateItemUnknownTextPriorityFallsBackToDefault(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)

	itemID, err := CreateItem(tdb.GetDatabase(), ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Unknown priority",
		StatusID:    &data.StatusID,
		Priority:    "not-a-priority",
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("CreateItem() error = %v", err)
	}

	var gotID int
	if err := tdb.QueryRow(`SELECT priority_id FROM items WHERE id = ?`, itemID).Scan(&gotID); err != nil {
		t.Fatalf("read persisted priority: %v", err)
	}
	if gotID != data.PriorityID {
		t.Fatalf("persisted priority_id = %d, want default %d", gotID, data.PriorityID)
	}
}
