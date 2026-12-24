package tests

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/restapi"
)

type orphanIntakeFixture struct {
	server                                      *TestServer
	mailboxID, otherMailboxID, itemTypeID       int
	existingWorkspaceID, replacementWorkspaceID int
	deletedPortalID, replacementPortalID        int
}

func setupOrphanIntakeFixture(t *testing.T) orphanIntakeFixture {
	t.Helper()
	server, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	existingWorkspaceID, _ := CreateTestWorkspace(t, server, "Existing intake workspace", "OINA")
	replacementWorkspaceID, _ := CreateTestWorkspace(t, server, "Replacement intake workspace", "OINB")
	configSetID := GetDefaultConfigurationSet(t, server)
	itemTypeID := RequireItemTypeID(t, GetItemTypes(t, server, configSetID), "Task")
	for _, workspaceID := range []int{existingWorkspaceID, replacementWorkspaceID} {
		AssociateWorkspaceWithConfigSet(t, server, workspaceID, configSetID)
		LockDownWorkspace(t, server, workspaceID)
	}
	_, deletedPortalID := SetupPortalChannel(t, server, existingWorkspaceID)
	_, replacementPortalID := SetupPortalChannel(t, server, replacementWorkspaceID)
	deleted := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/channels/%d", deletedPortalID), nil)
	defer deleted.Body.Close()
	assertResponseStatusForBody(t, deleted, http.StatusNoContent)
	return orphanIntakeFixture{
		server: server, mailboxID: createMailboxChannel(t, server, "Orphan recovery mailbox"),
		otherMailboxID: createMailboxChannel(t, server, "Other mailbox"), itemTypeID: itemTypeID,
		existingWorkspaceID: existingWorkspaceID, replacementWorkspaceID: replacementWorkspaceID,
		deletedPortalID: deletedPortalID, replacementPortalID: replacementPortalID,
	}
}

func (f orphanIntakeFixture) createOrphan(t *testing.T, folder string) int {
	t.Helper()
	intakeID := createWorkspaceIntake(t, f.server, f.mailboxID, folder, f.existingWorkspaceID, f.itemTypeID)
	// Current portal deletion removes its intakes. Only this dangling reference
	// is written directly to reproduce the legacy corruption reported in #438;
	// all workspaces, channels, users and intakes are otherwise API-created.
	db := openTestDB(t, f.server)
	defer db.Close()
	result, err := db.Exec(`UPDATE intakes SET portal_channel_id = $1 WHERE id = $2`, f.deletedPortalID, intakeID)
	if err != nil {
		t.Fatalf("seed legacy dangling portal: %v", err)
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		t.Fatalf("seed legacy dangling portal affected %d rows, error %v", count, err)
	}
	return intakeID
}

func (f orphanIntakeFixture) actor(t *testing.T, name string, workspaceIDs []int, channelIDs []int) string {
	t.Helper()
	id, username, password := CreateTestUserWithCredentials(t, f.server, name, name+"@example.com")
	for _, workspaceID := range workspaceIDs {
		AssignWorkspaceRole(t, f.server, id, workspaceID, "Administrator")
	}
	for _, channelID := range channelIDs {
		resp := MakeAuthRequest(t, f.server, http.MethodPost, fmt.Sprintf("/channels/%d/managers", channelID), map[string]any{
			"manager_type": "user", "manager_ids": []int{id},
		})
		assertResponseStatusForBody(t, resp, http.StatusCreated)
		resp.Body.Close()
	}
	return CreateBearerTokenForUser(t, f.server, username, password)
}

func readRecoveryIntakes(t *testing.T, server *TestServer, mailboxID int) []models.Intake {
	t.Helper()
	resp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/channels/%d/intakes", mailboxID), nil)
	defer resp.Body.Close()
	assertResponseStatusForBody(t, resp, http.StatusOK)
	var intakes []models.Intake
	DecodeJSON(t, resp, &intakes)
	return intakes
}

func assertRecoveryError(t *testing.T, resp *http.Response, status int, code, message string) {
	t.Helper()
	defer resp.Body.Close()
	assertResponseStatusForBody(t, resp, status)
	var result restapi.ErrorResponse
	DecodeJSON(t, resp, &result)
	if result.Code != code || result.Error != message {
		t.Fatalf("error = (%q, %q), want (%q, %q)", result.Code, result.Error, code, message)
	}
}

