//go:build test

package services

import (
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// A PATCH that clears the trigger list must fail validation, not silently keep
// the former primary while dropping the secondary triggers.
func TestUpdateRejectsEmptyTriggerList(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	permissionService, err := NewPermissionService(db, PermissionCacheConfig{TTL: time.Minute, MaxCacheSize: 8, BatchSize: 10})
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = permissionService.cache.Close() })
	now := time.Now()
	if err := permissionService.storeUserPermissionCache(data.UserID, &models.UserPermissionCache{
		UserID: data.UserID,
		WorkspacePermissions: map[int]map[string]bool{
			data.WorkspaceID: {models.PermissionActionManage: true},
		},
		CachedAt:  now,
		ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("store permission snapshot: %v", err)
	}

	repo := repository.NewActionRepository(db)
	service := NewActionApplicationService(db, repo, repository.NewItemRepository(db), permissionService, nil, nil)

	created, err := service.Create(data.UserID, data.WorkspaceID, AuditActor{UserID: data.UserID}, models.CreateActionRequest{
		Name: "two triggers",
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerItemCreated},
			{Position: 1, TriggerType: models.ActionTriggerItemUpdated},
		},
		Nodes: []models.ActionNode{
			{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"},
			{ID: 2, NodeType: models.ActionNodeAddComment, NodeConfig: `{"content":"hi","is_private":false}`},
		},
		Edges: []models.ActionEdge{{SourceNodeID: 1, TargetNodeID: 2, EdgeType: "default"}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	empty := []models.ActionTrigger{}
	if _, err := service.Update(data.UserID, data.WorkspaceID, created.ID, AuditActor{UserID: data.UserID}, models.UpdateActionRequest{Triggers: &empty}); err == nil {
		t.Fatal("Update with an empty trigger list unexpectedly succeeded")
	}

	reloaded, err := repo.GetByID(created.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if len(reloaded.Triggers) != 2 {
		t.Fatalf("triggers after rejected update = %d, want both preserved", len(reloaded.Triggers))
	}
}
