//go:build test

package services

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// WI-414: the per-user snapshot is independent of the shared Everyone table,
// and cold snapshot builds coalesce per (user, permission generation).

const (
	// everyoneRoleAssignmentsQuery is unique to the Everyone table build; the
	// per-user invalidation helpers use different projections of the same table.
	everyoneRoleAssignmentsQuery = "SELECT DISTINCT workspace_id, role_id FROM user_workspace_roles"
	// activeWorkspacesQuery is unique to the Everyone table's workspace scan.
	activeWorkspacesQuery = "SELECT id, active FROM workspaces WHERE is_personal"
	// systemAdminProbeFragment is unique to the per-snapshot system-admin probe.
	systemAdminProbeFragment = "p.permission_key = 'system.admin'"
	// globalPermissionKey is a non-admin global permission used to observe a
	// snapshot's global grants.
	globalPermissionKey = "user.list"
)

// blockingSystemAdminProbe blocks the first snapshot probe so a build can be
// held open while another request runs. Later probes pass through.
type blockingSystemAdminProbe struct {
	database.Database
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (db *blockingSystemAdminProbe) QueryRow(query string, args ...any) *sql.Row {
	if strings.Contains(query, systemAdminProbeFragment) {
		blocked := false
		db.once.Do(func() {
			blocked = true
			close(db.started)
		})
		if blocked {
			<-db.release
		}
	}
	return db.Database.QueryRow(query, args...)
}

// failingEveryoneProbe fails and counts the instance-global Everyone query so a
// test can assert it is attempted at most once per list.
type failingEveryoneProbe struct {
	database.Database
	fragment string
	attempts atomic.Int64
}

func (d *failingEveryoneProbe) Query(query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, d.fragment) {
		d.attempts.Add(1)
		return nil, errors.New("injected everyone failure")
	}
	return d.Database.Query(query, args...)
}

func newPermissionServiceForTest(
	t *testing.T,
	db database.Database,
) (*PermissionService, *testutils.QueryCountingDB) {
	t.Helper()
	counting := testutils.CountQueries(db)
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(counting, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })
	return service, counting
}

func insertColdUsers(t *testing.T, db database.Database, count int) []int {
	t.Helper()
	ids := make([]int, 0, count)
	for i := range count {
		ids = append(ids, testutils.InsertID(t, db,
			`INSERT INTO users (email, username, first_name, last_name) VALUES (?, ?, ?, '')`,
			fmt.Sprintf("coalesce-%d@example.test", i),
			fmt.Sprintf("coalesce-%d", i),
			"Co"))
	}
	return ids
}