func TestChannelIntakeOrphanedPortalRecovery(t *testing.T) {
	f := setupOrphanIntakeFixture(t)
	delegated := f.actor(t, "orphan_repair", []int{f.existingWorkspaceID, f.replacementWorkspaceID}, []int{f.mailboxID, f.replacementPortalID})
	for _, actor := range []struct{ name, token string }{{"system_admin", f.server.SessionCookie}, {"delegated_admin", delegated}} {
		for _, operation := range []string{"retarget", "detach", "delete"} {
			t.Run(actor.name+"/"+operation, func(t *testing.T) {
				folder := actor.name + "_" + operation
				intakeID := f.createOrphan(t, folder)
				path := fmt.Sprintf("/channels/%d/intakes/%d", f.mailboxID, intakeID)
				method := http.MethodPut
				payload := map[string]any{"folder": folder, "workspace_id": f.existingWorkspaceID, "item_type_id": f.itemTypeID}
				if operation == "retarget" {
					payload["workspace_id"] = f.replacementWorkspaceID
					payload["portal_channel_id"] = f.replacementPortalID
				}
				if operation == "delete" {
					method, payload = http.MethodDelete, nil
				}
				resp := MakeAuthRequestWithToken(t, f.server, actor.token, method, path, payload)
				defer resp.Body.Close()
				if operation == "delete" {
					assertResponseStatusForBody(t, resp, http.StatusNoContent)
					for _, intake := range readRecoveryIntakes(t, f.server, f.mailboxID) {
						if intake.ID == intakeID {
							t.Fatalf("deleted intake %d remains in the mailbox", intakeID)
						}
					}
					return
				}
				assertResponseStatusForBody(t, resp, http.StatusOK)
				var updated models.Intake
				DecodeJSON(t, resp, &updated)
				wantWorkspaceID := f.existingWorkspaceID
				var wantPortalID *int
				if operation == "retarget" {
					wantWorkspaceID, wantPortalID = f.replacementWorkspaceID, &f.replacementPortalID
				}
				if updated.ID != intakeID || updated.MailboxID != f.mailboxID || updated.Folder != folder || updated.WorkspaceID != wantWorkspaceID || !reflect.DeepEqual(updated.PortalChannelID, wantPortalID) || updated.ItemTypeID == nil || *updated.ItemTypeID != f.itemTypeID || updated.Status != models.IntakeStatusEnabled {
					t.Fatalf("updated intake = %#v, want repaired routing to workspace %d, portal %v", updated, wantWorkspaceID, wantPortalID)
				}
				assertIntakeWorkspace(t, f.server, f.mailboxID, intakeID, wantWorkspaceID)
				assertIntakePortal(t, f.server, f.mailboxID, intakeID, wantPortalID)
			})
		}
	}
}

func TestChannelIntakeOrphanedPortalRecoveryRequiresTargetPermissions(t *testing.T) {
	f := setupOrphanIntakeFixture(t)
	tests := []struct {
		name                 string
		workspaces, channels []int
		workspaceID          int
		portalID             *int
	}{
		{"existing_workspace_denied", []int{f.replacementWorkspaceID}, []int{f.mailboxID, f.replacementPortalID}, f.replacementWorkspaceID, &f.replacementPortalID},
		{"replacement_workspace_denied", []int{f.existingWorkspaceID}, []int{f.mailboxID, f.replacementPortalID}, f.replacementWorkspaceID, &f.replacementPortalID},
		{"replacement_portal_denied", []int{f.existingWorkspaceID, f.replacementWorkspaceID}, []int{f.mailboxID}, f.replacementWorkspaceID, &f.replacementPortalID},
		{"mailbox_denied", []int{f.existingWorkspaceID, f.replacementWorkspaceID}, []int{f.replacementPortalID}, f.replacementWorkspaceID, &f.replacementPortalID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			intakeID := f.createOrphan(t, tt.name)
			token := f.actor(t, tt.name, tt.workspaces, tt.channels)
			before := readRecoveryIntakes(t, f.server, f.mailboxID)
			resp := MakeAuthRequestWithToken(t, f.server, token, http.MethodPut, fmt.Sprintf("/channels/%d/intakes/%d", f.mailboxID, intakeID), map[string]any{
				"folder": tt.name, "workspace_id": tt.workspaceID, "item_type_id": f.itemTypeID, "portal_channel_id": tt.portalID,
			})
			message := "Insufficient permissions"
			if tt.name == "mailbox_denied" {
				message = "You must be a channel manager or administrator to modify this channel"
			}
			assertRecoveryError(t, resp, http.StatusForbidden, "INSUFFICIENT_PERMISSION", message)
			if after := readRecoveryIntakes(t, f.server, f.mailboxID); !reflect.DeepEqual(after, before) {
				t.Fatalf("denied update changed intakes: before=%#v after=%#v", before, after)
			}
		})
	}

	t.Run("delete_requires_existing_workspace", func(t *testing.T) {
		intakeID := f.createOrphan(t, "delete_denied")
		token := f.actor(t, "delete_denied", nil, []int{f.mailboxID})
		before := readRecoveryIntakes(t, f.server, f.mailboxID)
		resp := MakeAuthRequestWithToken(t, f.server, token, http.MethodDelete, fmt.Sprintf("/channels/%d/intakes/%d", f.mailboxID, intakeID), nil)
		assertRecoveryError(t, resp, http.StatusForbidden, "INSUFFICIENT_PERMISSION", "Insufficient permissions")
		if after := readRecoveryIntakes(t, f.server, f.mailboxID); !reflect.DeepEqual(after, before) {
			t.Fatal("denied delete changed the mailbox intakes")
		}
	})
}

