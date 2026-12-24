//go:build test

package services_test

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func lifecycleUser(t *testing.T, db database.Database, name string, owner *int) int {
	t.Helper()
	id, err := repository.NewUserRepository(db).Create(repository.CreateUserParams{
		Email: name + "@example.test", Username: name, FirstName: name, LastName: "User",
		IsActive: true, EmailVerified: true, IsAgent: owner != nil, AgentOwnerUserID: owner,
	})
	if err != nil {
		t.Fatal(err)
	}
	return int(id)
}

func TestAdminUserLifecycleReadOnlyServiceRejectsMutations(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "read-only-owner", nil)
	active := false
	if _, err := services.NewUserReadService(db).UpdateAdmin(owner, services.AdminUserUpdate{IsActive: &active}); err == nil {
		t.Fatal("read-only constructor silently enabled lifecycle mutations")
	}
	user, err := repository.NewUserRepository(db).GetByID(owner)
	if err != nil {
		t.Fatal(err)
	}
	if !user.IsActive {
		t.Fatal("read-only service mutated user")
	}
	t.Run("nil lifecycle fails at construction", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("nil lifecycle dependency was accepted")
			}
		}()
		services.NewAdminUserService(db, nil)
	})
}

func TestAdminUserLifecycleExternalOwnershipPrecedesOffboardedGuard(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "managed-offboarded", nil)
	if _, err := db.ExecWrite(`UPDATE users SET scim_managed = true, is_active = false, offboarded_at = CURRENT_TIMESTAMP WHERE id = ?`, owner); err != nil {
		t.Fatal(err)
	}
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{})
	active := true
	_, err := services.NewAdminUserService(db, lifecycle).UpdateAdmin(owner, services.AdminUserUpdate{IsActive: &active})
	if !errors.Is(err, services.ErrUserManagedExternally) {
		t.Fatalf("error = %v, want external ownership denial", err)
	}
}

func TestAdminUserLifecycleDeactivationCascades(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "owner", nil)
	agent := lifecycleUser(t, db, "agent", &owner)
	other := lifecycleUser(t, db, "other", nil)
	tokens := auth.NewTokenManager(db, nil, 1)
	t.Cleanup(func() { _ = tokens.Close() })
	for _, id := range []int{owner, agent, other} {
		if _, err := tokens.CreateToken(id, models.APITokenCreate{Name: "lifecycle", Permissions: []string{"users:read"}}); err != nil {
			t.Fatal(err)
		}
	}
	active := false
	name := "Updated"
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{})
	result, err := services.NewAdminUserService(db, lifecycle).UpdateAdmin(owner, services.AdminUserUpdate{FirstName: &name, IsActive: &active})
	if err != nil {
		t.Fatal(err)
	}
	if result.User.IsActive || result.User.FirstName != name || !result.Before.IsActive {
		t.Fatalf("result = %+v", result)
	}
	for _, id := range []int{owner, agent, other} {
		user, err := repository.NewUserRepository(db).GetByID(id)
		if err != nil {
			t.Fatal(err)
		}
		wantActive := id == other
		if user.IsActive != wantActive {
			t.Errorf("user %d active = %v, want %v", id, user.IsActive, wantActive)
		}
		got, err := tokens.GetUserTokens(id)
		if err != nil {
			t.Fatal(err)
		}
		wantTokens := 0
		if id == other {
			wantTokens = 1
		}
		if len(got) != wantTokens {
			t.Errorf("user %d tokens = %d, want %d", id, len(got), wantTokens)
		}
	}
}

func TestAdminUserLifecycleCannotReactivateOffboardedUser(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	id := lifecycleUser(t, db, "retired", nil)
	if _, err := services.OffboardUser(db, id, nil); err != nil {
		t.Fatal(err)
	}
	before, err := repository.NewUserRepository(db).GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	active, name := true, "Resurrected"
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{})
	_, err = services.NewAdminUserService(db, lifecycle).UpdateAdmin(id, services.AdminUserUpdate{IsActive: &active, FirstName: &name})
	if !errors.Is(err, services.ErrUserOffboarded) {
		t.Fatalf("error = %v, want ErrUserOffboarded", err)
	}
	after, err := repository.NewUserRepository(db).GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if after.IsActive || after.FirstName != before.FirstName || after.Email != before.Email {
		t.Fatalf("offboarded identity changed: before=%+v after=%+v", before, after)
	}
}

