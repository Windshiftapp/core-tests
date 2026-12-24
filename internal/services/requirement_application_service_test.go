//go:build test

package services

import (
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"windshift/internal/database"
	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
)

type requirementApplicationFixture struct {
	db      database.Database
	app     *RequirementApplicationService
	reqs    *RequirementService
	pages   *PageService
	adminID int
	viewer  int
	wsID    int
}

func newRequirementApplicationFixture(t *testing.T) *requirementApplicationFixture {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "requirements-app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO users (id, email, username, first_name, last_name) VALUES
		(1, 'admin@example.test', 'admin', 'Admin', 'User'),
		(2, 'viewer@example.test', 'viewer', 'View', 'Only')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO workspaces (id, name, key) VALUES (1, 'CRM', 'CRM')`); err != nil {
		t.Fatal(err)
	}
	grantSystemAdmin(t, db, 1)
	assignWorkspaceRole(t, db, 2, 1, "Viewer")

	enableRequirements(t, db, 1)
	pages := NewPageService(db)
	permService, err := NewPermissionService(db, PermissionCacheConfig{})
	if err != nil {
		t.Fatal(err)
	}
	pageAuth := NewPagePermissionService(db, permService)
	reqs := NewRequirementService(db, pages)
	app := NewRequirementApplicationService(
		reqs,
		pages,
		NewPageApplicationService(pages, pageAuth),
		pageAuth,
		repository.NewWorkspaceRepository(db),
		logger.NewAuditor(db),
	)
	return &requirementApplicationFixture{db: db, app: app, reqs: reqs, pages: pages, adminID: 1, viewer: 2, wsID: 1}
}

func enableRequirements(t *testing.T, db database.Database, workspaceID int) {
	t.Helper()
	views := []string{"pages", "requirements"}
	_, err := repository.NewBoardConfigurationRepository(db).Create(nil, &workspaceID, &models.BoardConfigurationRequest{
		ViewSettings: &models.ViewSettings{EnabledViews: &views},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRequirementsDisabledPreservesPagesAndDeniesWrites(t *testing.T) {
	t.Parallel()
	f := newRequirementApplicationFixture(t)
	actor := AuditActor{UserID: f.adminID}
	input := CreateRequirementInput{WorkspaceID: f.wsID, Title: "Recovery", RequirementType: models.RequirementTypeUseCase}
	doc, err := f.app.Create(actor, input)
	if err != nil {
		t.Fatal(err)
	}
	boards := repository.NewBoardConfigurationRepository(f.db)
	cfg, err := boards.GetByWorkspaceID(f.wsID)
	if err != nil {
		t.Fatal(err)
	}
	if err := boards.SetViewSettings(cfg.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.TypeSettings(f.adminID, f.wsID); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("disabled type catalog: %v", err)
	}
	if _, err := f.app.SetTypeSettings(actor, f.wsID, models.DefaultRequirementTypes()); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("disabled type edit: %v", err)
	}
	if _, err := f.app.Create(actor, input); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("create: %v", err)
	}
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, RequirementUpdateInput{Demote: true}); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("update: %v", err)
	}
	if _, err := f.app.ListKeys(f.adminID, f.wsID); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("list: %v", err)
	}
	if page, err := f.pages.GetByID(doc.PageID); err != nil || page.Title != input.Title {
		t.Fatalf("page: %+v, %v", page, err)
	}
	if err := boards.SetViewSettings(cfg.ID, cfg.ViewSettings); err != nil {
		t.Fatal(err)
	}
	if restored, err := f.app.Get(f.adminID, f.wsID, doc.RequirementNumber); err != nil || restored.Key != doc.Key {
		t.Fatalf("restored: %+v, %v", restored, err)
	}
}

func grantSystemAdmin(t *testing.T, db database.Database, userID int) {
	t.Helper()
	if _, err := db.ExecWrite(`
		INSERT INTO user_global_permissions (user_id, permission_id)
		SELECT ?, id FROM permissions WHERE permission_key = 'system.admin'
	`, userID); err != nil {
		t.Fatal(err)
	}
}

func assignWorkspaceRole(t *testing.T, db database.Database, userID, workspaceID int, roleName string) {
	t.Helper()
	if _, err := db.ExecWrite(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id)
		SELECT ?, ?, id FROM workspace_roles WHERE name = ? LIMIT 1
	`, userID, workspaceID, roleName); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementApplicationCreateAndGet(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	view, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Authored",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Key != "CRM-REQ-1" || view.PageTitle != "Authored" {
		t.Fatalf("unexpected view %+v", view)
	}

	got, err := f.app.Get(f.adminID, f.wsID, view.RequirementNumber)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != view.Key {
		t.Fatalf("get %+v", got)
	}
}