func TestChannelIntakeOrphanedPortalRecoveryKeepsValidationAndOwnership(t *testing.T) {
	f := setupOrphanIntakeFixture(t)
	intakeID := f.createOrphan(t, "INBOX")
	before := readRecoveryIntakes(t, f.server, f.mailboxID)
	for name, portalID := range map[string]int{"deleted_portal": f.deletedPortalID, "wrong_type": f.otherMailboxID} {
		t.Run(name, func(t *testing.T) {
			resp := MakeAuthRequest(t, f.server, http.MethodPut, fmt.Sprintf("/channels/%d/intakes/%d", f.mailboxID, intakeID), map[string]any{
				"folder": "INBOX", "workspace_id": f.existingWorkspaceID, "item_type_id": f.itemTypeID, "portal_channel_id": portalID,
			})
			assertRecoveryError(t, resp, http.StatusBadRequest, "VALIDATION_FAILED", "invalid intake: portal_channel_id must reference an inbound portal channel")
		})
	}
	t.Run("create_rejects_deleted_portal", func(t *testing.T) {
		resp := MakeAuthRequest(t, f.server, http.MethodPost, fmt.Sprintf("/channels/%d/intakes", f.mailboxID), map[string]any{
			"folder": "InvalidNewIntake", "workspace_id": f.existingWorkspaceID, "item_type_id": f.itemTypeID, "portal_channel_id": f.deletedPortalID,
		})
		assertRecoveryError(t, resp, http.StatusBadRequest, "VALIDATION_FAILED", "invalid intake: portal_channel_id must reference an inbound portal channel")
	})
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run("wrong_mailbox_"+method, func(t *testing.T) {
			resp := MakeAuthRequest(t, f.server, method, fmt.Sprintf("/channels/%d/intakes/%d", f.otherMailboxID, intakeID), nil)
			defer resp.Body.Close()
			assertResponseStatusForBody(t, resp, http.StatusNotFound)
			var result struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			DecodeJSON(t, resp, &result)
			if result.Error.Code != "not_found" || result.Error.Message != "Resource not found" {
				t.Fatalf("wrong-mailbox denial = %#v, want not_found / Resource not found", result)
			}
		})
	}
	if after := readRecoveryIntakes(t, f.server, f.mailboxID); !reflect.DeepEqual(after, before) {
		t.Fatal("invalid repair changed the mailbox intakes")
	}
}

func TestChannelIntakeRecoveryStillRequiresExistingPortalManagement(t *testing.T) {
	f := setupOrphanIntakeFixture(t)
	_, livePortalID := SetupPortalChannel(t, f.server, f.existingWorkspaceID)
	resp := MakeAuthRequest(t, f.server, http.MethodPost, fmt.Sprintf("/channels/%d/intakes", f.mailboxID), map[string]any{
		"folder": "INBOX", "workspace_id": f.existingWorkspaceID, "item_type_id": f.itemTypeID, "portal_channel_id": livePortalID,
	})
	defer resp.Body.Close()
	assertResponseStatusForBody(t, resp, http.StatusCreated)
	var intake models.Intake
	DecodeJSON(t, resp, &intake)
	token := f.actor(t, "live_portal_denied", []int{f.existingWorkspaceID}, []int{f.mailboxID})
	before := readRecoveryIntakes(t, f.server, f.mailboxID)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			var payload map[string]any
			if method == http.MethodPut {
				payload = map[string]any{"folder": "INBOX", "workspace_id": f.existingWorkspaceID, "item_type_id": f.itemTypeID}
			}
			resp := MakeAuthRequestWithToken(t, f.server, token, method, fmt.Sprintf("/channels/%d/intakes/%d", f.mailboxID, intake.ID), payload)
			assertRecoveryError(t, resp, http.StatusForbidden, "INSUFFICIENT_PERMISSION", "Insufficient permissions")
			if after := readRecoveryIntakes(t, f.server, f.mailboxID); !reflect.DeepEqual(after, before) {
				t.Fatal("denied operation changed a live portal intake")
			}
		})
	}
}