func grantGlobalPermission(t *testing.T, db database.Database, userID int, key string) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO user_global_permissions (user_id, permission_id, granted_by, granted_at)
		VALUES (?, (SELECT id FROM permissions WHERE permission_key = ?), ?, CURRENT_TIMESTAMP)
	`, userID, key, userID); err != nil {
		t.Fatalf("grant global permission %s: %v", key, err)
	}
}

func revokeGlobalPermission(t *testing.T, db database.Database, userID int, key string) {
	t.Helper()
	if _, err := db.Exec(`
		DELETE FROM user_global_permissions
		WHERE user_id = ? AND permission_id = (SELECT id FROM permissions WHERE permission_key = ?)
	`, userID, key); err != nil {
		t.Fatalf("revoke global permission %s: %v", key, err)
	}
}

// The Everyone table is user-independent. Distinct cold workspace checks must
// share one build per generation instead of rebuilding it per snapshot.
func TestDistinctUsersShareOneEveryoneTableBuild(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	service, counting := newPermissionServiceForTest(t, db)

	users := insertColdUsers(t, db, 8)

	counting.ResetQueries()
	for _, userID := range users {
		ok, err := service.HasWorkspacePermission(userID, seed.WorkspaceID, models.PermissionItemView)
		if err != nil {
			t.Fatalf("HasWorkspacePermission(%d): %v", userID, err)
		}
		if !ok {
			t.Fatalf("open workspace did not grant item.view to user %d", userID)
		}
	}

	if got := counting.CountQueriesContaining(everyoneRoleAssignmentsQuery); got != 1 {
		t.Fatalf("Everyone role/assignment read ran %d times across %d cold users, want 1",
			got, len(users))
	}
	if got := counting.CountQueriesContaining(activeWorkspacesQuery); got != 1 {
		t.Fatalf("Everyone workspace scan ran %d times across %d cold users, want 1",
			got, len(users))
	}
}

// Concurrent misses for the same user and generation must run one snapshot
// build. Going through the public cache lookup means a late caller either joins
// the flight or hits the stored snapshot, so the probe count stays at one.
func TestConcurrentColdBuildsForOneUserCoalesce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	counting := testutils.CountQueries(db)

	blocking := &blockingSystemAdminProbe{
		Database: counting,
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(blocking, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	userID := insertColdUsers(t, db, 1)[0]

	const workers = 12
	counting.ResetQueries()
	start := make(chan struct{})
	results := make([]*models.UserPermissionCache, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = service.GetUserEffectivePermissions(userID)
		}(i)
	}
	close(start)
	<-blocking.started
	close(blocking.release)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d build: %v", i, err)
		}
	}
	if got := counting.CountQueriesContaining(systemAdminProbeFragment); got != 1 {
		t.Fatalf("cold build for one user ran the system-admin probe %d times, want 1", got)
	}
	for i := 1; i < workers; i++ {
		if results[i] != results[0] {
			t.Fatalf("worker %d received a distinct snapshot pointer; builds were not coalesced", i)
		}
	}
}

// insertActiveWorkspaces adds active non-personal workspaces so a list has
// several candidates.
func insertActiveWorkspaces(t *testing.T, db database.Database, count int) []int {
	t.Helper()
	ids := make([]int, 0, count)
	for i := range count {
		key := fmt.Sprintf("ACC%03d", i)
		ids = append(ids, testutils.InsertID(t, db,
			`INSERT INTO workspaces (name, key, description, active, is_personal, created_at, updated_at) VALUES (?, ?, '', true, false, ?, ?)`,
			fmt.Sprintf("Accessible %d", i), key, time.Now(), time.Now()))
	}
	return ids
}

// One accessible-workspace list must resolve the shared fallback once, not once
// per candidate, and must still deny the implicit grant when it is unavailable.
func TestAccessibleWorkspaceIDsResolvesEveryoneOnce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	insertActiveWorkspaces(t, db, 7)
	userID := insertColdUsers(t, db, 1)[0]

	probe := &failingEveryoneProbe{Database: db, fragment: everyoneRoleAssignmentsQuery}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(probe, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	ids, err := service.AccessibleWorkspaceIDs(userID)
	if err != nil {
		t.Fatalf("AccessibleWorkspaceIDs: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("implicit access was granted while the Everyone table was unavailable: %v", ids)
	}
	if got := probe.attempts.Load(); got != 1 {
		t.Fatalf("Everyone lookup attempted %d times for a multi-workspace list, want 1", got)
	}
}

// The catalog visibility evaluator must also resolve the fallback once for all
// candidates.
func TestWorkspaceVisibilityResolvesEveryoneOnce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	workspaces := append([]int{seed.WorkspaceID}, insertActiveWorkspaces(t, db, 7)...)
	userID := insertColdUsers(t, db, 1)[0]

	probe := &failingEveryoneProbe{Database: db, fragment: everyoneRoleAssignmentsQuery}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(probe, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	visibility, err := service.WorkspaceVisibility(userID)
	if err != nil {
		t.Fatalf("WorkspaceVisibility: %v", err)
	}
	for _, workspaceID := range workspaces {
		ok, err := visibility.CanView(workspaceID)
		if err != nil {
			t.Fatalf("CanView(%d): %v", workspaceID, err)
		}
		if ok {
			t.Fatalf("implicit view granted for workspace %d while the Everyone table was unavailable", workspaceID)
		}
	}
	if got := probe.attempts.Load(); got != 1 {
		t.Fatalf("Everyone lookup attempted %d times across %d candidates, want 1", got, len(workspaces))
	}
}

// A global permission check builds only the user's own grants, so it must
// succeed even when the instance-global Everyone table cannot be loaded.
func TestGlobalPermissionCheckIsIndependentOfEveryoneTable(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	userID := insertColdUsers(t, db, 1)[0]
	grantGlobalPermission(t, db, userID, globalPermissionKey)

	failing := &failingPermissionQueryDatabase{Database: db, fragment: everyoneRoleAssignmentsQuery}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(failing, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	if _, err := service.GetUserEffectivePermissions(userID); err != nil {
		t.Fatalf("snapshot build depends on the Everyone table: %v", err)
	}
	allowed, err := service.HasGlobalPermission(userID, globalPermissionKey)
	if err != nil {
		t.Fatalf("HasGlobalPermission: %v", err)
	}
	if !allowed {
		t.Fatalf("granted global permission %q was not returned", globalPermissionKey)
	}
}

// Workspace defaults do come from the Everyone table, so a workspace check must
// deny rather than widen access when the table cannot be loaded.
func TestWorkspaceCheckFailsClosedWhenEveryoneTableUnavailable(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	userID := insertColdUsers(t, db, 1)[0]

	failing := &failingPermissionQueryDatabase{Database: db, fragment: everyoneRoleAssignmentsQuery}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(failing, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	ok, err := service.HasWorkspacePermission(userID, seed.WorkspaceID, models.PermissionItemView)
	if err != nil {
		t.Fatalf("HasWorkspacePermission returned an error instead of failing closed: %v", err)
	}
	if ok {
		t.Fatal("workspace check granted access while the Everyone table was unavailable")
	}
}

// A request that starts after a revocation must not share a still-registered
// flight from the previous generation. The flight is keyed by generation, so
// the post-invalidation build runs concurrently and returns the revoked state.
func TestPostInvalidationBuildStartsFresh(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	userID := insertColdUsers(t, db, 1)[0]
	grantGlobalPermission(t, db, userID, globalPermissionKey)

	blocking := &blockingSystemAdminProbe{
		Database: db,
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	service, err := NewPermissionService(blocking, config)
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = service.Close() })

	// Hold a build from the current generation open.
	oldDone := make(chan *models.UserPermissionCache, 1)
	go func() {
		snapshot, _ := service.buildAndStoreUserPermissionCache(userID)
		oldDone <- snapshot
	}()
	<-blocking.started

	// Revoke the grant and advance the permission generation.
	revokeGlobalPermission(t, db, userID, globalPermissionKey)
	if err := service.InvalidateUserCache(userID); err != nil {
		t.Fatalf("InvalidateUserCache: %v", err)
	}

	// A request that starts now must not join the previous generation's flight.
	newDone := make(chan *models.UserPermissionCache, 1)
	go func() {
		snapshot, _ := service.buildAndStoreUserPermissionCache(userID)
		newDone <- snapshot
	}()

	select {
	case snapshot := <-newDone:
		if snapshot.GlobalPermissions[globalPermissionKey] {
			t.Fatal("post-invalidation build returned the previous generation's snapshot")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("post-invalidation build joined the previous generation's flight")
	}

	close(blocking.release)
	oldSnapshot := <-oldDone
	if oldSnapshot.GlobalPermissions[globalPermissionKey] {
		t.Fatal("released build stored the revoked grant")
	}
}

// A role assignment that closes the implicit fallback must be observed through
// the generation bump rather than a per-build refresh.
func TestEveryoneTableFollowsRoleAssignmentInvalidation(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	service, _ := newPermissionServiceForTest(t, db)

	users := insertColdUsers(t, db, 2)
	target, locker := users[0], users[1]

	if ok, err := service.HasWorkspacePermission(target, seed.WorkspaceID, models.PermissionItemView); err != nil || !ok {
		t.Fatalf("open workspace item.view = %v, %v; want true", ok, err)
	}

	if _, err := db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, (SELECT id FROM workspace_roles WHERE builtin_key = ?), CURRENT_TIMESTAMP)
	`, locker, seed.WorkspaceID, models.RoleBuiltinViewer); err != nil {
		t.Fatalf("assign Viewer role: %v", err)
	}
	if err := service.OnUserPermissionChanged(locker); err != nil {
		t.Fatalf("OnUserPermissionChanged: %v", err)
	}

	if ok, err := service.HasWorkspacePermission(target, seed.WorkspaceID, models.PermissionItemView); err != nil || ok {
		t.Fatalf("locked-down workspace item.view = %v, %v; want false", ok, err)
	}
}

// Deactivating a workspace must stop implicit access without waiting for the
// snapshot TTL.
func TestEveryoneTableFollowsActiveWorkspaceInvalidation(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	service, _ := newPermissionServiceForTest(t, db)

	userID := insertColdUsers(t, db, 1)[0]
	if ok, err := service.HasWorkspacePermission(userID, seed.WorkspaceID, models.PermissionItemView); err != nil || !ok {
		t.Fatalf("active workspace item.view = %v, %v; want true", ok, err)
	}

	if _, err := db.Exec(`UPDATE workspaces SET active = false WHERE id = ?`, seed.WorkspaceID); err != nil {
		t.Fatalf("deactivate workspace: %v", err)
	}
	service.InvalidateActiveWorkspaceCache()

	if ok, err := service.HasWorkspacePermission(userID, seed.WorkspaceID, models.PermissionItemView); err != nil || ok {
		t.Fatalf("inactive workspace item.view = %v, %v; want false", ok, err)
	}
}