func TestRequirementTypeMigrationPreservesDemotedDocumentsAndHistory(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	actor := AuditActor{UserID: f.adminID}
	doc, err := f.app.Create(actor, CreateRequirementInput{
		WorkspaceID: f.wsID, Title: "Retention", RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, RequirementUpdateInput{Demote: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`DROP TABLE requirement_type_settings;
		DELETE FROM schema_migrations WHERE version = '20261214_requirement_types';
		UPDATE sqlite_sequence SET seq = 99 WHERE name = 'requirements';`); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Initialize(); err != nil {
		t.Fatal(err)
	}
	got, err := f.reqs.GetByPageID(doc.PageID)
	if err != nil || !got.Demoted || got.ID != doc.ID || got.RequirementType != doc.RequirementType {
		t.Fatalf("migrated document: %+v, %v", got, err)
	}
	if history, err := f.reqs.ListHistory(doc.ID); err != nil || len(history) != 2 {
		t.Fatalf("migrated history: %+v, %v", history, err)
	}
	next, err := f.app.Create(actor, CreateRequirementInput{
		WorkspaceID: f.wsID, Title: "Deletion", RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil || next.ID != 100 || next.RequirementNumber != 2 {
		t.Fatalf("post-migration numbering: %+v, %v", next, err)
	}
}

func TestRequirementWorkspaceTypes(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	actor := AuditActor{UserID: f.adminID}
	settings, err := f.app.TypeSettings(f.viewer, f.wsID)
	if err != nil || !settings.Contains("use_case", false) {
		t.Fatalf("viewer catalog: %+v, %v", settings, err)
	}
	if _, err := f.app.SetTypeSettings(AuditActor{UserID: f.viewer}, f.wsID, settings); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("viewer updated settings: %v", err)
	}
	template := "## Applicable regulation"
	settings.Types = append(settings.Types, models.RequirementTypeDefinition{Name: "Legal", Enabled: true, Template: &template})
	first, err := f.app.SetTypeSettings(actor, f.wsID, settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.SetTypeSettings(actor, f.wsID, models.DefaultRequirementTypes()); !errors.Is(err, ErrRequirementTypesConflict) {
		t.Fatalf("stale write: %v", err)
	}
	catalog, err := f.app.TypeSettings(f.viewer, f.wsID)
	if err != nil {
		t.Fatal(err)
	}
	last := len(catalog.Types) - 1
	custom := &catalog.Types[last]
	if custom.ID == "" || custom.Template == nil || *custom.Template != template || custom.ID != first.Types[last].ID {
		t.Fatalf("custom type not persisted: %+v", custom)
	}
	input := CreateRequirementInput{WorkspaceID: f.wsID, Title: "Consent", RequirementType: custom.ID}
	doc, err := f.app.Create(actor, input)
	if err != nil {
		t.Fatal(err)
	}
	custom.Name, custom.Enabled = "Compliance", false
	if _, err := f.app.SetTypeSettings(actor, f.wsID, catalog); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Create(actor, input); !errors.Is(err, ErrRequirementTypeInvalid) {
		t.Fatalf("disabled type accepted: %v", err)
	}
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, RequirementUpdateInput{Demote: true}); err != nil {
		t.Fatal(err)
	}
	restored, err := f.app.Promote(actor, f.wsID, doc.PageID, doc.RequirementType, "", nil)
	if err != nil || restored.RequirementType != custom.ID || restored.Key != doc.Key {
		t.Fatalf("restore disabled type: %+v, %v", restored, err)
	}
	other := models.RequirementTypeUseCase
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, RequirementUpdateInput{RequirementType: &other}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, RequirementUpdateInput{RequirementType: &custom.ID}); !errors.Is(err, ErrRequirementTypeInvalid) {
		t.Fatalf("reassigned retired type: %v", err)
	}
}

func TestRequirementTypesRejectInvalidCatalogs(t *testing.T) {
	for _, change := range []func(*models.RequirementTypeSettings){
		func(s *models.RequirementTypeSettings) { s.Types = s.Types[1:] },
		func(s *models.RequirementTypeSettings) { s.Types[0].ID = "unknown" },
		func(s *models.RequirementTypeSettings) { s.Types[0].ID = s.Types[1].ID },
		func(s *models.RequirementTypeSettings) { s.Types[0].Default = true },
		func(s *models.RequirementTypeSettings) { s.Types[0].Name, s.Types[1].Name = "Test", " test " },
		func(s *models.RequirementTypeSettings) { s.Types = append(s.Types, models.RequirementTypeDefinition{}) },
		func(s *models.RequirementTypeSettings) {
			for i := range s.Types {
				s.Types[i].Enabled = false
			}
		},
	} {
		settings := models.DefaultRequirementTypes()
		change(&settings)
		if err := prepareRequirementTypes(models.DefaultRequirementTypes(), settings); !errors.Is(err, ErrRequirementTypeInvalid) {
			t.Fatalf("invalid settings accepted: %+v, %v", settings, err)
		}
	}
}

func TestRequirementKeySegmentChangesPreserveIdentity(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	actor := AuditActor{UserID: f.adminID}
	if _, err := f.app.SetKeySegment(AuditActor{UserID: f.viewer}, f.wsID, "REQ", "SPEC", true); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("non-admin change: %v", err)
	}
	for _, invalid := range []string{"", "1", "ABC-DEF", "TOOLONG99"} {
		if _, err := f.app.SetKeySegment(actor, f.wsID, "REQ", invalid, false); !errors.Is(err, ErrRequirementSegmentInvalid) {
			t.Fatalf("invalid segment %q: %v", invalid, err)
		}
	}
	if _, err := f.app.SetKeySegment(actor, f.wsID, "REQ", " spec ", false); err != nil {
		t.Fatal(err)
	}
	in := CreateRequirementInput{WorkspaceID: f.wsID, Title: "Login", RequirementType: models.RequirementTypeUseCase}
	doc, err := f.app.Create(actor, in)
	if err != nil || doc.Key != "CRM-SPEC-1" {
		t.Fatalf("first document: %+v, %v", doc, err)
	}
	if _, err := f.app.SetKeySegment(actor, f.wsID, "SPEC", "R", false); !errors.Is(err, ErrRequirementSegmentConflict) {
		t.Fatalf("missing confirmation: %v", err)
	}
	if _, err := f.app.SetKeySegment(actor, f.wsID, "SPEC", "R", true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.SetKeySegment(actor, f.wsID, "SPEC", "ABC", true); !errors.Is(err, ErrRequirementSegmentConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	for _, q := range []string{"r-1", "CRM-R-1"} {
		rows, total, err := f.app.List(f.adminID, f.wsID, RequirementListFilter{Query: q})
		if err != nil || total != 1 || len(rows) != 1 || rows[0].Key != "CRM-R-1" || rows[0].PageID != doc.PageID || rows[0].ID != doc.ID {
			t.Fatalf("lookup %q: %+v, %v", q, rows, err)
		}
	}
	in.Title = "Logout"
	next, err := f.app.Create(actor, in)
	if err != nil || next.Key != "CRM-R-2" {
		t.Fatalf("next number: %+v, %v", next, err)
	}
}

func TestRequirementApplicationGetByPage(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	view, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Backed page",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := f.pages.Create(f.adminID, CreatePageInput{WorkspaceID: f.wsID, Title: "Plain page"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.app.GetByPage(f.adminID, f.wsID, view.PageID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != view.Key || got.PageID != view.PageID {
		t.Fatalf("unexpected view %+v", got)
	}

	_, err = f.app.GetByPage(f.adminID, f.wsID, plain.ID)
	if !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected ErrRequirementNotFound for plain page, got %v", err)
	}

	_, err = f.app.GetByPage(f.adminID, 999, view.PageID)
	if !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque not-found for wrong workspace, got %v", err)
	}
}

