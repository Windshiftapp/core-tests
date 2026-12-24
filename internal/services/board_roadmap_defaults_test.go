//go:build test

package services

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
)

func assertRoadmapDefaults(t *testing.T, config *models.RoadmapConfig) {
	t.Helper()
	if config == nil {
		t.Fatal("roadmap config = nil, want start_date/due_date defaults")
	}
	if config.StartFieldID != "start_date" || config.EndFieldID != "due_date" {
		t.Fatalf("roadmap config = %+v, want start_date/due_date", config)
	}
}

func assertNoRoadmapConfig(t *testing.T, config *models.RoadmapConfig) {
	t.Helper()
	if config != nil {
		t.Fatalf("roadmap config = %+v, want the stored null preserved", config)
	}
}

// A create through the write path stores the start/end wiring so the roadmap
// renders ranges without an explicit settings change.
func TestCreateBoardConfigurationDefaultsRoadmapFields(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID}
	scope := BoardConfigurationScope{WorkspaceID: &seed.WorkspaceID}

	created, err := service.PutBoardConfiguration(actor, scope, models.BoardConfigurationRequest{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	assertRoadmapDefaults(t, created.RoadmapConfig)

	stored, err := service.GetBoardConfiguration(seed.UserID, scope)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	assertRoadmapDefaults(t, stored.RoadmapConfig)
}

// Explicit roadmap fields win over the default, while a request that only
// names a dependency link type keeps it and gets the date defaults.
func TestCreateBoardConfigurationKeepsExplicitRoadmapFields(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID}

	created, err := service.PutBoardConfiguration(actor, BoardConfigurationScope{WorkspaceID: &seed.WorkspaceID}, models.BoardConfigurationRequest{
		RoadmapConfig: &models.RoadmapConfig{StartFieldID: "due_date"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.RoadmapConfig == nil || created.RoadmapConfig.StartFieldID != "due_date" || created.RoadmapConfig.EndFieldID != "" {
		t.Fatalf("roadmap config = %+v, want explicit due_date with no end field", created.RoadmapConfig)
	}

	collection, err := service.Create(actor, models.Collection{Name: "Link type roadmap", WorkspaceID: &seed.WorkspaceID, QLQuery: ""})
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	linkTypeID := 7
	withLinkType, err := service.PutBoardConfiguration(actor, BoardConfigurationScope{CollectionID: &collection.ID}, models.BoardConfigurationRequest{
		RoadmapConfig: &models.RoadmapConfig{DependencyLinkTypeID: &linkTypeID},
	})
	if err != nil {
		t.Fatalf("create with link type: %v", err)
	}
	assertRoadmapDefaults(t, withLinkType.RoadmapConfig)
	if withLinkType.RoadmapConfig.DependencyLinkTypeID == nil || *withLinkType.RoadmapConfig.DependencyLinkTypeID != linkTypeID {
		t.Fatalf("dependency link type = %v, want %d kept alongside the defaults", withLinkType.RoadmapConfig.DependencyLinkTypeID, linkTypeID)
	}
}

// A configuration that never stored roadmap fields keeps them unset: the
// defaults apply to new configurations, not to existing installations.
func TestExistingBoardConfigurationRoadmapFieldsAreNotBackfilled(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	db := tdb.GetDatabase()
	service := NewCollectionApplicationService(db, permissions)
	actor := AuditActor{UserID: seed.UserID}

	collection, err := service.Create(actor, models.Collection{Name: "Legacy roadmap", WorkspaceID: &seed.WorkspaceID, QLQuery: ""})
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	scope := BoardConfigurationScope{CollectionID: &collection.ID}
	if _, err := repository.NewBoardConfigurationRepository(db).Create(&collection.ID, nil, &models.BoardConfigurationRequest{}); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	config, err := service.GetBoardConfiguration(seed.UserID, scope)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	assertNoRoadmapConfig(t, config.RoadmapConfig)

	if _, err := service.PutBoardConfiguration(actor, scope, models.BoardConfigurationRequest{
		CardFields: []models.ListColumn{{FieldIdentifier: "title", FieldType: "system", DisplayOrder: 0, Width: 1}},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	config, err = service.GetBoardConfiguration(seed.UserID, scope)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	assertNoRoadmapConfig(t, config.RoadmapConfig)
}

// A scope that has no stored row reports the defaults a new configuration
// would get, so the roadmap view is consistent from the first render.
func TestSyntheticBoardConfigurationReportsRoadmapDefaults(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID}

	collection, err := service.Create(actor, models.Collection{Name: "Fresh roadmap", WorkspaceID: &seed.WorkspaceID, QLQuery: ""})
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}

	workspaceConfig, err := service.GetBoardConfiguration(seed.UserID, BoardConfigurationScope{WorkspaceID: &seed.WorkspaceID})
	if err != nil {
		t.Fatalf("get workspace: %v", err)
	}
	assertRoadmapDefaults(t, workspaceConfig.RoadmapConfig)

	collectionConfig, err := service.GetBoardConfiguration(seed.UserID, BoardConfigurationScope{CollectionID: &collection.ID})
	if err != nil {
		t.Fatalf("get collection: %v", err)
	}
	assertRoadmapDefaults(t, collectionConfig.RoadmapConfig)

	bootstrap, err := service.GetBoardConfigurationBootstrap(t.Context(), seed.UserID, BoardConfigurationScope{CollectionID: &collection.ID}, nil)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	assertRoadmapDefaults(t, bootstrap.BoardConfiguration.RoadmapConfig)
}

// A patch that creates the row gets the defaults; later updates round-trip
// whatever the caller stores, including cleared roadmap fields.
func TestPatchCreatedBoardConfigurationDefaultsRoadmapFields(t *testing.T) {
	tdb, permissions, seed := convergenceFixture(t, true)
	service := NewCollectionApplicationService(tdb.GetDatabase(), permissions)
	actor := AuditActor{UserID: seed.UserID}

	collection, err := service.Create(actor, models.Collection{Name: "Patched roadmap", WorkspaceID: &seed.WorkspaceID, QLQuery: ""})
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	scope := BoardConfigurationScope{CollectionID: &collection.ID}

	created, err := service.PatchBoardConfiguration(actor, scope, BoardConfigurationPatch{
		ViewSettings: OptionalPatch[models.ViewSettings]{Set: true, Value: *boardViewSettingsOverride("board")},
	})
	if err != nil {
		t.Fatalf("patch create: %v", err)
	}
	assertRoadmapDefaults(t, created.RoadmapConfig)

	explicit, err := service.PatchBoardConfiguration(actor, scope, BoardConfigurationPatch{
		RoadmapConfig: OptionalPatch[models.RoadmapConfig]{Set: true, Value: models.RoadmapConfig{}},
	})
	if err != nil {
		t.Fatalf("patch roadmap: %v", err)
	}
	if explicit.RoadmapConfig == nil || explicit.RoadmapConfig.StartFieldID != "" || explicit.RoadmapConfig.EndFieldID != "" {
		t.Fatalf("roadmap config = %+v, want the caller's empty value", explicit.RoadmapConfig)
	}
}
