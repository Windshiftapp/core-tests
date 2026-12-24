//go:build test

package services

import (
	"errors"
	"fmt"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
)

func TestBoardGovernanceSystemAdminCanDisableAnotherOwnersBoard(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	var ownerID int
	if err := db.QueryRowWrite(`INSERT INTO users (email, username, first_name, last_name, is_active) VALUES ('board-owner@example.test', 'board-owner', 'Board', 'Owner', true) RETURNING id`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	// Repository-layer fixture: an inactive owner and invalid legacy scope must
	// not prevent an administrator from removing external exposure.
	slug := "governance-owner-board"
	collection := models.Collection{Name: "Owned board", QLQuery: "invalid legacy query", IsPublic: true, PublicSlug: &slug}
	if err := service.repository.Create(&collection, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`UPDATE users SET is_active = false WHERE id = ?`, ownerID); err != nil {
		t.Fatal(err)
	}
	updated, err := service.UpdateSharing(AuditActor{UserID: seed.UserID}, collection.ID, CollectionSharingUpdate{IsPublic: false, PublicSlug: &slug})
	if err != nil {
		t.Fatalf("system administrator disable: %v", err)
	}
	if updated.IsPublic || updated.CreatedBy == nil || *updated.CreatedBy != ownerID || updated.PublicSlug == nil || *updated.PublicSlug != slug {
		t.Fatalf("disable changed source ownership or URL: %+v", updated)
	}
}

func TestBoardGovernanceAtomicAudienceAndStaleRevision(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID, Username: "board-admin"}
	collection, err := service.Create(actor, models.Collection{Name: "Atomic board", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	current, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	slug := "atomic-audience"
	input := BoardSharingSave{Revision: current.Revision, Enabled: true, StandaloneEnabled: true, Slug: &slug,
		Policy: models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{}}}
	saved, err := service.SaveBoardSharing(actor, collection.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Enabled || !saved.StandaloneEnabled || saved.Policy.Mode != "organisations" || len(saved.Policy.OrganisationIDs) != 0 || saved.Revision != input.Revision+1 {
		t.Fatalf("saved sharing = %+v", saved)
	}
	input.Policy.Mode = "public"
	if _, err := service.SaveBoardSharing(actor, collection.ID, input); !errors.Is(err, ErrCollectionConflict) {
		t.Fatalf("stale save error = %v", err)
	}
	reloaded, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Policy.Mode != "organisations" || reloaded.Revision != saved.Revision {
		t.Fatalf("stale save overwrote policy: %+v", reloaded)
	}
	history, err := service.BoardSharingHistory(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].ActorName != "board-admin" || history[0].Action != "collection.sharing_update" {
		t.Fatalf("history = %+v", history)
	}
	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE resource_type = 'collection' AND resource_id = ? AND action_type = 'collection.sharing_update'`, collection.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("generic audit rows = %d, want 1", auditCount)
	}
}

func TestBoardGovernanceLegacyCollectionUpdateSeparatesSharingHistoryFromMetadata(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID, Username: "legacy-editor"}
	collection, err := service.Create(actor, models.Collection{Name: "Legacy editor", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	slug := "legacy-editor"
	if _, err := service.Update(actor, collection.ID, CollectionUpdate{IsPublicSet: true, IsPublic: true, PublicSlugSet: true, PublicSlug: &slug}); err != nil {
		t.Fatal(err)
	}
	shared, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if shared.ChangedAt == nil || shared.ChangedBy == nil || *shared.ChangedBy != seed.UserID {
		t.Fatalf("missing sharing provenance=%+v", shared)
	}
	if _, err := service.Update(actor, collection.ID, CollectionUpdate{NameSet: true, Name: "Renamed source", PublicMilestoneSwimlanesSet: true, PublicMilestoneSwimlanes: false}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ChangedAt == nil || *reloaded.ChangedAt != *shared.ChangedAt {
		t.Fatalf("unrelated rename changed sharing time=%+v", reloaded)
	}
	history, err := service.BoardSharingHistory(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].ActorName != "legacy-editor" {
		t.Fatalf("legacy sharing audit=%+v", history)
	}
}

func TestBoardGovernanceAuditFailureRollsBackPublicationAndPolicy(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID}
	collection, err := service.Create(actor, models.Collection{Name: "Rollback board", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	current, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if database.IsPostgresDriver(db.GetDriverName()) {
		_, err = db.ExecWrite(`CREATE FUNCTION reject_board_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action_type = 'collection.sharing_update' THEN RAISE EXCEPTION 'audit unavailable'; END IF; RETURN NEW; END; $$; CREATE TRIGGER reject_board_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION reject_board_audit()`)
		t.Cleanup(func() {
			_, _ = db.ExecWrite(`DROP TRIGGER IF EXISTS reject_board_audit ON audit_logs; DROP FUNCTION IF EXISTS reject_board_audit()`)
		})
	} else {
		_, err = db.ExecWrite(`CREATE TRIGGER reject_board_audit BEFORE INSERT ON audit_logs WHEN NEW.action_type = 'collection.sharing_update' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END`)
		t.Cleanup(func() { _, _ = db.ExecWrite(`DROP TRIGGER IF EXISTS reject_board_audit`) })
	}
	if err != nil {
		t.Fatal(err)
	}
	slug := "rollback-audience"
	_, err = service.SaveBoardSharing(actor, collection.ID, BoardSharingSave{Revision: current.Revision, Enabled: true, StandaloneEnabled: true, Slug: &slug, Policy: models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{}}})
	if err == nil {
		t.Fatal("save succeeded despite audit failure")
	}
	reloaded, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Enabled || reloaded.Slug != nil || reloaded.Policy.Mode != "public" || reloaded.Revision != current.Revision {
		t.Fatalf("failed save mutated sharing: %+v", reloaded)
	}
	if _, err := service.Create(actor, models.Collection{Name: "Audit-blocked creation", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID), IsPublic: true, PublicSlug: &slug}); err == nil {
		t.Fatal("public creation succeeded despite audit failure")
	}
	var created int
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE name = 'Audit-blocked creation'`).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Fatal("failed initial publication leaked a collection")
	}
}