func TestRequirementApplicationGetDeniedIsOpaque(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	view, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Hidden",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pages.SetInheritPermissions(f.adminID, view.PageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', ?, 'view', ?)
	`, view.PageID, f.adminID, f.adminID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.app.Get(f.viewer, f.wsID, view.RequirementNumber); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque not found, got %v", err)
	}

	if _, err := f.app.GetByPage(f.viewer, f.wsID, view.PageID); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque not found for GetByPage, got %v", err)
	}
}

func TestRequirementApplicationListExcludesHiddenPages(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	open, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Open",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Restricted",
		RequirementType: models.RequirementTypeBusinessRule,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pages.SetInheritPermissions(f.adminID, hidden.PageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', ?, 'view', ?)
	`, hidden.PageID, f.adminID, f.adminID); err != nil {
		t.Fatal(err)
	}

	views, total, err := f.app.List(f.viewer, f.wsID, RequirementListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(views) != 1 || views[0].RequirementNumber != open.RequirementNumber {
		t.Fatalf("expected only open requirement, got total=%d views=%+v", total, views)
	}
}

func TestRequirementApplicationListKeysExcludesHiddenPages(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	open, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Open key",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Hidden key",
		RequirementType: models.RequirementTypeBusinessRule,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pages.SetInheritPermissions(f.adminID, hidden.PageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', ?, 'view', ?)
	`, hidden.PageID, f.adminID, f.adminID); err != nil {
		t.Fatal(err)
	}

	keys, err := f.app.ListKeys(f.viewer, f.wsID)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].PageID != open.PageID || keys[0].Key != open.Key {
		t.Fatalf("expected only open key, got %+v", keys)
	}
	if keys[0].RequirementType != models.RequirementTypeUseCase {
		t.Fatalf("expected visible requirement type in key metadata, got %+v", keys[0])
	}
}

func TestRequirementApplicationUpdateDeniedIsOpaque(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	view, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Locked",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pages.SetInheritPermissions(f.adminID, view.PageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', ?, 'view', ?)
	`, view.PageID, f.adminID, f.adminID); err != nil {
		t.Fatal(err)
	}

	status := models.RequirementStatusApproved
	if _, err := f.app.Update(AuditActor{UserID: f.viewer}, f.wsID, view.RequirementNumber, RequirementUpdateInput{
		Status: &status,
	}); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque denial, got %v", err)
	}
}