type adminLifecycleFailureDB struct {
	database.Database
	failSQL     string
	commitError bool
	err         error
}

func (db adminLifecycleFailureDB) Begin() (database.Tx, error) {
	tx, err := db.Database.Begin()
	if err != nil {
		return nil, err
	}
	return adminLifecycleFailureTx{Tx: tx, db: db}, nil
}

type adminLifecycleFailureTx struct {
	database.Tx
	db adminLifecycleFailureDB
}

func (tx adminLifecycleFailureTx) Exec(query string, args ...any) (sql.Result, error) {
	if tx.db.failSQL != "" && strings.Contains(query, tx.db.failSQL) {
		return nil, tx.db.err
	}
	return tx.Tx.Exec(query, args...)
}

func (tx adminLifecycleFailureTx) ExecWrite(query string, args ...any) (sql.Result, error) {
	return tx.Exec(query, args...)
}

func (tx adminLifecycleFailureTx) Commit() error {
	if tx.db.commitError {
		return tx.db.err
	}
	return tx.Tx.Commit()
}

func TestAdminUserLifecycleProfileAndStatusRollbackTogether(t *testing.T) {
	for _, failure := range []string{"cascade", "commit"} {
		t.Run(failure, func(t *testing.T) {
			db := testutils.CreateTestDB(t, true).DB
			owner := lifecycleUser(t, db, "rollback", nil)
			agent := lifecycleUser(t, db, "rollback-agent", &owner)
			tokens := auth.NewTokenManager(db, nil, 1)
			t.Cleanup(func() { _ = tokens.Close() })
			if _, err := tokens.CreateToken(owner, models.APITokenCreate{Name: "rollback", Permissions: []string{"users:read"}}); err != nil {
				t.Fatal(err)
			}
			injected := fmt.Errorf("injected %s failure", failure)
			failing := adminLifecycleFailureDB{Database: db, err: injected, commitError: failure == "commit"}
			if failure == "cascade" {
				failing.failSQL = "DELETE FROM api_tokens"
			}
			active, name := false, "Must roll back"
			hooks := 0
			lifecycle := services.NewUserDeactivationService(failing, services.UserDeactivationInvalidators{
				Tokens: func([]int) { hooks++ }, Sessions: func(int) { hooks++ }, Permissions: func(int) { hooks++ },
			})
			_, err := services.NewAdminUserService(failing, lifecycle).UpdateAdmin(owner, services.AdminUserUpdate{FirstName: &name, IsActive: &active})
			if !errors.Is(err, injected) {
				t.Fatalf("error = %v, want %v", err, injected)
			}
			if hooks != 0 {
				t.Fatalf("rollback published %d cache hooks", hooks)
			}
			for _, id := range []int{owner, agent} {
				user, err := repository.NewUserRepository(db).GetByID(id)
				if err != nil {
					t.Fatal(err)
				}
				if !user.IsActive || user.FirstName == name {
					t.Errorf("rollback failed for user: %+v", user)
				}
			}
			remaining, err := tokens.GetUserTokens(owner)
			if err != nil {
				t.Fatal(err)
			}
			if len(remaining) != 1 {
				t.Fatalf("tokens after rollback = %d, want 1", len(remaining))
			}
		})
	}
}