func TestBoardGovernanceRevokeAndUnlockNeverRepublish(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID, Username: "governor"}
	notices := &boardRevokeNoticeSink{}
	service.WithSharingNotifications(notices)
	slug := "revoke-lifecycle"
	collection, err := service.Create(actor, models.Collection{Name: "Revoked board", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID), IsPublic: true, PublicSlug: &slug})
	if err != nil {
		t.Fatal(err)
	}
	current, err := service.GetBoardSharing(seed.UserID, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RevokeBoardSharing(actor, collection.ID, current.Revision, " ", false); err == nil {
		t.Fatal("empty revoke reason accepted")
	}
	revoked, err := service.RevokeBoardSharing(actor, collection.ID, current.Revision, "Compliance review", false)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Enabled || revoked.RevokedAt == nil || revoked.RevokeReason != "Compliance review" {
		t.Fatalf("revoke = %+v", revoked)
	}
	repeated, err := service.RevokeBoardSharing(actor, collection.ID, current.Revision, "Compliance review", false)
	if err != nil || repeated.Revision != revoked.Revision {
		t.Fatalf("idempotent revoke = %+v, %v", repeated, err)
	}
	if len(notices.items) != 1 || notices.items[0].UserID != seed.UserID || notices.items[0].Message != "governor revoked sharing for Revoked board: Compliance review" || notices.items[0].ActionURL != fmt.Sprintf("/collections/%d", collection.ID) {
		t.Fatalf("owner notices = %+v", notices.items)
	}
	_, err = service.SaveBoardSharing(actor, collection.ID, BoardSharingSave{Revision: revoked.Revision, Enabled: true, StandaloneEnabled: true, Slug: &slug, Policy: revoked.Policy})
	var validation *CollectionValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("locked publish error = %v", err)
	}
	unlocked, err := service.RevokeBoardSharing(actor, collection.ID, revoked.Revision, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.Enabled || unlocked.RevokedAt != nil || unlocked.RevokeReason != "" {
		t.Fatalf("unlock republished: %+v", unlocked)
	}
	stored, err := service.repository.GetModel(collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.IsPublic || !stored.BoardEverPublished || stored.PublicSlug == nil || *stored.PublicSlug != slug {
		t.Fatalf("unlocked collection = %+v", stored)
	}
}

type boardRevokeNoticeSink struct{ items []models.Notification }

func (sink *boardRevokeNoticeSink) CreateNotification(notification models.Notification) (models.Notification, error) {
	sink.items = append(sink.items, notification)
	return notification, nil
}

func TestBoardGovernanceDeletingRevokingAdministratorDoesNotClearLock(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID}
	slug := "persistent-revoke-lock"
	collection, err := service.Create(actor, models.Collection{Name: "Locked", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID), IsPublic: true, PublicSlug: &slug})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RevokeBoardSharing(actor, collection.ID, collection.SharingRevision, "Keep offline", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`DELETE FROM users WHERE id = ?`, seed.UserID); err != nil {
		t.Fatal(err)
	}
	stored, err := service.repository.GetModel(collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PublicRevokedAt == nil || stored.PublicRevokedBy != nil || stored.PublicRevokeReason != "Keep offline" || stored.IsPublic || stored.BoardEnabled {
		t.Fatalf("administrator deletion cleared or bypassed lock: %+v", stored)
	}
}

