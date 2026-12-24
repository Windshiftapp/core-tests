//go:build test

package services

import (
	"context"
	"fmt"
	"testing"

	"windshift/internal/models"
)

func TestBoardGovernanceInventoryIncludesEffectiveLocationsAndRetainsDisabledHistory(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID, Username: "governor"}
	slug := "inventory-roadmap"
	board, err := service.Create(actor, models.Collection{Name: "Inventory roadmap", WorkspaceID: &seed.WorkspaceID, QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID), IsPublic: true, PublicSlug: &slug})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(actor, models.Collection{Name: "Not published"}); err != nil {
		t.Fatal(err)
	}
	var channelID, orgID int
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name,email) VALUES ('Customer organisation','') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO channels (name,type,direction,status,config) VALUES ('Customer help','portal','inbound','enabled','{"portal_slug":"customer-help"}') RETURNING id`).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	placement, err := service.SaveBoardPlacement(context.Background(), actor, channelID, "", models.BoardPlacement{CollectionID: board.ID, Label: "Roadmap", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{orgID}}})
	if err != nil {
		t.Fatal(err)
	}
	rows, total, err := service.ListBoardPublications(seed.UserID, BoardPublicationFilter{Limit: 1, WorkspaceID: &seed.WorkspaceID, Query: "roadmap"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("inventory=%+v total=%d", rows, total)
	}
	item := rows[0]
	if item.WorkspaceName == "" || item.OwnerName == "" || item.OwnerActive == nil || !*item.OwnerActive || item.ChangedAt == nil || len(item.Locations) != 2 {
		t.Fatalf("metadata=%+v", item)
	}
	if item.Locations[0].EffectivePolicy.Mode != "public" || item.Locations[1].EffectivePolicy.Mode != "organisations" || len(item.Organizations) != 1 || item.Organizations[0].Name != "Customer organisation" {
		t.Fatalf("effective audience=%+v", item)
	}
	if item.Locations[1].URL != "/portal/customer-help/boards/"+placement.ID {
		t.Fatalf("location=%+v", item.Locations[1])
	}
	if _, err := service.SaveBoardSharing(actor, board.ID, BoardSharingSave{Revision: item.Revision, Enabled: false, StandaloneEnabled: true, Slug: &slug, Policy: item.Policy}); err != nil {
		t.Fatal(err)
	}
	rows, total, err = service.ListBoardPublications(seed.UserID, BoardPublicationFilter{Limit: 10, State: "disabled", OwnerID: &seed.UserID})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ChangedAt == nil || rows[0].ChangedByName == "" || rows[0].Locations[0].Enabled || rows[0].Locations[1].Enabled {
		t.Fatalf("retained disabled inventory=%+v", rows)
	}
	rows, total, err = service.ListBoardPublications(seed.UserID, BoardPublicationFilter{Limit: 10, Global: true})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("global filter=%+v,%d,%v", rows, total, err)
	}
}