func TestAdminUserLifecycleCacheHooksObserveCommittedState(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "cached-owner", nil)
	agent := lifecycleUser(t, db, "cached-agent", &owner)
	inactiveAgent := lifecycleUser(t, db, "inactive-agent", &owner)
	if err := repository.NewUserRepository(db).SetActive(inactiveAgent, false); err != nil {
		t.Fatal(err)
	}
	wantActive := false
	sessions := map[int]int{}
	permissions, tokenHooks := 0, 0
	checkCommitted := func() {
		t.Helper()
		user, err := repository.NewUserRepository(db).GetByID(owner)
		if err != nil {
			t.Fatal(err)
		}
		if user.IsActive != wantActive {
			t.Fatalf("hook observed uncommitted state: active=%v", user.IsActive)
		}
	}
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{
		Tokens:   func([]int) { checkCommitted(); tokenHooks++ },
		Sessions: func(id int) { checkCommitted(); sessions[id]++ },
		Permissions: func(id int) {
			checkCommitted()
			if id != owner {
				t.Errorf("permission owner=%d", id)
			}
			permissions++
		},
	})
	service := services.NewAdminUserService(db, lifecycle)
	for i := 0; i < 2; i++ {
		if _, err := service.UpdateAdmin(owner, services.AdminUserUpdate{IsActive: &wantActive}); err != nil {
			t.Fatal(err)
		}
	}
	if sessions[owner] != 2 || sessions[agent] != 2 || sessions[inactiveAgent] != 2 || permissions != 2 || tokenHooks != 2 {
		t.Fatalf("deactivation hooks: sessions=%v permissions=%d tokens=%d", sessions, permissions, tokenHooks)
	}
	wantActive = true
	if _, err := service.UpdateAdmin(owner, services.AdminUserUpdate{IsActive: &wantActive}); err != nil {
		t.Fatal(err)
	}
	if sessions[owner] != 3 || permissions != 3 || tokenHooks != 3 {
		t.Fatal("activation did not invalidate security caches")
	}
	name := "Profile only"
	if _, err := service.UpdateAdmin(owner, services.AdminUserUpdate{FirstName: &name}); err != nil {
		t.Fatal(err)
	}
	if sessions[owner] != 3 || permissions != 3 || tokenHooks != 3 {
		t.Fatal("profile-only update published lifecycle hooks")
	}
}

func TestAdminUserLifecycleInvalidatesOwnerAndAgentPermissions(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "permission-owner", nil)
	agent := lifecycleUser(t, db, "permission-agent", &owner)
	permissions, err := services.NewPermissionService(db, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	before := map[int]*models.UserPermissionCache{}
	for _, id := range []int{owner, agent} {
		before[id], err = permissions.GetUserEffectivePermissions(id)
		if err != nil {
			t.Fatal(err)
		}
	}
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{
		Permissions: func(id int) {
			if err := permissions.InvalidateUserCache(id); err != nil {
				t.Error(err)
			}
		},
	})
	active := false
	if _, err := services.NewAdminUserService(db, lifecycle).UpdateAdmin(owner, services.AdminUserUpdate{IsActive: &active}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{owner, agent} {
		after, err := permissions.GetUserEffectivePermissions(id)
		if err != nil {
			t.Fatal(err)
		}
		if !after.CachedAt.After(before[id].CachedAt) {
			t.Errorf("user %d permission cache was not rebuilt", id)
		}
	}
}

func TestAdminUserLifecycleConcurrentProfilePatchesPreserveBothChanges(t *testing.T) {
	db := testutils.CreateTestDB(t, true).DB
	owner := lifecycleUser(t, db, "concurrent-owner", nil)
	lifecycle := services.NewUserDeactivationService(db, services.UserDeactivationInvalidators{})
	service := services.NewAdminUserService(db, lifecycle)
	// SQLite serializes writers on its single write connection; PostgreSQL
	// requires the SELECT FOR UPDATE lock before reading either profile.
	first, last := "Concurrent first", "Concurrent last"
	start := make(chan struct{})
	errors := make(chan error, 2)
	for _, patch := range []services.AdminUserUpdate{{FirstName: &first}, {LastName: &last}} {
		go func() {
			<-start
			_, err := service.UpdateAdmin(owner, patch)
			errors <- err
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
	}
	user, err := repository.NewUserRepository(db).GetByID(owner)
	if err != nil {
		t.Fatal(err)
	}
	if user.FirstName != first || user.LastName != last {
		t.Fatalf("concurrent patch lost changes: %+v", user)
	}
}
