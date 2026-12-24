//go:build test

package repository

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestTestCoverageRepositoryUsesTestsBuiltinKey(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	var requirementTypeID int
	if err := tdb.QueryRow("SELECT id FROM item_types ORDER BY id LIMIT 1").Scan(&requirementTypeID); err != nil {
		t.Fatalf("find requirement item type: %v", err)
	}
	requirementID := testutils.InsertID(t, tdb, `
		INSERT INTO items (workspace_id, workspace_item_number, item_type_id, title, frac_index)
		VALUES (?, 71, ?, 'Coverage requirement', 'coverage-requirement')
	`, data.WorkspaceID, requirementTypeID)
	testCaseID := testutils.InsertID(t, tdb, `
		INSERT INTO test_cases (workspace_id, title, priority)
		VALUES (?, 'Requirement test', 'medium')
	`, data.WorkspaceID)

	var testsLinkTypeID, movedLinkTypeID int
	if err := tdb.QueryRow("SELECT id FROM link_types WHERE builtin_key = 'tests'").Scan(&testsLinkTypeID); err != nil {
		t.Fatalf("find Tests link type: %v", err)
	}
	if err := tdb.QueryRow("SELECT COALESCE(MAX(id), 0) + 100 FROM link_types").Scan(&movedLinkTypeID); err != nil {
		t.Fatalf("allocate moved link type id: %v", err)
	}
	if _, err := tdb.Exec("UPDATE link_types SET id = ? WHERE id = ?", movedLinkTypeID, testsLinkTypeID); err != nil {
		t.Fatalf("move Tests link type away from its seed id: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
		VALUES (?, 'item', ?, 'test_case', ?)
	`, movedLinkTypeID, requirementID, testCaseID); err != nil {
		t.Fatalf("link requirement to test case: %v", err)
	}

	repo := NewTestCoverageRepository(tdb.GetDatabase())
	total, covered, err := repo.GetCoverageSummary(data.WorkspaceID, []int{requirementTypeID})
	if err != nil {
		t.Fatalf("get coverage summary: %v", err)
	}
	if total != 1 || covered != 1 {
		t.Fatalf("coverage summary = (%d total, %d covered), want (1, 1)", total, covered)
	}

	requirements, err := repo.ListRequirements(RequirementListParams{
		WorkspaceID: data.WorkspaceID,
		TypeIDs:     []int{requirementTypeID},
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("list requirements: %v", err)
	}
	if len(requirements) != 1 || requirements[0].ItemID != requirementID || !requirements[0].IsCovered || requirements[0].LinkedTestCount != 1 {
		t.Fatalf("requirements = %+v, want linked requirement %d", requirements, requirementID)
	}
}

func TestRequirementCoverageFiltersAndPagination(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)
	var typeID, linkTypeID int
	if err := tdb.QueryRow("SELECT id FROM item_types ORDER BY id LIMIT 1").Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := tdb.QueryRow("SELECT id FROM link_types WHERE builtin_key = 'tests'").Scan(&linkTypeID); err != nil {
		t.Fatal(err)
	}
	coveredID := testutils.InsertID(t, tdb, `INSERT INTO items (workspace_id, workspace_item_number, item_type_id, title, frac_index, created_at) VALUES (?, 71, ?, 'Covered requirement', 'a', '2026-01-02 00:00:00')`, data.WorkspaceID, typeID)
	uncoveredID := testutils.InsertID(t, tdb, `INSERT INTO items (workspace_id, workspace_item_number, item_type_id, title, frac_index, created_at) VALUES (?, 72, ?, 'Uncovered requirement', 'b', '2026-01-01 00:00:00')`, data.WorkspaceID, typeID)
	caseID := testutils.InsertID(t, tdb, `INSERT INTO test_cases (workspace_id, title, priority) VALUES (?, 'Coverage test', 'medium')`, data.WorkspaceID)
	if _, err := tdb.Exec(`INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id) VALUES (?, 'test_case', ?, 'item', ?)`, linkTypeID, caseID, coveredID); err != nil {
		t.Fatal(err)
	}
	repo := NewTestCoverageRepository(tdb.GetDatabase())
	for _, tc := range []struct {
		name, filter, search string
		offset               int
		wantIDs              []int
		total                int
	}{
		{name: "all", wantIDs: []int{coveredID, uncoveredID}, total: 2},
		{name: "covered", filter: "true", wantIDs: []int{coveredID}, total: 1},
		{name: "uncovered", filter: "false", wantIDs: []int{uncoveredID}, total: 1},
		{name: "search", search: "Uncovered", wantIDs: []int{uncoveredID}, total: 1},
		{name: "search excludes covered", filter: "true", search: "Uncovered", wantIDs: []int{}, total: 0},
		{name: "offset", offset: 1, wantIDs: []int{uncoveredID}, total: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := RequirementListParams{WorkspaceID: data.WorkspaceID, TypeIDs: []int{typeID}, CoveredFilter: tc.filter, Search: tc.search, Limit: 10, Offset: tc.offset}
			rows, err := repo.ListRequirements(params)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]int, 0, len(rows))
			for _, row := range rows {
				ids = append(ids, row.ItemID)
				wantCount := 0
				if row.ItemID == coveredID {
					wantCount = 1
				}
				if row.LinkedTestCount != wantCount || row.IsCovered != (wantCount > 0) {
					t.Errorf("coverage = %+v, want linked count %d", row, wantCount)
				}
				if row.WorkspaceKey == "" || row.ItemTypeName == "" {
					t.Errorf("missing joined metadata: %+v", row)
				}
			}
			if !slices.Equal(ids, tc.wantIDs) {
				t.Fatalf("IDs = %v, want %v", ids, tc.wantIDs)
			}
			count, err := repo.CountRequirements(params)
			if err != nil {
				t.Fatal(err)
			}
			if count != tc.total {
				t.Fatalf("count = %d, want %d", count, tc.total)
			}
		})
	}
}

type testCoverageRepoFixture struct {
	db   database.Database
	repo *TestCoverageRepository
	reqs *RequirementRepository
}

func newTestCoverageRepoFixture(t *testing.T) *testCoverageRepoFixture {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "test-coverage-repository.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO users (id, email, username, first_name, last_name)
		VALUES (1, 'coverage@example.test', 'coverage', 'Cov', 'Repo')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO workspaces (id, name, key) VALUES (1, 'CRM', 'CRM')`); err != nil {
		t.Fatal(err)
	}
	return &testCoverageRepoFixture{
		db:   db,
		repo: NewTestCoverageRepository(db),
		reqs: NewRequirementRepository(db),
	}
}

