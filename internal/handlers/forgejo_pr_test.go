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

const (
	prSource = "feature/refresh"
	prBase   = "main"
	prTitle  = "Check linked revisions"
	prBody   = "Verify background refresh without an item key."
)

type forgejoPRFixture struct {
	url, repo, token, externalID, source string
}

func verifyForgejoPR(t *testing.T, f forgejoPRFixture, checkAndAdvance func(number int) (first, second string), closePR func(number int)) {
	t.Helper()
	ctx := t.Context()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	data := db.SeedTestData(t)
	perms, err := services.NewPermissionService(db, services.PermissionCacheConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = perms.Close() })
	enc := sso.NewSecretEncryption("forgejo-pr-test-encryption-key")
	token, err := enc.Encrypt(f.token)
	if err != nil {
		t.Fatal(err)
	}
	provider := testutils.InsertID(t, db, `INSERT INTO scm_providers(slug,name,provider_type,auth_method,enabled,base_url) VALUES ('forgejo-pr','Forgejo','gitea','pat',true,?)`, f.url)
	connection := testutils.InsertID(t, db, `INSERT INTO workspace_scm_connections(workspace_id,scm_provider_id,enabled,personal_access_token_encrypted) VALUES (?,?,true,?)`, data.WorkspaceID, provider, token)
	repo := testutils.InsertID(t, db, `INSERT INTO workspace_repositories(workspace_scm_connection_id,repository_external_id,repository_name,repository_url,default_branch) VALUES (?,?,?,?,?)`, connection, f.externalID, f.repo, f.url+"/"+f.repo, prBase)
	if _, err = db.Exec(`INSERT INTO workspace_configuration_sets(workspace_id,configuration_set_id) VALUES (?,1)`, data.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	id, err := services.CreateItem(db, services.ItemCreationParams{WorkspaceID: data.WorkspaceID, Title: "Explicit PR target", StatusID: &data.StatusID, CreatorID: &data.UserID})
	if err != nil {
		t.Fatal(err)
	}
	item := int(id)
	background := scm.NewSyncService(db, enc)
	branch, err := background.CreateItemSCMLink(ctx, item, repo, "branch", f.source, f.url+"/"+f.repo+"/src/branch/"+f.source, f.source)
	if err != nil {
		t.Fatal(err)
	}
	h := NewSCMItemLinksHandler(db, enc, perms, "https://windshift.test", nil)
	body, _ := json.Marshal(map[string]string{"pr_title": prTitle, "pr_body": prBody, "base_branch": prBase})
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	r.SetPathValue("linkId", strconv.Itoa(branch))
	w := httptest.NewRecorder()
	h.CreatePRFromBranch(w, testutils.WithAuthContext(r, &models.User{ID: data.UserID}))
	var created CreatePRFromBranchResponse
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.PRLink == nil {
		t.Fatalf("CreatePRFromBranch: %d %s", w.Code, w.Body)
	}
	wantURL := fmt.Sprintf("%s/%s/pulls/%d", f.url, f.repo, created.PRNumber)
	link := created.PRLink
	if created.PRNumber <= 0 || created.PRURL != wantURL || link.ExternalURL != wantURL || link.ItemID != item || link.WorkspaceRepositoryID != repo || link.ExternalID != strconv.Itoa(created.PRNumber) || link.LinkType != "pull_request" {
		t.Fatalf("unexpected PR link: %+v URL=%s", link, created.PRURL)
	}
	syncPR := func(wantState, wantSHA string) string {
		t.Helper()
		if err := background.SyncRepository(ctx, repo); err != nil {
			t.Fatal(err)
		}
		var state, sha, title string
		if err := db.QueryRow(`SELECT state,COALESCE(head_sha,''),title FROM item_scm_links WHERE id=? AND item_id=? AND workspace_repository_id=?`, link.ID, item, repo).Scan(&state, &sha, &title); err != nil {
			t.Fatal(err)
		}
		if state != wantState || sha == "" || (wantSHA != "" && sha != wantSHA) || title != prTitle {
			t.Fatalf("background PR #%d: state=%s head=%q title=%q, want %s head=%q", created.PRNumber, state, sha, title, wantState, wantSHA)
		}
		t.Logf("PR #%d %s -> %s: %s head=%s", created.PRNumber, f.source, prBase, state, sha)
		return sha
	}
	initial := syncPR("open", "")
	first, second := checkAndAdvance(created.PRNumber)
	if first != initial || first == second {
		t.Fatalf("first head=%s, remote revisions=%s -> %s", initial, first, second)
	}
	syncPR("open", second)
	closePR(created.PRNumber)
	syncPR("closed", second)

	var task, done int
	if err = db.QueryRow(`SELECT id FROM item_types WHERE name='Task'`).Scan(&task); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT id FROM statuses WHERE name='Done'`).Scan(&done); err != nil {
		t.Fatal(err)
	}
	issues := scm.NewIssueSyncService(db, enc)
	config, err := issues.CreateSyncConfig(ctx, data.WorkspaceID, data.UserID, models.IssueSyncConfigRequest{
		WorkspaceRepositoryID: repo, SyncEnabled: true, SyncComments: true, DefaultItemTypeID: &task,
		StatusMapping: fmt.Sprintf(`{"open":%d,"closed":%d}`, data.StatusID, done),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = issues.TriggerSync(ctx, config.ID); err != nil {
		t.Fatal(err)
	}
	var items, comments, prs, imports int
	if err = db.QueryRow(`SELECT (SELECT COUNT(*) FROM items WHERE workspace_id=?),
		(SELECT COUNT(*) FROM comments),(SELECT COUNT(*) FROM item_scm_links WHERE workspace_repository_id=? AND link_type='pull_request'),
		(SELECT COUNT(*) FROM issue_sync_items WHERE issue_sync_config_id=?)`, data.WorkspaceID, repo, config.ID).Scan(&items, &comments, &prs, &imports); err != nil {
		t.Fatal(err)
	}
	if items != 1 || comments != 0 || prs != 1 || imports != 0 {
		t.Fatalf("PR-only repository: items=%d comments=%d PR links=%d issue imports=%d", items, comments, prs, imports)
	}
}

func TestForgejoPRWithoutItemKey(t *testing.T) {
	t.Parallel()
	var revision atomic.Int32
	var closed atomic.Bool
	revision.Store(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token workspace-pat" {
			t.Error("missing workspace credential")
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/acme/widget")
		switch r.Method + " " + path {
		case "POST /pulls":
			var req map[string]string
			if json.NewDecoder(r.Body).Decode(&req) != nil || req["head"] != prSource || req["base"] != prBase || req["title"] != prTitle || req["body"] != prBody {
				t.Errorf("wrong PR request: %v", req)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"number":7,"id":999,"state":"open"}`))
		case "GET /pulls":
			q := r.URL.Query()
			if q.Get("sort") != "recentupdate" || q.Get("state") != "all" {
				t.Errorf("unexpected PR query: %s", r.URL)
			}
			switch q.Get("page") {
			case "1":
				w.Header().Set("Link", `<https://forge.example/api/v1/repos/acme/widget/pulls?page=2>; rel="next"`)
				_, _ = w.Write([]byte(`[{"number":8,"title":"Unlinked","state":"open","updated_at":"2099-01-01T00:00:00Z"}]`))
				return
			case "2":
				w.Header().Set("Link", `<https://forge.example/api/v1/repos/acme/widget/pulls?page=1>; rel="prev"`)
			default:
				t.Errorf("unexpected PR page: %s", r.URL)
				w.WriteHeader(400)
				return
			}
			state := "open"
			if closed.Load() {
				state = "closed"
			}
			_, _ = fmt.Fprintf(w, `[{"id":999,"number":7,"title":%q,"body":%q,"html_url":"http://%s/acme/widget/pulls/7","state":%q,"head":{"ref":%q,"sha":"commit-%d"},"base":{"ref":"main","sha":"base"},"updated_at":"2099-01-01T00:00:00Z"}]`, prTitle, prBody, r.Host, state, prSource, revision.Load())
		case "GET ":
			_, _ = w.Write([]byte(`{"id":11,"full_name":"acme/widget","has_issues":true}`))
		case "GET /issues":
			_, _ = w.Write([]byte(`[{"number":7,"pull_request":{}},{"number":8,"pull_request":{}}]`))
		case "GET /issues/comments":
			_, _ = w.Write([]byte(`[{"id":42,"body":"PR discussion","pull_request_url":"https://forge.example/acme/widget/pulls/8"}]`))
		case "GET /branches", "GET /tags", "GET /commits", "GET /releases":
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	verifyForgejoPR(t, forgejoPRFixture{server.URL, "acme/widget", "workspace-pat", "11", prSource}, func(_ int) (string, string) {
		revision.Store(2)
		return "commit-1", "commit-2"
	}, func(_ int) { closed.Store(true) })
}
