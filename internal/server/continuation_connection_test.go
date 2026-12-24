//go:build test

package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"windshift/internal/scm"
	"windshift/internal/sso"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestPRContinuationWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &testutils.TransactionPoolGuard{Database: tdb.GetDatabase(), GuardReadCursors: true}
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/repos/org/repo/pulls/12" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected SCM request: %s %s, auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if stats := db.GetDB().Stats(); stats.InUse != 0 {
			t.Errorf("remote I/O retains %d database connections", stats.InUse)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"number":12,"state":"open","merged":false,"head":{"ref":"feature/continue"}}`)
	}))
	t.Cleanup(remote.Close)
	encryption := sso.NewSecretEncryption("continuation-connection-test-secret")
	token, err := encryption.Encrypt("test-token")
	if err != nil {
		t.Fatal(err)
	}
	w := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Continuation', 'CONT')`)
	item, err := factory.NewTestFactory(db).CreateItem(factory.CreateItemOpts{WorkspaceID: w, Title: "Continue"})
	if err != nil {
		t.Fatal(err)
	}
	provider := testutils.InsertID(t, db, `INSERT INTO scm_providers (slug, name, provider_type, auth_method, base_url, personal_access_token_encrypted, enabled) VALUES ('continuation', 'Continuation', 'github', 'pat', ?, ?, true)`, remote.URL, token)
	connection := testutils.InsertID(t, db, `INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id) VALUES (?, ?)`, w, provider)
	repo := testutils.InsertID(t, db, `INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url) VALUES (?, 'repo', 'org/repo', 'https://git.example/org/repo')`, connection)
	if _, err := db.ExecWrite(`INSERT INTO item_scm_links (item_id, workspace_repository_id, link_type, external_id, state) VALUES (?, ?, 'pull_request', '12', 'open')`, item, repo); err != nil {
		t.Fatal(err)
	}
	resolver := &itemPRContinuationResolver{db: db, cr: scm.NewCredentialResolver(db, encryption)}
	for _, userID := range []int{0, 1} {
		got, err := resolver.ContinuationForItemAsUser(t.Context(), item, userID, []string{"org/repo"})
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || got.PRNumber != 12 || got.RepoSlug != "org/repo" || got.HeadBranch != "feature/continue" {
			t.Fatalf("continuation = %+v", got)
		}
	}
	got, err := resolver.ContinuationForItemAsUser(t.Context(), item, 1, []string{"other/repo"})
	if err != nil || got != nil || requests.Load() != 2 {
		t.Fatalf("filtered continuation=%+v error=%v requests=%d", got, err, requests.Load())
	}
}