func TestRequirementApplicationCreateRequiresPermission(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	_, err := f.app.Create(AuditActor{UserID: f.viewer}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Denied",
		RequirementType: models.RequirementTypeUseCase,
	})
	if !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque denial, got %v", err)
	}
}

func TestRequirementApplicationPromote(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	page, err := f.pages.Create(f.adminID, CreatePageInput{WorkspaceID: f.wsID, Title: "Promote me"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.app.Promote(AuditActor{UserID: f.adminID}, f.wsID, page.ID, models.RequirementTypeUseCase, models.RequirementStatusDraft, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Key != "CRM-REQ-1" || view.PageID != page.ID {
		t.Fatalf("unexpected promote view %+v", view)
	}

	plain, err := f.pages.Create(f.adminID, CreatePageInput{WorkspaceID: f.wsID, Title: "Hidden promote"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pages.SetInheritPermissions(f.adminID, plain.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO page_permissions (page_id, principal_type, principal_id, permission_level, granted_by)
		VALUES (?, 'user', ?, 'view', ?)
	`, plain.ID, f.adminID, f.adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Promote(AuditActor{UserID: f.viewer}, f.wsID, plain.ID, models.RequirementTypeUseCase, "", nil); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque promote denial, got %v", err)
	}
}

func TestRequirementApplicationUpdateHappyPath(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	created, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Mutable",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	status := models.RequirementStatusApproved
	updated, err := f.app.Update(AuditActor{UserID: f.adminID}, f.wsID, created.RequirementNumber, RequirementUpdateInput{
		Status: &status,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.RequirementStatusApproved {
		t.Fatalf("unexpected status %q", updated.Status)
	}
}

func TestRequirementApplicationListHistory(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	created, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "History",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	status := models.RequirementStatusInReview
	if _, err := f.app.Update(AuditActor{UserID: f.adminID}, f.wsID, created.RequirementNumber, RequirementUpdateInput{
		Status: &status,
	}); err != nil {
		t.Fatal(err)
	}

	history, err := f.app.ListHistory(f.adminID, f.wsID, created.RequirementNumber)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) < 2 {
		t.Fatalf("expected promoted + status history, got %d entries", len(history))
	}

	if _, err := f.app.ListHistory(f.viewer, f.wsID, created.RequirementNumber); err != nil {
		t.Fatalf("viewer should read history on inherited page: %v", err)
	}
}

func TestRequirementApplicationListFiltersByTypeAndStatus(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	if _, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Draft use case",
		RequirementType: models.RequirementTypeUseCase,
		Status:          models.RequirementStatusDraft,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Approved rule",
		RequirementType: models.RequirementTypeBusinessRule,
		Status:          models.RequirementStatusApproved,
	}); err != nil {
		t.Fatal(err)
	}

	views, total, err := f.app.List(f.adminID, f.wsID, RequirementListFilter{
		RequirementType: models.RequirementTypeBusinessRule,
		Status:          models.RequirementStatusApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(views) != 1 || views[0].RequirementType != models.RequirementTypeBusinessRule {
		t.Fatalf("expected one approved business rule, got total=%d views=%+v", total, views)
	}
}

func TestRequirementApplicationMoveReparentsAndRecordsHistory(t *testing.T) {
	f := newRequirementApplicationFixture(t)
	parent, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Parent requirement",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	child, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Child requirement",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}

	moved, err := f.app.Move(AuditActor{UserID: f.adminID}, f.wsID, child.RequirementNumber, MoveRequirementInput{
		ParentID: &parent.PageID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.ParentID == nil || *moved.ParentID != parent.PageID {
		t.Fatalf("expected child under parent page %d, got %+v", parent.PageID, moved.ParentID)
	}

	tree, err := f.app.ListTree(f.adminID, f.wsID)
	if err != nil {
		t.Fatal(err)
	}
	var sawChild bool
	for _, view := range tree {
		if view.PageID != child.PageID {
			continue
		}
		sawChild = true
		if view.ParentID == nil || *view.ParentID != parent.PageID || view.Depth != 1 {
			t.Fatalf("expected child depth 1 under parent, got parent=%v depth=%d", view.ParentID, view.Depth)
		}
	}
	if !sawChild {
		t.Fatal("child requirement missing from tree")
	}

	history, err := f.app.ListHistory(f.adminID, f.wsID, child.RequirementNumber)
	if err != nil {
		t.Fatal(err)
	}
	var recorded bool
	for _, entry := range history {
		if entry.FieldName == models.RequirementHistoryFieldParent {
			recorded = true
			if entry.NewValue == nil || *entry.NewValue != strconv.Itoa(parent.PageID) {
				t.Fatalf("unexpected parent history value %+v", entry.NewValue)
			}
		}
	}
	if !recorded {
		t.Fatal("expected parent_id history entry after move")
	}

	back, err := f.app.Move(AuditActor{UserID: f.adminID}, f.wsID, child.RequirementNumber, MoveRequirementInput{})
	if err != nil {
		t.Fatal(err)
	}
	if back.ParentID != nil {
		t.Fatalf("expected top-level requirement after moving back, got parent %v", back.ParentID)
	}
}

func TestRequirementApplicationDemoteAndRestore(t *testing.T) {
	t.Parallel()
	f := newRequirementApplicationFixture(t)
	actor := AuditActor{UserID: f.adminID}
	doc, err := f.app.Create(actor, CreateRequirementInput{
		WorkspaceID: f.wsID, Title: "Recovery", Content: "Keep me", OwnerID: &f.adminID,
		RequirementType: models.RequirementTypeUseCase, Status: models.RequirementStatusApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	demote := RequirementUpdateInput{Demote: true}
	if _, err := f.app.Update(AuditActor{UserID: f.viewer}, f.wsID, doc.RequirementNumber, demote); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("viewer demotion: %v", err)
	}
	if _, err := f.app.Update(actor, f.wsID, doc.RequirementNumber, demote); err != nil {
		t.Fatal(err)
	}
	if archived, err := f.app.GetByPage(f.adminID, f.wsID, doc.PageID); err != nil || !archived.Demoted {
		t.Fatalf("editor restore metadata: %+v, %v", archived, err)
	}
	if _, err := f.app.GetByPage(f.viewer, f.wsID, doc.PageID); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("demoted page lookup: %v", err)
	}
	if _, err := f.app.Get(f.adminID, f.wsID, doc.RequirementNumber); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("demoted number lookup: %v", err)
	}
	if rows, err := f.app.ListTree(f.adminID, f.wsID); err != nil || len(rows) != 0 {
		t.Fatalf("tree after demotion: %v, %v", rows, err)
	}
	if keys, err := f.app.ListKeys(f.adminID, f.wsID); err != nil || len(keys) != 0 {
		t.Fatalf("keys after demotion: %v, %v", keys, err)
	}
	page, err := f.pages.GetByID(doc.PageID)
	if err != nil || page.Content != "Keep me" {
		t.Fatalf("page after demotion: %v, %v", page, err)
	}
	restored, err := f.app.Promote(actor, f.wsID, doc.PageID, models.RequirementTypeBusinessRule, "", nil)
	if err != nil || restored.Key != doc.Key || restored.ID != doc.ID || restored.Status != doc.Status ||
		restored.RequirementType != doc.RequirementType || restored.OwnerID == nil || *restored.OwnerID != f.adminID {
		t.Fatalf("restored: %+v, %v", restored, err)
	}
	history, err := f.app.ListHistory(f.adminID, f.wsID, doc.RequirementNumber)
	if err != nil || len(history) != 3 || history[0].FieldName != "promoted" || history[1].FieldName != "demoted" {
		t.Fatalf("history: %+v, %v", history, err)
	}
}

func TestRequirementApplicationMoveUnderOrdinaryPage(t *testing.T) {
	t.Parallel()
	f := newRequirementApplicationFixture(t)
	requirement, err := f.app.Create(AuditActor{UserID: f.adminID}, CreateRequirementInput{
		WorkspaceID:     f.wsID,
		Title:           "Movable requirement",
		RequirementType: models.RequirementTypeUseCase,
	})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := f.pages.Create(f.adminID, CreatePageInput{WorkspaceID: f.wsID, Title: "Plain page"})
	if err != nil {
		t.Fatal(err)
	}

	if moved, err := f.pages.Move(f.adminID, requirement.PageID, &plain.ID, nil, nil); err != nil || moved.ParentID == nil || *moved.ParentID != plain.ID {
		t.Fatalf("ordinary parent: %+v, %v", moved, err)
	}
	history, err := f.app.ListHistory(f.adminID, f.wsID, requirement.RequirementNumber)
	if err != nil || len(history) != 2 || history[0].FieldName != models.RequirementHistoryFieldParent {
		t.Fatalf("page move history: %+v, %v", history, err)
	}
	if _, err := f.app.Move(AuditActor{UserID: f.adminID}, f.wsID, requirement.RequirementNumber, MoveRequirementInput{
		ParentID: &requirement.PageID,
	}); !errors.Is(err, ErrRequirementMoveIntoSelf) {
		t.Fatalf("expected ErrRequirementMoveIntoSelf, got %v", err)
	}
	if _, err := f.app.Move(AuditActor{UserID: f.viewer}, f.wsID, requirement.RequirementNumber, MoveRequirementInput{}); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("expected opaque move denial for viewer, got %v", err)
	}
}
