//go:build test

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
)

func TestBoardPlacementPortalManagerCanNarrowButCannotBroadenOrPublishSource(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	ctx := context.Background()
	actor := AuditActor{UserID: seed.UserID}
	collection, err := service.Create(actor, models.Collection{Name: "Canonical source", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`UPDATE collections SET board_enabled = true, board_ever_published = true WHERE id = ?`, collection.ID); err != nil {
		t.Fatal(err)
	}
	var channelID, managerID int
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction, status, config) VALUES ('Managed portal', 'portal', 'inbound', 'enabled', '{}') RETURNING id`).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO users (username, email, first_name, last_name, is_active) VALUES ('placement-manager', 'placement-manager@example.test', 'Portal', 'Manager', true) RETURNING id`).Scan(&managerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO channel_managers (channel_id, manager_type, manager_id, added_by) VALUES (?, 'user', ?, ?)`, channelID, managerID, seed.UserID); err != nil {
		t.Fatal(err)
	}
	ids := []int{}
	for _, name := range []string{"Organisation A", "Organisation B"} {
		var id int
		if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name, email) VALUES (?, '') RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	created, err := service.SaveBoardPlacement(ctx, actor, channelID, "", models.BoardPlacement{CollectionID: collection.ID, Label: "Roadmap", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: ids}})
	if err != nil {
		t.Fatal(err)
	}
	manager := AuditActor{UserID: managerID}
	narrow := *created
	narrow.Policy.OrganisationIDs = ids[:1]
	narrow.Label = "Customer roadmap"
	saved, err := service.SaveBoardPlacement(ctx, manager, channelID, created.ID, narrow)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 2 || saved.Label != "Customer roadmap" || !reflect.DeepEqual(saved.Policy.OrganisationIDs, ids[:1]) {
		t.Fatalf("narrowed placement=%+v", saved)
	}
	broader := *saved
	broader.Policy = models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}
	if _, err := service.SaveBoardPlacement(ctx, manager, channelID, saved.ID, broader); !errors.Is(err, ErrCollectionForbidden) {
		t.Fatalf("broaden error=%v", err)
	}
	if _, err := service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: collection.ID, Label: "Not owned", Policy: broader.Policy}); !errors.Is(err, ErrCollectionForbidden) {
		t.Fatalf("unauthorized link error=%v", err)
	}
	rows, err := service.ListBoardPlacements(ctx, managerID, channelID)
	if err != nil || len(rows) != 1 || rows[0].Revision != 2 || rows[0].Policy.Mode != "organisations" || !reflect.DeepEqual(rows[0].Policy.OrganisationIDs, ids[:1]) {
		t.Fatalf("denied writes mutated placement: %+v, %v", rows, err)
	}
	if err := service.DeleteBoardPlacement(ctx, manager, channelID, saved.ID, saved.Revision); err != nil {
		t.Fatal(err)
	}
	stored, err := service.repository.GetModel(collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.IsPublic || !stored.BoardEnabled || !stored.BoardEverPublished || !stored.BoardStandaloneEnabled || stored.Name != "Canonical source" {
		t.Fatalf("link/unlink changed source=%+v", stored)
	}
	if _, err := service.SaveBoardPlacement(ctx, actor, channelID, "", models.BoardPlacement{CollectionID: collection.ID, Label: "Relinked", Enabled: true, Policy: broader.Policy}); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(actor, collection.ID); err != nil {
		t.Fatal(err)
	}
	var references, auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM board_placements WHERE collection_id = ?`, collection.ID).Scan(&references); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE resource_type = 'collection' AND resource_id = ? AND action_type IN ('collection.placement_update','collection.placement_remove')`, collection.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if references != 0 || auditCount != 4 {
		t.Fatalf("source deletion references=%d audit events=%d", references, auditCount)
	}
}

func TestPortalExperienceLayoutRoundTripPreservesAccessAndBranding(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	ctx := context.Background()
	actor := AuditActor{UserID: seed.UserID}
	config := fmt.Sprintf(`{"portal_slug":"retained-portal","portal_workspace_ids":[%d],"portal_registration_mode":"manual","portal_allowed_domains":["example.test"],"portal_gradient":17,"portal_logo_url":"/retained-logo.png","portal_footer_columns":[{"title":"Links","links":[]}],"unknown_future_setting":{"retain":true}}`, seed.WorkspaceID)
	var channelID int
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction, status, config) VALUES ('Retained portal', 'portal', 'inbound', 'enabled', ?) RETURNING id`, config).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	current, err := service.GetPortalExperienceSettings(ctx, seed.UserID, channelID)
	if err != nil {
		t.Fatal(err)
	}
	compact := *current
	compact.Presentation = "compact"
	compact.Navigation = []string{"requests", "knowledge-base"}
	compact.DefaultModule = "requests"
	saved, err := service.SavePortalExperienceSettings(ctx, actor, channelID, compact)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SavePortalExperienceSettings(ctx, actor, channelID, compact); !errors.Is(err, ErrCollectionConflict) {
		t.Fatalf("stale settings save=%v", err)
	}
	classic := *saved
	classic.Presentation = "classic"
	if _, err := service.SavePortalExperienceSettings(ctx, actor, channelID, classic); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := db.QueryRow(`SELECT config FROM channels WHERE id = ?`, channelID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var original, restored map[string]any
	if err := json.Unmarshal([]byte(config), &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &restored); err != nil {
		t.Fatal(err)
	}
	for key, expected := range original {
		if !reflect.DeepEqual(restored[key], expected) {
			t.Errorf("layout switch changed %s: got %#v want %#v", key, restored[key], expected)
		}
	}
	reloaded, err := service.GetPortalExperienceSettings(ctx, seed.UserID, channelID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Presentation != "classic" || !reflect.DeepEqual(reloaded.Navigation, compact.Navigation) || reloaded.DefaultModule != "requests" {
		t.Fatalf("restored settings=%+v", reloaded)
	}
}

type pausedBoardAvailability struct{}

func (pausedBoardAvailability) PublicBoardsEnabled() bool { return false }

func TestBoardPlacementCandidatesMatchSaveEligibility(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	ctx := context.Background()
	admin := AuditActor{UserID: seed.UserID}

	var channelID, managerID int
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction, status, config) VALUES ('Candidate portal', 'portal', 'inbound', 'enabled', '{}') RETURNING id`).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO users (username, email, first_name, last_name, is_active) VALUES ('candidate-manager', 'candidate-manager@example.test', 'Candidate', 'Manager', true) RETURNING id`).Scan(&managerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO channel_managers (channel_id, manager_type, manager_id, added_by) VALUES (?, 'user', ?, ?)`, channelID, managerID, seed.UserID); err != nil {
		t.Fatal(err)
	}
	permissionRepo := repository.NewPermissionRepository(db)
	allPermissions, err := permissionRepo.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, permission := range allPermissions {
		if permission.PermissionKey == models.PermissionPublicBoardManage {
			if err := permissionRepo.GrantGlobalToUser(managerID, permission.ID, seed.UserID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := permissions.InvalidateUserCache(managerID); err != nil {
		t.Fatal(err)
	}
	manager := AuditActor{UserID: managerID}

	create := func(actor AuditActor, name string) *models.Collection {
		t.Helper()
		collection, err := service.Create(actor, models.Collection{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return collection
	}
	publish := func(id int) {
		t.Helper()
		if _, err := db.ExecWrite(`UPDATE collections SET is_private = false, board_enabled = true, board_ever_published = true WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	assertStatus := func(err error, status int) {
		t.Helper()
		var serviceError *ServiceError
		if !errors.As(err, &serviceError) || serviceError.StatusCode != status {
			t.Fatalf("error=%v, want service status %d", err, status)
		}
	}
	candidateIDs := func(page BoardPlacementCandidatePage) []int {
		ids := make([]int, 0, len(page.Items))
		for _, item := range page.Items {
			ids = append(ids, item.CollectionID)
		}
		return ids
	}

	owned := create(manager, "Manager roadmap")
	publish(owned.ID)
	unpublished := create(manager, "Manager draft")
	privateBoard := create(manager, "Manager private")
	publish(privateBoard.ID)
	if _, err := db.ExecWrite(`UPDATE collections SET is_private = true WHERE id = ?`, privateBoard.ID); err != nil {
		t.Fatal(err)
	}
	revoked := create(manager, "Manager revoked")
	publish(revoked.ID)
	if _, err := db.ExecWrite(`UPDATE collections SET public_revoked_at = '2026-01-01T00:00:00Z' WHERE id = ?`, revoked.ID); err != nil {
		t.Fatal(err)
	}
	otherOwner := create(admin, "Admin roadmap")
	publish(otherOwner.ID)

	page, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !page.InstanceEnabled || page.Total != 1 || !reflect.DeepEqual(candidateIDs(page), []int{owned.ID}) {
		t.Fatalf("manager candidates=%+v", page)
	}
	candidate := page.Items[0]
	if candidate.Name != "Manager roadmap" || candidate.WorkspaceName != "" || candidate.OwnerName != "Candidate Manager" {
		t.Fatalf("candidate presentation=%+v", candidate)
	}
	matches, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "roadmap", 10, 0)
	if err != nil || matches.Total != 1 || !reflect.DeepEqual(candidateIDs(matches), []int{owned.ID}) {
		t.Fatalf("search candidates=%+v, %v", matches, err)
	}
	missing, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "no such board", 10, 0)
	if err != nil || missing.Total != 0 || len(missing.Items) != 0 {
		t.Fatalf("empty search=%+v, %v", missing, err)
	}

	placement, err := service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: owned.ID, Label: "Roadmap", Enabled: true, Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	if err != nil {
		t.Fatal(err)
	}
	afterLink, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "", 10, 0)
	if err != nil || afterLink.Total != 0 {
		t.Fatalf("linked board still offered=%+v, %v", afterLink, err)
	}
	_, err = service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: owned.ID, Label: "Duplicate", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	assertStatus(err, http.StatusConflict)
	_, err = service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: unpublished.ID, Label: "Draft", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	assertStatus(err, http.StatusConflict)
	_, err = service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: privateBoard.ID, Label: "Private", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	assertStatus(err, http.StatusConflict)
	_, err = service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: revoked.ID, Label: "Revoked", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	assertStatus(err, http.StatusConflict)
	if _, err := service.SaveBoardPlacement(ctx, manager, channelID, "", models.BoardPlacement{CollectionID: otherOwner.ID, Label: "Other owner", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}}); !errors.Is(err, ErrCollectionForbidden) {
		t.Fatalf("cross-owner link error=%v", err)
	}

	adminPage, err := service.ListBoardPlacementCandidates(ctx, seed.UserID, channelID, "", 10, 0)
	if err != nil || adminPage.Total != 1 || !reflect.DeepEqual(candidateIDs(adminPage), []int{otherOwner.ID}) {
		t.Fatalf("system admin candidates=%+v, %v", adminPage, err)
	}
	wildcard := create(manager, "Q_1-wildcard")
	publish(wildcard.ID)
	wildcardOther := create(manager, "QA1-wildcard")
	publish(wildcardOther.ID)
	literal, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "q_1-wildcard", 10, 0)
	if err != nil || literal.Total != 1 || !reflect.DeepEqual(candidateIDs(literal), []int{wildcard.ID}) {
		t.Fatalf("literal wildcard search=%+v, %v", literal, err)
	}
	accented := create(manager, "Équipe roadmap")
	publish(accented.ID)
	for _, term := range []string{"Équipe roadmap", "équipe roadmap"} {
		matched, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, term, 10, 0)
		if err != nil || matched.Total != 1 || !reflect.DeepEqual(candidateIDs(matched), []int{accented.ID}) {
			t.Fatalf("accented search %q=%+v, %v", term, matched, err)
		}
	}
	greek := create(manager, "Οδηγός")
	publish(greek.ID)
	for _, term := range []string{"Οδηγός", "ΟΔΗΓΌΣ"} {
		matched, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, term, 10, 0)
		if err != nil || matched.Total != 1 || !reflect.DeepEqual(candidateIDs(matched), []int{greek.ID}) {
			t.Fatalf("folded search %q=%+v, %v", term, matched, err)
		}
	}
	sluggish := create(manager, "Release Planning")
	publish(sluggish.ID)
	if _, err := db.ExecWrite(`UPDATE collections SET public_slug = 'wi2598-release-slug' WHERE id = ?`, sluggish.ID); err != nil {
		t.Fatal(err)
	}
	slugMatches, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "wi2598-release-slug", 10, 0)
	if err != nil || slugMatches.Total != 1 || !reflect.DeepEqual(candidateIDs(slugMatches), []int{sluggish.ID}) {
		t.Fatalf("slug search=%+v, %v", slugMatches, err)
	}
	if _, err := service.Update(manager, sluggish.ID, CollectionUpdate{NameSet: true, Name: "Renamed Release Planning"}); err != nil {
		t.Fatal(err)
	}
	renamed, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "renamed release planning", 10, 0)
	if err != nil || renamed.Total != 1 || !reflect.DeepEqual(candidateIDs(renamed), []int{sluggish.ID}) {
		t.Fatalf("renamed search=%+v, %v", renamed, err)
	}
	for _, name := range []string{"Page Alpha", "Page Beta", "Page Gamma"} {
		publish(create(manager, name).ID)
	}
	firstPage, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "Page", 2, 0)
	if err != nil || firstPage.Total != 3 || len(firstPage.Items) != 2 || firstPage.Items[0].Name != "Page Alpha" || firstPage.Items[1].Name != "Page Beta" {
		t.Fatalf("first page=%+v, %v", firstPage, err)
	}
	secondPage, err := service.ListBoardPlacementCandidates(ctx, managerID, channelID, "Page", 2, 2)
	if err != nil || secondPage.Total != 3 || len(secondPage.Items) != 1 || secondPage.Items[0].Name != "Page Gamma" {
		t.Fatalf("second page=%+v, %v", secondPage, err)
	}

	if _, err := db.ExecWrite(`UPDATE collections SET board_enabled = false WHERE id = ?`, owned.ID); err != nil {
		t.Fatal(err)
	}
	linked, err := service.ListBoardPlacements(ctx, managerID, channelID)
	if err != nil {
		t.Fatal(err)
	}
	if len(linked) != 1 || linked[0].UnavailableReason == "" || linked[0].SourceName != "Manager roadmap" || linked[0].OwnerName != "Candidate Manager" {
		t.Fatalf("unavailable linked placement=%+v", linked)
	}

	paused := NewCollectionApplicationService(db, permissions, pausedBoardAvailability{})
	pausedPage, err := paused.ListBoardPlacementCandidates(ctx, seed.UserID, channelID, "", 10, 0)
	if err != nil || pausedPage.InstanceEnabled || pausedPage.Total != 0 || len(pausedPage.Items) != 0 {
		t.Fatalf("paused candidates=%+v, %v", pausedPage, err)
	}
	_, err = paused.SaveBoardPlacement(ctx, admin, channelID, "", models.BoardPlacement{CollectionID: otherOwner.ID, Label: "Paused", Policy: models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}})
	assertStatus(err, http.StatusConflict)
	_ = placement
}
