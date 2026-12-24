//go:build test

package services

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
)

// Fail only permission queries; draft reads and writes still use the real DB.
type draftPermissionFailureDB struct{ database.Database }

func (db draftPermissionFailureDB) QueryRow(query string, args ...any) *sql.Row {
	if strings.Contains(query, "time_project_managers") {
		return db.Database.QueryRow("SELECT draft_permission_lookup_failure FROM time_projects")
	}
	return db.Database.QueryRow(query, args...)
}

func TestDraftMetadataPermissionFailuresFailClosed(t *testing.T) {
	for _, failure := range []string{"project", "workspace", "item"} {
		t.Run(failure, func(t *testing.T) {
			env := newTimerTestEnv(t)
			id, err := env.svc.draftRepo.CreateDraft(repository.CreateDraftInput{
				UserID: env.userID, ProjectID: &env.projectID, ItemID: &env.openItemID,
				WorkspaceID: &env.openWSID, Description: "Owned work", Source: "timer", NowUnix: 1000,
			})
			if err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "project":
				if _, err := env.db.ExecWrite("UPDATE time_projects SET customer_id = (SELECT id FROM customer_organisations WHERE builtin_key = 'no_customer') WHERE id = ?", env.projectID); err != nil {
					t.Fatal(err)
				}
				env.timePerm.db = draftPermissionFailureDB{env.db}
			case "workspace":
				env.svc.workspaceAccess = func(int, int) (bool, error) { return true, errors.New("permission lookup failed") }
			case "item":
				// The stored workspace stays visible, but the item has moved elsewhere.
				if _, err := env.db.ExecWrite("UPDATE items SET workspace_id = ?, workspace_item_number = (SELECT MAX(workspace_item_number) + 1 FROM items WHERE workspace_id = ?) WHERE id = ?", env.gatedWSID, env.gatedWSID, env.openItemID); err != nil {
					t.Fatal(err)
				}
			}
			assertRedacted := func(draft *models.TimeWorklogDraft) {
				t.Helper()
				if failure == "project" {
					if draft.ProjectName != "" || draft.CustomerName != "" || draft.CustomerBuiltin != "" {
						t.Errorf("project permission failure disclosed labels: %+v", draft)
					}
					if draft.ItemTitle == "" || draft.WorkspaceName == "" {
						t.Errorf("unrelated labels removed: %+v", draft)
					}
				} else {
					if draft.ItemTitle != "" {
						t.Errorf("inaccessible item disclosed: %+v", draft)
					}
					if failure == "workspace" && (draft.WorkspaceKey != "" || draft.WorkspaceName != "") {
						t.Errorf("workspace permission failure disclosed labels: %+v", draft)
					}
					if draft.ProjectName != "Project" || draft.CustomerName != "Acme" {
						t.Errorf("unrelated project labels removed: %+v", draft)
					}
				}
				if draft.ID != id || draft.Description != "Owned work" || draft.Version != 1 {
					t.Errorf("owned draft not preserved: %+v", draft)
				}
			}
			draft, err := env.svc.GetDraft(env.userID, id)
			if err != nil {
				t.Fatal(err)
			}
			assertRedacted(draft)
			drafts, err := env.svc.ListDrafts(env.userID)
			if err != nil {
				t.Fatal(err)
			}
			if len(drafts) != 1 {
				t.Fatalf("draft list length = %d", len(drafts))
			}
			assertRedacted(&drafts[0])
			stored, err := env.svc.draftRepo.GetDraft(id, env.userID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.ProjectName == "" || stored.ItemTitle == "" || stored.WorkspaceName == "" {
				t.Fatalf("read-time redaction changed stored associations: %+v", stored)
			}
		})
	}
}

func TestUpdateDraftProjectAuthorizationFailureDoesNotMutate(t *testing.T) {
	env := newTimerTestEnv(t)
	id := env.createDraft(t)
	env.timePerm.db = draftPermissionFailureDB{env.db}
	if _, err := env.svc.UpdateDraft(env.userID, id, 1, draftMutation(env.projectID)); err == nil || !strings.Contains(err.Error(), "error checking direct manager assignment") {
		t.Fatalf("UpdateDraft error = %v, want project permission lookup failure", err)
	}
	draft, err := env.svc.draftRepo.GetDraft(id, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	if draft.ProjectID != nil || draft.Version != 1 {
		t.Fatalf("failed authorization mutated draft: %+v", draft)
	}
}

func TestUpdateDraftAllowsInactiveAndAbsentProjects(t *testing.T) {
	env := newTimerTestEnv(t)
	id := env.createDraft(t)
	for version, projectID := range []int{env.inactiveProjID, 0, env.projectID} {
		draft, err := env.svc.UpdateDraft(env.userID, id, version+1, draftMutation(projectID))
		if err != nil {
			t.Fatalf("UpdateDraft project %d: %v", projectID, err)
		}
		if projectID == 0 {
			if draft.ProjectID != nil || draft.ProjectName != "" || draft.CustomerName != "" {
				t.Fatalf("projectless draft = %+v", draft)
			}
		} else if draft.ProjectID == nil || *draft.ProjectID != projectID || draft.ProjectName == "" || draft.CustomerName != "Acme" {
			t.Fatalf("authorized draft = %+v", draft)
		}
		if draft.Version != version+2 {
			t.Fatalf("version = %d, want %d", draft.Version, version+2)
		}
	}
}
