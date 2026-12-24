//go:build test

package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/contextkeys"
	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

type rotatingForgejoHooks struct {
	mu        sync.Mutex
	hooks     map[int64][]string
	nextID    int64
	failNext  atomic.Bool
	deletions atomic.Int32
}

func (f *rotatingForgejoHooks) handler(t *testing.T) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		var body struct {
			Events []string `json:"events"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		id := f.nextID
		f.nextID++
		f.hooks[id] = body.Events
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": id, "events": body.Events, "active": true,
			"config": map[string]string{"url": "https://windshift.test/api/scm/webhooks/gitea/key"},
		})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/v1/repos/acme/widget/hooks/"), 10, 64)
		if err != nil {
			http.NotFound(w, nil)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.mu.Lock()
			events, ok := f.hooks[id]
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, nil)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": id, "events": events, "active": true,
				"config": map[string]string{"url": "https://windshift.test/api/scm/webhooks/gitea/key"},
			})
		case http.MethodDelete:
			if f.failNext.Swap(false) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			f.mu.Lock()
			delete(f.hooks, id)
			f.mu.Unlock()
			f.deletions.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func (f *rotatingForgejoHooks) ids() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]int64, 0, len(f.hooks))
	for id := range f.hooks {
		ids = append(ids, id)
	}
	return ids
}

func TestRotateRepoWebhookRetriesAFailedReplacementCleanup(t *testing.T) {
	forgejo := &rotatingForgejoHooks{
		hooks:  map[int64][]string{1: {"push", "pull_request", "release"}},
		nextID: 2,
	}
	srv := httptest.NewServer(forgejo.handler(t))
	defer srv.Close()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)

	encryption := sso.NewSecretEncryption("test-session-secret")
	patEnc, err := encryption.Encrypt("pat")
	if err != nil {
		t.Fatalf("encrypt PAT: %v", err)
	}
	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (
			slug, name, provider_type, auth_method, enabled, base_url, personal_access_token_encrypted
		) VALUES ('forgejo-rotation', 'Forgejo', 'gitea', 'pat', true, ?, ?)
	`, srv.URL, patEnc)
	connectionID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)`, data.WorkspaceID, providerID)
	repoID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_repositories
			(workspace_scm_connection_id, repository_external_id, repository_name, repository_url, default_branch)
		VALUES (?, '7', 'acme/widget', ?, 'main')
	`, connectionID, srv.URL+"/acme/widget")
	events, _ := json.Marshal([]string{"push", "pull_request", "release"})
	if _, err := tdb.Exec(`
		INSERT INTO scm_webhooks (
			workspace_repository_id, webhook_key, webhook_external_id, webhook_secret_encrypted, events
		) VALUES (?, 'key-initial', '1', 'irrelevant-for-replacement', ?)
	`, repoID, string(events)); err != nil {
		t.Fatalf("seed webhook config: %v", err)
	}

	permissions, err := services.NewPermissionService(tdb.Database, services.PermissionCacheConfig{
		TTL: time.Minute, MaxCacheSize: 8, WarmupOnStartup: false, PreWarmActive: false, BatchSize: 10,
	})
	if err != nil {
		t.Fatalf("NewPermissionService: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	handler := NewSCMItemLinksHandler(tdb.Database, encryption, permissions, "https://windshift.test", nil)
	user := &models.User{ID: data.UserID, Username: "testuser", Email: "test@example.com", IsActive: true}

	rotate := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/workspace-repositories/1/webhook/rotate", nil)
		req.SetPathValue("repoId", strconv.Itoa(repoID))
		req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, user))
		recorder := httptest.NewRecorder()
		handler.RotateRepoWebhookSecret(recorder, req)
		return recorder
	}

	forgejo.failNext.Store(true)
	first := rotate()
	if first.Code != http.StatusOK {
		t.Fatalf("first rotation status = %d, body = %s", first.Code, first.Body.String())
	}
	var firstBody repoWebhookConfigResponse
	if err := json.NewDecoder(first.Body).Decode(&firstBody); err != nil {
		t.Fatalf("decode first rotation response: %v", err)
	}
	if !firstBody.PendingCleanup {
		t.Fatal("failed replacement cleanup was not surfaced in the response")
	}
	if got := len(forgejo.ids()); got != 2 {
		t.Fatalf("remote hooks after failed cleanup = %d, want 2 (old hook still present)", got)
	}

	second := rotate()
	if second.Code != http.StatusOK {
		t.Fatalf("retry rotation status = %d, body = %s", second.Code, second.Body.String())
	}
	var secondBody repoWebhookConfigResponse
	if err := json.NewDecoder(second.Body).Decode(&secondBody); err != nil {
		t.Fatalf("decode retry response: %v", err)
	}
	if secondBody.PendingCleanup {
		t.Fatal("retry still reports pending cleanup after the deletion succeeded")
	}
	ids := forgejo.ids()
	if len(ids) != 1 {
		t.Fatalf("remote hooks after retry = %v, want exactly one", ids)
	}

	config, err := handler.webhookRepo.GetConfig(context.Background(), repoID)
	if err != nil {
		t.Fatalf("load local webhook config: %v", err)
	}
	if config.PendingExternalID != "" {
		t.Fatalf("pending external id = %q after retry", config.PendingExternalID)
	}
	if fmt.Sprintf("%d", ids[0]) != config.ExternalID {
		t.Fatalf("local external id %q does not match the remaining remote hook %d", config.ExternalID, ids[0])
	}
}