func TestBoardGovernancePublishingPermissionDoesNotGrantCrossOwnerSharing(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, false)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	grantPublicBoardManage(t, db, seed.UserID)
	if err := permissions.InvalidateUserCache(seed.UserID); err != nil {
		t.Fatal(err)
	}
	var ownerID int
	if err := db.QueryRowWrite(`INSERT INTO users (email, username, first_name, last_name, is_active) VALUES ('other-owner@example.test', 'other-owner', 'Other', 'Owner', true) RETURNING id`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	slug := "other-owner-board"
	collection := models.Collection{Name: "Other board", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID), IsPublic: true, PublicSlug: &slug}
	if err := service.repository.Create(&collection, ownerID); err != nil {
		t.Fatal(err)
	}
	_, err := service.UpdateSharing(AuditActor{UserID: seed.UserID}, collection.ID, CollectionSharingUpdate{IsPublic: false, PublicSlug: &slug})
	if !errors.Is(err, ErrCollectionForbidden) {
		t.Fatalf("cross-owner update error = %v, want ErrCollectionForbidden", err)
	}
	stored, err := service.repository.GetModel(collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.IsPublic || stored.CreatedBy == nil || *stored.CreatedBy != ownerID {
		t.Fatalf("denied update modified collection: %+v", stored)
	}
}

func TestBoardGovernanceRevokeStillWorksWithADeletedAudienceOrganisation(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID}
	collection, err := service.Create(actor, models.Collection{Name: "Retained audience", QLQuery: fmt.Sprintf("workspace_id = %d", seed.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	var organisationID int
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name,email) VALUES ('Retired audience','') RETURNING id`).Scan(&organisationID); err != nil {
		t.Fatal(err)
	}
	slug := "retained-audience"
	shared, err := service.SaveBoardSharing(actor, collection.ID, BoardSharingSave{Revision: collection.SharingRevision, Enabled: true, StandaloneEnabled: true, Slug: &slug, Policy: models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{organisationID}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`DELETE FROM customer_organisations WHERE id = ?`, organisationID); err != nil {
		t.Fatal(err)
	}
	revoked, err := service.RevokeBoardSharing(actor, collection.ID, shared.Revision, "Audience was retired", false)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Enabled || revoked.RevokedAt == nil {
		t.Fatalf("deleted audience prevented exposure removal: %+v", revoked)
	}
}