func (f *testCoverageRepoFixture) insertPage(t *testing.T, title string, archived bool) int {
	t.Helper()
	var id int
	if err := f.db.QueryRowWrite(`
		INSERT INTO pages (
			workspace_id, title, slug, metadata, content, content_hash, excerpt,
			created_by, inherit_permissions, path, depth, created_at, updated_at
		) VALUES (1, ?, ?, '{}', '', '', '', 1, true, '/', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id
	`, title, title).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if archived {
		if _, err := f.db.ExecWrite(`UPDATE pages SET archived_at = CURRENT_TIMESTAMP WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func (f *testCoverageRepoFixture) insertRequirement(t *testing.T, pageID int, reqType string) {
	t.Helper()
	err := database.WithTx(f.db, func(tx database.Tx) error {
		n, err := f.reqs.NextNumberTx(tx, 1)
		if err != nil {
			return err
		}
		_, err = f.reqs.InsertTx(tx, &models.Requirement{
			PageID:            pageID,
			WorkspaceID:       1,
			RequirementNumber: n,
			RequirementType:   reqType,
			Status:            models.RequirementStatusDraft,
			CreatedBy:         1,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (f *testCoverageRepoFixture) linkPageToTestCase(t *testing.T, pageID int) {
	t.Helper()
	var testsLinkTypeID int
	if err := f.db.QueryRow(`SELECT id FROM link_types WHERE builtin_key = 'tests'`).Scan(&testsLinkTypeID); err != nil {
		t.Fatal(err)
	}
	var testCaseID int
	if err := f.db.QueryRowWrite(`
		INSERT INTO test_cases (workspace_id, title, name)
		VALUES (1, 'Coverage test', 'Coverage test')
		RETURNING id
	`).Scan(&testCaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecWrite(`
		INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id, created_by)
		VALUES (?, 'page', ?, 'test_case', ?, 1)
	`, testsLinkTypeID, pageID, testCaseID); err != nil {
		t.Fatal(err)
	}
}

func TestEncodeCoverageConfigWritePageBackedClearsLegacyIDs(t *testing.T) {
	itemIDs, typesJSON, err := encodeCoverageConfigWrite(CoverageConfigWrite{
		RequirementItemTypeIDs: []int{1, 2},
		RequirementTypes:       []string{models.RequirementTypeUseCase},
	})
	if err != nil {
		t.Fatal(err)
	}
	if itemIDs != nil {
		t.Fatalf("expected legacy item type IDs to be cleared, got %#v", itemIDs)
	}
	typesBytes, ok := typesJSON.([]byte)
	if !ok {
		t.Fatalf("expected []byte requirement types JSON, got %T", typesJSON)
	}
	var types []string
	if err := json.Unmarshal(typesBytes, &types); err != nil {
		t.Fatal(err)
	}
	if len(types) != 1 || types[0] != models.RequirementTypeUseCase {
		t.Fatalf("unexpected types %#v", types)
	}
}

func TestEncodeCoverageConfigWriteLegacyIDsOnly(t *testing.T) {
	itemIDs, typesJSON, err := encodeCoverageConfigWrite(CoverageConfigWrite{
		RequirementItemTypeIDs: []int{3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if typesJSON != nil {
		t.Fatalf("expected nil requirement types JSON, got %#v", typesJSON)
	}
	idBytes, ok := itemIDs.([]byte)
	if !ok {
		t.Fatalf("expected []byte legacy item type IDs JSON, got %T", itemIDs)
	}
	var ids []int
	if err := json.Unmarshal(idBytes, &ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != 3 {
		t.Fatalf("unexpected ids %#v", ids)
	}
}

func TestCoverageConfigCreateUsesRequirementTypesMode(t *testing.T) {
	f := newTestCoverageRepoFixture(t)
	config, err := f.repo.CreateConfigForWorkspace(1, CoverageConfigWrite{
		RequirementTypes: []string{models.RequirementTypeUseCase},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !config.UsesPageBackedRequirements() {
		t.Fatalf("expected page-backed config, got %+v", config)
	}
	if len(config.RequirementItemTypeIDs) != 0 {
		t.Fatalf("legacy item type ids should be empty, got %+v", config.RequirementItemTypeIDs)
	}
}

func TestCoverageConfigUpdateSwitchesToRequirementTypes(t *testing.T) {
	f := newTestCoverageRepoFixture(t)
	config, err := f.repo.CreateConfigForWorkspace(1, CoverageConfigWrite{
		RequirementItemTypeIDs: []int{1, 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := f.repo.UpdateConfig(config.ID, CoverageConfigWrite{
		RequirementTypes: []string{models.RequirementTypeBusinessRule},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.UsesPageBackedRequirements() {
		t.Fatalf("expected page-backed config after update, got %+v", updated)
	}
	if len(updated.RequirementItemTypeIDs) != 0 {
		t.Fatalf("legacy item type ids should be cleared, got %+v", updated.RequirementItemTypeIDs)
	}
}

func TestListAllPageBackedRequirementsFiltersTypeAndCoverage(t *testing.T) {
	f := newTestCoverageRepoFixture(t)
	coveredPage := f.insertPage(t, "Covered", false)
	barePage := f.insertPage(t, "Bare", false)
	archivedPage := f.insertPage(t, "Archived", true)
	otherTypePage := f.insertPage(t, "Other type", false)

	f.insertRequirement(t, coveredPage, models.RequirementTypeUseCase)
	f.insertRequirement(t, barePage, models.RequirementTypeUseCase)
	f.insertRequirement(t, archivedPage, models.RequirementTypeUseCase)
	f.insertRequirement(t, otherTypePage, models.RequirementTypeBusinessRule)
	f.linkPageToTestCase(t, coveredPage)

	items, err := f.repo.ListAllPageBackedRequirements(1, []string{models.RequirementTypeUseCase})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected live use cases only, got %+v", items)
	}

	covered := 0
	for _, item := range items {
		if item.RequirementKey == "" {
			t.Fatalf("missing requirement key on %+v", item)
		}
		if item.IsCovered {
			covered++
		}
		if item.Title == "Archived" {
			t.Fatalf("archived page should be excluded, got %+v", item)
		}
	}
	if covered != 1 {
		t.Fatalf("expected one covered requirement, got %d", covered)
	}
}
