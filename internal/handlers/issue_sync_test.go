//go:build test

package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"windshift/internal/models"
	"windshift/internal/scm"
	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestIssueSyncItemsPages(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	data := db.SeedTestData(t)
	provider := testutils.InsertID(t, db, `INSERT INTO scm_providers (slug,name,provider_type,auth_method,enabled) VALUES ('pages','Pages','github','pat',true)`)
	conn := testutils.InsertID(t, db, `INSERT INTO workspace_scm_connections (workspace_id,scm_provider_id) VALUES (?,?)`, data.WorkspaceID, provider)
	repo := testutils.InsertID(t, db, `INSERT INTO workspace_repositories (workspace_scm_connection_id,repository_external_id,repository_name,repository_url) VALUES (?,'1','org/project','https://example.org/org/project')`, conn)
	config := testutils.InsertID(t, db, `INSERT INTO issue_sync_configs (workspace_repository_id) VALUES (?)`, repo)
	// A linked item moved out of the workspace must not leak through rows or totals.
	other := testutils.InsertID(t, db, `INSERT INTO workspaces (name,key,owner_id) VALUES ('Other','OTHER',?)`, data.UserID)
	createItem := func(workspaceID, number int, title string) int64 {
		t.Helper()
		id, err := services.CreateItem(db, services.ItemCreationParams{
			WorkspaceID: workspaceID, PinnedItemNumber: &number, Title: title,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	moved := createItem(other, 1, "Private")
	if _, err := db.Exec(`INSERT INTO issue_sync_items (issue_sync_config_id,item_id,github_issue_number,github_issue_id,github_issue_url)
		VALUES (?,?,28,28,'https://example.org')`, config, moved); err != nil {
		t.Fatal(err)
	}
	for number := 27; number > 0; number-- {
		item := createItem(data.WorkspaceID, 100+number, fmt.Sprintf("Task %d", number))
		if _, err := db.Exec(`INSERT INTO issue_sync_items (issue_sync_config_id,item_id,github_issue_number,github_issue_id,github_issue_url) VALUES (?,?,?,?,'https://example.org')`, config, item, number, number); err != nil {
			t.Fatal(err)
		}
	}
	h := NewIssueSyncHandler(scm.NewIssueSyncService(db, nil), nil, nil)
	t.Run("partial progress survives service restart", func(t *testing.T) {
		if _, err := db.Exec(`UPDATE issue_sync_configs SET last_sync_error='rate limited',
			sync_progress='{"phase":"comments","next_page":3,"pages_completed":9,"remaining_pages":5,"failures":1,"retry_at":"2026-12-19T08:00:00Z"}' WHERE id=?`, config); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", strconv.Itoa(data.WorkspaceID))
		w := httptest.NewRecorder()
		h.GetSyncStatus(w, testutils.WithAuthContext(r, &models.User{ID: data.UserID}))
		var status struct {
			Running  bool                     `json:"running"`
			Progress models.IssueSyncProgress `json:"progress"`
			Error    string                   `json:"last_sync_error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		p := status.Progress
		if w.Code != 200 || status.Running || status.Error != "rate limited" || p.Phase != "comments" || p.PagesCompleted != 9 || p.RemainingPages == nil || *p.RemainingPages != 5 || p.Failures != 1 || p.RetryAt == nil {
			t.Fatalf("unexpected status %d %s", w.Code, w.Body)
		}
	})
	for _, tc := range []struct {
		query       string
		start, size int
	}{
		{"", 1, 25}, {"?page=2", 26, 2}, {"?page=3&page_size=10", 21, 7}, {"?page=4&page_size=10", 0, 0},
		{"?page_size=101", 0, -1}, {"?page_size=-1", 0, -1}, {"?page_size=bad", 0, -1}, {"?page=0", 0, -1}, {"?page=9223372036854775807", 0, -1},
	} {
		t.Run(tc.query, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/"+tc.query, nil)
			r.SetPathValue("id", strconv.Itoa(data.WorkspaceID))
			w := httptest.NewRecorder()
			h.GetSyncedItems(w, testutils.WithAuthContext(r, &models.User{ID: data.UserID}))
			if tc.size < 0 {
				if w.Code != http.StatusBadRequest {
					t.Fatalf("expected 400, got %d", w.Code)
				}
				return
			}
			var links []models.IssueSyncItem
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &links) != nil || links == nil || len(links) != tc.size || w.Header().Get("X-Total-Count") != "27" {
				t.Fatalf("status %d, total %q, %d links: %.150s", w.Code, w.Header().Get("X-Total-Count"), len(links), w.Body)
			}
			for i, link := range links {
				n := tc.start + i
				if link.GitHubIssueNumber != n || link.ItemTitle != fmt.Sprintf("Task %d", n) || link.WorkspaceItemNumber != 100+n || link.WorkspaceKey == "" {
					t.Fatalf("wrong row: %+v", link)
				}
			}
		})
	}
}

func TestIssueSyncConfigValidation(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	data := db.SeedTestData(t)
	insert := func(query string, args ...any) int {
		t.Helper()
		return testutils.InsertID(t, db, query, args...)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	other := insert(`INSERT INTO workspaces (name, key) VALUES ('Other', 'OTHER')`)
	provider := insert(`INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled) VALUES ('sync', 'Sync', 'github', 'pat', true)`)
	repo := func(workspace int) int {
		connection := insert(`INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id) VALUES (?, ?)`, workspace, provider)
		return insert(`INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url) VALUES (?, '1', 'org/repo', 'https://example.org/org/repo')`, connection)
	}
	localRepo, foreignRepo := repo(data.WorkspaceID), repo(other)
	alternateRepo := insert(`INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		SELECT workspace_scm_connection_id, '2', 'org/another', 'https://example.org/org/another' FROM workspace_repositories WHERE id = ?`, localRepo)
	exec(`UPDATE workspaces SET restrict_assignees_to_members = true WHERE id = ?`, data.WorkspaceID)
	exec(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, 1)`, data.WorkspaceID)
	itemType := insert(`INSERT INTO item_types (name) VALUES ('Synced')`)
	otherType := insert(`INSERT INTO item_types (name) VALUES ('Unavailable')`)
	otherPriority := insert(`INSERT INTO priorities (name) VALUES ('Unavailable')`)
	exec(`INSERT INTO configuration_set_priorities (configuration_set_id, priority_id) VALUES (1, ?) ON CONFLICT DO NOTHING`, data.PriorityID)
	workflow := insert(`INSERT INTO workflows (name) VALUES ('Sync workflow')`)
	exec(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, workflow_id) VALUES (1, ?, ?)`, itemType, workflow)
	open := insert(`INSERT INTO statuses (name, category_id) VALUES ('Imported', ?)`, data.StatusCategoryID)
	closed := insert(`INSERT INTO statuses (name, category_id) VALUES ('Archived issue', ?)`, data.StatusCategoryID)
	exec(`INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id) VALUES (?, ?, ?)`, workflow, open, closed)
	label := insert(`INSERT INTO labels (name, color) VALUES ('sync', 'abcdef')`)
	milestone := insert(`INSERT INTO milestones (name, workspace_id, is_global) VALUES ('Local', ?, false)`, data.WorkspaceID)
	foreignMilestone := insert(`INSERT INTO milestones (name, workspace_id, is_global) VALUES ('Foreign', ?, false)`, other)
	outsider := insert(`INSERT INTO users (username, email, first_name, last_name, password_hash, is_active) VALUES ('outside', 'outside@example.org', 'Out', 'Side', 'unused', true)`)
	perms, err := services.NewPermissionService(db, services.PermissionCacheConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = perms.Close() })
	var denied atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer workspace-token" {
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL)
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/repos/org/repo":
			_, _ = w.Write([]byte(`{"full_name":"org/repo","permissions":{"push":true}}`))
		case "/repos/org/repo/issues":
			if denied.Load() {
				http.Error(w, "private response", 403)
				return
			}
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected probe %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(remote.Close)
	enc := sso.NewSecretEncryption("issue-sync-test-secret-with-enough-length")
	token, err := enc.Encrypt("workspace-token")
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE scm_providers SET base_url=? WHERE id=?`, remote.URL, provider)
	exec(`UPDATE workspace_scm_connections SET personal_access_token_encrypted=? WHERE workspace_id=?`, token, data.WorkspaceID)
	svc := scm.NewIssueSyncService(db, enc)
	svc.SetWorkspaceUsers(services.NewWorkspaceUserResolver(db, perms))
	h := NewIssueSyncHandler(svc, perms, nil)
	send := func(t *testing.T, method string, body map[string]any, code int, field string) {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/", bytes.NewReader(payload))
		r.SetPathValue("id", strconv.Itoa(data.WorkspaceID))
		r = testutils.WithAuthContext(r, &models.User{ID: data.UserID})
		w := httptest.NewRecorder()
		if method == http.MethodPost {
			h.CreateSyncConfig(w, r)
		} else {
			h.UpdateSyncConfig(w, r)
		}
		if w.Code != code || !strings.Contains(w.Body.String(), field) {
			t.Fatalf("want %d mentioning %q, got %d: %.200s", code, field, w.Code, w.Body.String())
		}
	}
	t.Run("foreign repository", func(t *testing.T) {
		send(t, "POST", map[string]any{"workspace_repository_id": foreignRepo}, 400, "workspace_repository_id")
	})
	send(t, "POST", map[string]any{"workspace_repository_id": localRepo, "sync_enabled": true}, 400, "default_item_type_id")
	send(t, "POST", map[string]any{"workspace_repository_id": localRepo, "status_mapping": `[]`}, 400, "status_mapping")
	statuses := fmt.Sprintf(`{"open":%d,"closed":%d}`, open, closed)
	valid := map[string]any{
		"workspace_repository_id": localRepo, "sync_enabled": true,
		"default_item_type_id": itemType, "default_priority_id": data.PriorityID,
		"status_mapping": statuses, "reverse_status_mapping": fmt.Sprintf(`{"%d":"closed"}`, closed),
		"assignee_mappings":  fmt.Sprintf(`{"octo":%d}`, data.UserID),
		"milestone_mappings": fmt.Sprintf(`{"12":%d}`, milestone),
		"label_sync_mode":    "mapped", "label_mappings": fmt.Sprintf(`[{"github_label":"bug","windshift_label_id":%d}]`, label),
		"filter_labels": `["bug"]`,
	}
	for _, repoID := range []int{foreignRepo, localRepo} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"workspace_repository_id":%d}`, repoID)))
		r.SetPathValue("id", strconv.Itoa(data.WorkspaceID))
		w := httptest.NewRecorder()
		h.Preflight(w, testutils.WithAuthContext(r, &models.User{ID: data.UserID}))
		if repoID == foreignRepo && (w.Code != 400 || !strings.Contains(w.Body.String(), "workspace_repository_id")) ||
			repoID == localRepo && (w.Code != 200 || !strings.Contains(w.Body.String(), `"issue_read":true`)) {
			t.Fatalf("preflight repo %d: %d %s", repoID, w.Code, w.Body)
		}
	}
	denied.Store(true)
	send(t, "POST", valid, 400, "read issues")
	if cfg, err := svc.GetSyncConfigForWorkspace(t.Context(), data.WorkspaceID); err != nil || cfg != nil {
		t.Fatalf("preview or rejected save created config: %+v %v", cfg, err)
	}
	denied.Store(false)
	send(t, "POST", map[string]any{"workspace_repository_id": localRepo}, 201, "")
	for _, tc := range []struct {
		field string
		value any
	}{
		{"workspace_repository_id", alternateRepo}, {"workspace_repository_id", foreignRepo},
		{"workspace_repository_id", 0}, {"reverse_status_mapping", nil},
		{"default_item_type_id", nil}, {"default_item_type_id", otherType}, {"default_priority_id", otherPriority},
		{"status_mapping", []int{1}}, {"status_mapping", `[]`}, {"status_mapping", `null`}, {"status_mapping", `{} {}`},
		{"status_mapping", `{"open":"1","closed":2}`}, {"status_mapping", `{"open":0,"closed":2}`},
		{"status_mapping", `{}`}, {"status_mapping", fmt.Sprintf(`{"open":%d}`, open)},
		{"status_mapping", fmt.Sprintf(`{"closed":%d}`, closed)},
		{"status_mapping", fmt.Sprintf(`{"open":%d,"closed":%d}`, open, data.StatusID)},
		{"status_mapping", fmt.Sprintf(`{"open":%d,"closed":%d,"other":42}`, open, closed)},
		{"reverse_status_mapping", `[]`}, {"reverse_status_mapping", `{"bad":"open"}`},
		{"reverse_status_mapping", fmt.Sprintf(`{"0%d":"open"}`, open)},
		{"reverse_status_mapping", fmt.Sprintf(`{"%d":"merged"}`, open)},
		{"reverse_status_mapping", fmt.Sprintf(`{"%d":"open"}`, data.StatusID)},
		{"assignee_mappings", fmt.Sprintf(`{"octo":%d}`, outsider)},
		{"assignee_mappings", `{"octo":"1"}`}, {"milestone_mappings", `{"bad":1}`},
		{"milestone_mappings", fmt.Sprintf(`{"1":%d}`, foreignMilestone)},
		{"label_mappings", `{}`}, {"label_mappings", `[{"github_label":"bug","windshift_label_id":999999}]`},
		{"label_sync_mode", "unexpected"},
		{"filter_labels", `[null]`},
	} {
		t.Run(tc.field, func(t *testing.T) {
			body := make(map[string]any)
			for key, value := range valid {
				body[key] = value
			}
			body[tc.field] = tc.value
			send(t, "PUT", body, 400, tc.field)
		})
	}
	exec(`UPDATE workspace_repositories SET is_active = false WHERE id = ?`, localRepo)
	send(t, "PUT", valid, 400, "workspace_repository_id")
	exec(`UPDATE workspace_repositories SET is_active = true WHERE id = ?`, localRepo)
	cfg, err := svc.GetSyncConfigForWorkspace(t.Context(), data.WorkspaceID)
	if err != nil || cfg == nil || cfg.SyncEnabled || cfg.StatusMapping != "{}" {
		t.Fatalf("invalid update changed draft: %+v, %v", cfg, err)
	}
	// Exercise an enabled save without launching the initial background import.
	exec(`UPDATE issue_sync_configs SET sync_enabled = true WHERE id = ?`, cfg.ID)
	denied.Store(true)
	send(t, "PUT", valid, 400, "read issues")
	cfg, err = svc.GetSyncConfigForWorkspace(t.Context(), data.WorkspaceID)
	if err != nil || cfg.StatusMapping != "{}" {
		t.Fatalf("failed preflight wrote config: %+v %v", cfg, err)
	}
	denied.Store(false)
	send(t, "PUT", valid, 200, `"webhook":"no_callback"`)
	cfg, err = svc.GetSyncConfigForWorkspace(t.Context(), data.WorkspaceID)
	if err != nil || cfg == nil || !cfg.SyncEnabled || cfg.StatusMapping != statuses || cfg.DefaultItemTypeID == nil || *cfg.DefaultItemTypeID != itemType {
		t.Fatalf("saved config: %+v, %v", cfg, err)
	}
	denied.Store(true)
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", strconv.Itoa(data.WorkspaceID))
	w := httptest.NewRecorder()
	h.TriggerSync(w, testutils.WithAuthContext(r, &models.User{ID: data.UserID}))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "read issues") || strings.Contains(w.Body.String(), "private response") {
		t.Fatalf("manual preflight: %d %s", w.Code, w.Body)
	}
	cfg, err = svc.GetSyncConfigForWorkspace(t.Context(), data.WorkspaceID)
	if err != nil || cfg.LastFullSyncAt != nil || cfg.Progress.Phase != "" {
		t.Fatalf("manual preflight started import: %+v %v", cfg, err)
	}
	for _, kind := range []string{"github", "gitea"} {
		t.Run(kind+" hook recovery", func(t *testing.T) {
			var registrations, probes atomic.Int32
			hooks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base, auth := "/repos/org/repo", "Bearer workspace-token"
				if kind == "gitea" {
					base, auth = "/api/v1"+base, "token workspace-token"
				}
				if r.Header.Get("Authorization") != auth {
					t.Error("wrong webhook credential")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET " + base:
					probes.Add(1)
					_, _ = w.Write([]byte(`{"full_name":"org/repo","permissions":{"admin":true}}`))
				case "GET " + base + "/issues", "GET " + base + "/hooks":
					_, _ = w.Write([]byte(`[]`))
				case "POST " + base + "/hooks":
					if registrations.Add(1) == 1 {
						http.Error(w, "private response", 403)
						return
					}
					w.WriteHeader(201)
					_, _ = w.Write([]byte(`{"id":91,"active":true}`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(404)
				}
			}))
			defer hooks.Close()
			exec(`UPDATE scm_providers SET provider_type=?,base_url=? WHERE id=?`, kind, hooks.URL, provider)
			const callback = "https://windshift.test"
			svc.SetWebhookBaseURL(callback)
			h.SetWebhookProvisioner(NewSCMItemLinksHandler(db, enc, perms, callback, nil))
			send(t, "PUT", valid, 200, `"webhook":"denied"`)
			state, err := svc.GetWebhookState(t.Context(), localRepo)
			if err != nil || state.Configured || !strings.Contains(state.ProvisionError, "polling only") || strings.Contains(state.ProvisionError, "private response") {
				t.Fatalf("denied hook: %+v %v", state, err)
			}
			if err := svc.SyncAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if probes.Load() != 1 || registrations.Load() != 1 {
				t.Fatal("poll repeated preflight or registration")
			}
			send(t, "PUT", valid, 200, `"webhook":"allowed"`)
			state, err = svc.GetWebhookState(t.Context(), localRepo)
			if err != nil || !state.Subscribed || state.ProvisionFailed || state.ProvisionError != "" || registrations.Load() != 2 {
				t.Fatalf("recovered hook: %+v %v", state, err)
			}
			exec(`DELETE FROM scm_webhooks WHERE workspace_repository_id=?`, localRepo)
		})
	}
	exec(`UPDATE users SET is_active = false WHERE id = ?`, data.UserID)
	send(t, "PUT", map[string]any{"sync_enabled": true, "default_item_type_id": itemType}, 400, "assignee_mappings")
}
