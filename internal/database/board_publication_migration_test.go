//go:build test

package database_test

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestBoardPublicationUpgradePreservesURLsPoliciesAndPortalConfiguration(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	seed := tdb.SeedTestData(t)
	repo := repository.NewCollectionRepository(tdb.GetDatabase())
	slug := "existing-roadmap"
	board := models.Collection{Name: "Existing roadmap", QLQuery: "workspace_id = 1", IsPublic: true, PublicSlug: &slug}
	if err := repo.Create(&board, seed.UserID); err != nil {
		t.Fatal(err)
	}
	draft := models.Collection{Name: "Never published", PublicSlug: nil}
	if err := repo.Create(&draft, seed.UserID); err != nil {
		t.Fatal(err)
	}
	var channelID int
	config := `{"portal_slug":"legacy-help","portal_title":"Legacy portal","portal_registration_mode":"manual","portal_footer_columns":[{"title":"Terms"}]}`
	if err := tdb.QueryRowWrite(`INSERT INTO channels (name,type,direction,status,config) VALUES ('Legacy help','portal','inbound','enabled',?) RETURNING id`, config).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := tdb.ExecWrite(`INSERT INTO customer_resource_access (resource_kind,resource_id,mode,organisation_ids) VALUES ('board',?,'organisations','[]')`, board.ID); err != nil {
		t.Fatal(err)
	}
	// Model an installed pre-epic database, not a fresh schema with already-added columns.
	statements := []string{`DROP TABLE board_placements`}
	for _, column := range []string{"board_enabled", "board_standalone_enabled", "board_ever_published", "sharing_revision", "public_revoked_at", "public_revoked_by", "public_revoke_reason", "sharing_changed_at", "sharing_changed_by"} {
		statements = append(statements, `ALTER TABLE collections DROP COLUMN `+column)
	}
	statements = append(statements, `DELETE FROM schema_migrations WHERE version IN ('20261126_board_publication_governance','20261126_board_portal_placements')`)
	for _, statement := range statements {
		if _, err := tdb.ExecWrite(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{board.ID, draft.ID} {
		got, err := repo.GetModel(id)
		if err != nil {
			t.Fatal(err)
		}
		published := id == board.ID
		if got.IsPublic != published || got.BoardEnabled != published || got.BoardEverPublished != published || !got.BoardStandaloneEnabled || got.SharingRevision != 1 || got.SharingChangedAt != nil {
			t.Fatalf("upgraded collection=%+v", got)
		}
		if published && (got.PublicSlug == nil || *got.PublicSlug != slug) {
			t.Fatalf("URL changed=%+v", got)
		}
	}
	var mode, ids, restoredConfig string
	if err := tdb.QueryRow(`SELECT mode,organisation_ids FROM customer_resource_access WHERE resource_kind = 'board' AND resource_id = ?`, board.ID).Scan(&mode, &ids); err != nil {
		t.Fatal(err)
	}
	if mode != "organisations" || ids != "[]" {
		t.Fatalf("audience changed=%s/%s", mode, ids)
	}
	if err := tdb.QueryRow(`SELECT config FROM channels WHERE id = ?`, channelID).Scan(&restoredConfig); err != nil {
		t.Fatal(err)
	}
	if restoredConfig != config {
		t.Fatalf("portal configuration changed=%s", restoredConfig)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version IN ('20261126_board_publication_governance','20261126_board_portal_placements')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("migration stamps=%d want 2", count)
	}
}
