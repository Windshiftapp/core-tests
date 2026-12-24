package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"windshift/internal/sso"
)

// v2ItemSCMRepository mirrors the repository picker projection.
type v2ItemSCMRepository struct {
	ID             int    `json:"id"`
	ProviderType   string `json:"provider_type"`
	ProviderName   string `json:"provider_name"`
	RepositoryName string `json:"repository_name"`
	RepositoryURL  string `json:"repository_url"`
	DefaultBranch  string `json:"default_branch"`
}

type itemSCMConnectionSeed struct {
	repoName          string
	repoURL           string
	defaultBranch     string
	baseURL           string
	pat               string
	disableConnection bool
	archiveRepository bool
}

type itemSCMConnectionFixture struct {
	providerID   int
	connectionID int
	repositoryID int
}

func (seed itemSCMConnectionSeed) withDefaults() itemSCMConnectionSeed {
	if seed.repoName == "" {
		seed.repoName = "org/repo"
	}
	if seed.repoURL == "" {
		seed.repoURL = "https://github.com/" + seed.repoName
	}
	if seed.defaultBranch == "" {
		seed.defaultBranch = "main"
	}
	return seed
}

// seedItemSCMConnection stores an SCM provider, workspace connection, and
// linked repository. enabled/active default to true through the explicit
// zero-value flags the caller sets only when disabling them.
func seedItemSCMConnection(t *testing.T, server *TestServer, workspaceID int, seed itemSCMConnectionSeed) itemSCMConnectionFixture {
	t.Helper()
	seed = seed.withDefaults()
	db := server.DB()
	var fixture itemSCMConnectionFixture
	slug := shortKey("SCMW")
	var pat any
	if seed.pat != "" {
		encrypted, err := sso.NewSecretEncryption(testSessionSecret).Encrypt(seed.pat)
		if err != nil {
			t.Fatalf("encrypt SCM PAT: %v", err)
		}
		pat = encrypted
	}
	if err := db.QueryRowWrite(`
		INSERT INTO scm_providers (
			slug, name, provider_type, auth_method, base_url,
			personal_access_token_encrypted, enabled
		) VALUES (?, ?, 'github', 'pat', ?, ?, true) RETURNING id
	`, slug, "SCM "+slug, nullIfEmpty(seed.baseURL), pat).Scan(&fixture.providerID); err != nil {
		t.Fatalf("seed SCM provider: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id, enabled)
		VALUES (?, ?, ?) RETURNING id
	`, workspaceID, fixture.providerID, !seed.disableConnection).Scan(&fixture.connectionID); err != nil {
		t.Fatalf("seed SCM connection: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO workspace_repositories (
			workspace_scm_connection_id, repository_external_id, repository_name,
			repository_url, default_branch, is_active
		) VALUES (?, ?, ?, ?, ?, ?) RETURNING id
	`, fixture.connectionID, "repo-"+slug, seed.repoName, seed.repoURL, seed.defaultBranch, !seed.archiveRepository).Scan(&fixture.repositoryID); err != nil {
		t.Fatalf("seed SCM repository: %v", err)
	}
	return fixture
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func v2ItemSCMRequest(t *testing.T, server *TestServer, token, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	response := MakeBearerRequestWithToken(t, server, token, method, path, body)
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return response, payload
}

func TestV2ItemSCMRepositoriesListWorkspaceRepositories(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey := CreateTestWorkspace(t, server, "SCM repositories", shortKey("SCMR"))
	itemID := CreateTestItem(t, server, workspaceID, "Repository picker")
	reference := fmt.Sprintf("%s-%d", workspaceKey, itemNumber(t, server, itemID))

	active := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		repoName: "org/active", repoURL: "https://user:ghp_secret@github.com/org/active.git?access_token=abc",
	})
	unsetDefault := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{repoName: "org/no-default"})
	if _, err := server.DB().ExecWrite(`UPDATE workspace_repositories SET default_branch = NULL WHERE id = ?`, unsetDefault.repositoryID); err != nil {
		t.Fatalf("clear default branch: %v", err)
	}
	seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		repoName: "org/archived", archiveRepository: true,
	})
	seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		repoName: "org/disabled", disableConnection: true,
	})
	otherWorkspaceID, _ := CreateTestWorkspace(t, server, "SCM other", shortKey("SCMRO"))
	seedItemSCMConnection(t, server, otherWorkspaceID, itemSCMConnectionSeed{repoName: "org/foreign"})

	for _, target := range []string{strconv.Itoa(itemID), reference} {
		t.Run(target, func(t *testing.T) {
			response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodGet,
				"/rest/api/v2/items/"+target+"/scm-repositories", nil)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusOK, body)
			}
			var document struct {
				Data []v2ItemSCMRepository `json:"data"`
			}
			if err := json.Unmarshal(body, &document); err != nil {
				t.Fatalf("decode repositories: %v", err)
			}
			want := []v2ItemSCMRepository{
				{
					ID:             active.repositoryID,
					ProviderType:   "github",
					ProviderName:   "SCM " + providerSlug(t, server, active.providerID),
					RepositoryName: "org/active",
					RepositoryURL:  "https://github.com/org/active.git",
					DefaultBranch:  "main",
				},
				{
					ID:             unsetDefault.repositoryID,
					ProviderType:   "github",
					ProviderName:   "SCM " + providerSlug(t, server, unsetDefault.providerID),
					RepositoryName: "org/no-default",
					RepositoryURL:  "https://github.com/org/no-default",
					DefaultBranch:  "",
				},
			}
			if !reflect.DeepEqual(document.Data, want) {
				t.Fatalf("repositories = %#v, want %#v", document.Data, want)
			}
			for _, leaked := range []string{"ghp_secret", "access_token", "org/archived", "org/disabled", "org/foreign"} {
				if strings.Contains(string(body), leaked) {
					t.Fatalf("response leaked %q: %s", leaked, body)
				}
			}
		})
	}
}

func providerSlug(t *testing.T, server *TestServer, providerID int) string {
	t.Helper()
	var slug string
	if err := server.DB().QueryRow(`SELECT slug FROM scm_providers WHERE id = ?`, providerID).Scan(&slug); err != nil {
		t.Fatalf("read provider slug: %v", err)
	}
	return slug
}

func TestV2ItemSCMRepositoriesScopeAndVisibility(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM visibility", shortKey("SCMV"))
	itemID := CreateTestItem(t, server, workspaceID, "Hidden repository picker")
	seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{})

	readOnly := createTokenWithScopesAsUser(t, server, "admin", "testpass123", []string{"workspaces:read"})
	response, body := v2ItemSCMRequest(t, server, readOnly, http.MethodGet,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-repositories", itemID), nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("scope denial status = %d, want %d; body=%s", response.StatusCode, http.StatusForbidden, body)
	}
	var denial struct {
		Error struct {
			Code    string              `json:"code"`
			Details map[string][]string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &denial); err != nil {
		t.Fatalf("decode scope denial: %v", err)
	}
	if denial.Error.Code != "insufficient_permission" ||
		!reflect.DeepEqual(denial.Error.Details, map[string][]string{"required": {"items:read"}}) {
		t.Fatalf("scope denial = %+v", denial.Error)
	}

	LockDownWorkspace(t, server, workspaceID)
	username := "scmhidden" + strings.ToLower(shortKey(""))
	_, username, password := CreateTestUserWithCredentials(t, server, username, username+"@example.test")
	_, token := CreateAuthCredentialsForUser(t, server, username, password)
	response, body = v2ItemSCMRequest(t, server, token, http.MethodGet,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-repositories", itemID), nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("hidden item status = %d, want %d; body=%s", response.StatusCode, http.StatusNotFound, body)
	}

	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodGet,
		"/rest/api/v2/items/not-a-key/scm-repositories", nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed reference status = %d, want %d; body=%s", response.StatusCode, http.StatusBadRequest, body)
	}
}

// fakeGitHubSCM is a minimal GitHub API stand-in for branch and pull-request
// creation.
type fakeGitHubSCM struct {
	server        *httptest.Server
	mu            sync.Mutex
	failBranch    bool
	branchExists  bool
	failPR        bool
	nextPR        int
	pullBodies    []map[string]any
	branchCreates int
}

func newFakeGitHubSCM(t *testing.T) *fakeGitHubSCM {
	t.Helper()
	fake := &fakeGitHubSCM{nextPR: 41}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/org/repo/git/refs/heads/", func(w http.ResponseWriter, _ *http.Request) {
		fake.mu.Lock()
		fail := fake.failBranch
		fake.mu.Unlock()
		if fail {
			http.Error(w, `{"message":"base branch unavailable"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":{"sha":"base-sha"}}`))
	})
	mux.HandleFunc("/repos/org/repo/git/refs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("branch request method = %s, want POST", r.Method)
		}
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.failBranch {
			http.Error(w, `{"message":"cannot create branch"}`, http.StatusInternalServerError)
			return
		}
		if fake.branchExists {
			http.Error(w, `{"message":"Reference already exists"}`, http.StatusUnprocessableEntity)
			return
		}
		fake.branchCreates++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ref":"refs/heads/created"}`))
	})
	mux.HandleFunc("/repos/org/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("pull request method = %s, want POST", r.Method)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode pull request body: %v", err)
		}
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.failPR {
			http.Error(w, `{"message":"pull request already exists"}`, http.StatusUnprocessableEntity)
			return
		}
		fake.pullBodies = append(fake.pullBodies, payload)
		number := fake.nextPR
		fake.nextPR++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":%d,"number":%d,"title":"fake","state":"open","html_url":%q,"draft":true}`,
			number, number, fmt.Sprintf("%s/org/repo/pull/%d", fake.server.URL, number))
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func itemSCMLinks(t *testing.T, server *TestServer, itemID int) []map[string]any {
	t.Helper()
	rows, err := server.DB().Query(`
		SELECT link_type, external_id, COALESCE(external_url, ''), COALESCE(title, '')
		FROM item_scm_links WHERE item_id = ? ORDER BY id
	`, itemID)
	if err != nil {
		t.Fatalf("read item SCM links: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var links []map[string]any
	for rows.Next() {
		var linkType, externalID, externalURL, title string
		if err := rows.Scan(&linkType, &externalID, &externalURL, &title); err != nil {
			t.Fatalf("scan item SCM link: %v", err)
		}
		links = append(links, map[string]any{
			"link_type": linkType, "external_id": externalID,
			"external_url": externalURL, "title": title,
		})
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate item SCM links: %v", err)
	}
	return links
}

func TestV2ItemSCMCreateBranchAndPullRequest(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey := CreateTestWorkspace(t, server, "SCM writes", shortKey("SCMW"))
	itemID := CreateTestItem(t, server, workspaceID, "Development work")
	itemKey := fmt.Sprintf("%s-%d", workspaceKey, itemNumber(t, server, itemID))

	fake := newFakeGitHubSCM(t)
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})

	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/item-work",
		})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("branch status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	var branch struct {
		Data struct {
			BranchURL string   `json:"branch_url"`
			LinkID    int      `json:"link_id"`
			PRURL     string   `json:"pr_url"`
			PRLinkID  int      `json:"pr_link_id"`
			Warnings  []string `json:"warnings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &branch); err != nil {
		t.Fatalf("decode branch response: %v", err)
	}
	if branch.Data.BranchURL != "https://github.com/org/repo/tree/feature%2Fitem-work" ||
		branch.Data.LinkID == 0 || branch.Data.PRURL != "" || len(branch.Data.Warnings) != 0 {
		t.Fatalf("branch response = %+v", branch.Data)
	}
	links := itemSCMLinks(t, server, itemID)
	if len(links) != 1 || links[0]["link_type"] != "branch" || links[0]["external_id"] != "feature/item-work" {
		t.Fatalf("branch links = %#v", links)
	}

	// A pull request can be opened from the stored branch link later.
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", branch.Data.LinkID),
		map[string]any{})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create-pr status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	var pullRequest struct {
		Data struct {
			PRURL    string `json:"pr_url"`
			PRNumber int    `json:"pr_number"`
			PRLink   *struct {
				LinkType   string `json:"link_type"`
				ExternalID string `json:"external_id"`
				Title      string `json:"title"`
			} `json:"pr_link"`
			Warnings []string `json:"warnings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &pullRequest); err != nil {
		t.Fatalf("decode create-pr response: %v", err)
	}
	if pullRequest.Data.PRNumber != 41 || pullRequest.Data.PRLink == nil ||
		pullRequest.Data.PRLink.LinkType != "pull_request" || pullRequest.Data.PRLink.ExternalID != "41" ||
		pullRequest.Data.PRLink.Title != itemKey+": Development work" {
		t.Fatalf("create-pr response = %+v", pullRequest.Data)
	}
	if !strings.HasSuffix(pullRequest.Data.PRURL, "/org/repo/pull/41") || len(pullRequest.Data.Warnings) != 0 {
		t.Fatalf("create-pr url/warnings = %q/%v", pullRequest.Data.PRURL, pullRequest.Data.Warnings)
	}
	if fake.branchCreates != 1 {
		t.Fatalf("branch creates = %d, want 1", fake.branchCreates)
	}
	defaultBody, _ := fake.pullBodies[0]["body"].(string)
	if !strings.Contains(defaultBody, fmt.Sprintf("/workspaces/%d/items/%d", workspaceID, itemID)) ||
		!strings.Contains(defaultBody, "["+itemKey+"]") {
		t.Fatalf("default pull request body = %q, want an item link", defaultBody)
	}
	if len(fake.pullBodies) != 1 || fake.pullBodies[0]["head"] != "feature/item-work" || fake.pullBodies[0]["base"] != "main" {
		t.Fatalf("pull request payloads = %#v", fake.pullBodies)
	}

	// Creating the branch with a draft pull request records both links in one
	// call.
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/with-pr",
			"base_branch":             "develop",
			"create_pr":               true,
			"pr_title":                "Custom title",
			"pr_body":                 "Custom body",
		})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("branch+PR status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	if err := json.Unmarshal(body, &branch); err != nil {
		t.Fatalf("decode branch+PR response: %v", err)
	}
	if branch.Data.PRURL == "" || branch.Data.PRLinkID == 0 || len(branch.Data.Warnings) != 0 {
		t.Fatalf("branch+PR response = %+v", branch.Data)
	}
	if len(fake.pullBodies) != 2 || fake.pullBodies[1]["title"] != "Custom title" ||
		fake.pullBodies[1]["body"] != "Custom body" || fake.pullBodies[1]["base"] != "develop" ||
		fake.pullBodies[1]["draft"] != true {
		t.Fatalf("second pull request payload = %#v", fake.pullBodies[1])
	}
	if got := itemSCMLinks(t, server, itemID); len(got) != 4 {
		t.Fatalf("links after branch+PR = %#v, want 4", got)
	}
}

func TestV2ItemSCMCreateBranchPartialPullRequestFailure(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM partial", shortKey("SCMP"))
	itemID := CreateTestItem(t, server, workspaceID, "Partial work")
	fake := newFakeGitHubSCM(t)
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})
	fake.failPR = true

	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/partial",
			"create_pr":               true,
		})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	var document struct {
		Data struct {
			BranchURL string   `json:"branch_url"`
			LinkID    int      `json:"link_id"`
			PRURL     string   `json:"pr_url"`
			Warnings  []string `json:"warnings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("decode partial response: %v", err)
	}
	if document.Data.BranchURL == "" || document.Data.LinkID == 0 || document.Data.PRURL != "" {
		t.Fatalf("partial response = %+v", document.Data)
	}
	if len(document.Data.Warnings) == 0 || !strings.Contains(document.Data.Warnings[0], "pull request") {
		t.Fatalf("partial warnings = %v", document.Data.Warnings)
	}
}

func TestV2ItemSCMCreateBranchValidationAndDenials(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM denials", shortKey("SCMD"))
	itemID := CreateTestItem(t, server, workspaceID, "Guarded work")
	otherWorkspaceID, _ := CreateTestWorkspace(t, server, "SCM foreign", shortKey("SCMF"))
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{})
	foreign := seedItemSCMConnection(t, server, otherWorkspaceID, itemSCMConnectionSeed{repoName: "org/foreign"})

	postBranch := func(token, path string, body map[string]any) (*http.Response, []byte) {
		return v2ItemSCMRequest(t, server, token, http.MethodPost, path, body)
	}
	branchPath := fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID)

	response, body := postBranch(server.BearerToken, branchPath, map[string]any{"branch_name": "x"})
	assertSCMValidation(t, response, body, "workspace_repository_id")
	response, body = postBranch(server.BearerToken, branchPath, map[string]any{"workspace_repository_id": fixture.repositoryID})
	assertSCMValidation(t, response, body, "branch_name")
	response, body = postBranch(server.BearerToken, branchPath, map[string]any{
		"workspace_repository_id": foreign.repositoryID, "branch_name": "x",
	})
	foreignStatus, foreignError := scmErrorCodeMessage(t, response, body)
	response, body = postBranch(server.BearerToken, branchPath, map[string]any{
		"workspace_repository_id": 999999, "branch_name": "x",
	})
	missingStatus, missingError := scmErrorCodeMessage(t, response, body)
	if foreignStatus != http.StatusNotFound || missingStatus != foreignStatus || foreignError != missingError {
		t.Fatalf("cross-workspace repository = %d %q, missing repository = %d %q; both must read as missing",
			foreignStatus, foreignError, missingStatus, missingError)
	}

	readOnly := createTokenWithScopesAsUser(t, server, "admin", "testpass123", []string{"items:read"})
	response, body = postBranch(readOnly, branchPath, map[string]any{
		"workspace_repository_id": fixture.repositoryID, "branch_name": "x",
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("write scope denial status = %d, want %d; body=%s", response.StatusCode, http.StatusForbidden, body)
	}

	// A viewer may read the repository list but not create branches.
	username := "scmviewer" + strings.ToLower(shortKey(""))
	userID, username, password := CreateTestUserWithCredentials(t, server, username, username+"@example.test")
	AssignWorkspaceRole(t, server, userID, workspaceID, "Viewer")
	_, viewerToken := CreateAuthCredentialsForUser(t, server, username, password)
	response, body = v2ItemSCMRequest(t, server, viewerToken, http.MethodGet,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-repositories", itemID), nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("viewer repository status = %d, want %d; body=%s", response.StatusCode, http.StatusOK, body)
	}
	response, body = postBranch(viewerToken, branchPath, map[string]any{
		"workspace_repository_id": fixture.repositoryID, "branch_name": "x",
	})
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("viewer branch status = %d, want %d; body=%s", response.StatusCode, http.StatusNotFound, body)
	}

	// Only branch links can create a pull request.
	commitLinkID := insertItemSCMLink(t, server, itemID, fixture.repositoryID, "commit", "abc123", "", "Commit", "")
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", commitLinkID), map[string]any{})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("commit link status = %d, want %d; body=%s", response.StatusCode, http.StatusBadRequest, body)
	}
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		"/rest/api/v2/item-scm-links/999999/create-pr", map[string]any{})
	missingLinkStatus, missingLinkError := scmErrorCodeMessage(t, response, body)
	if missingLinkStatus != http.StatusNotFound {
		t.Fatalf("missing link status = %d, want %d; body=%s", response.StatusCode, http.StatusNotFound, body)
	}

	// A stale branch link pointing at another workspace's repository is not
	// actionable from this item.
	staleLinkID := insertItemSCMLink(t, server, itemID, foreign.repositoryID, "branch", "feature/stale", "", "Stale", "")
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", staleLinkID), map[string]any{})
	staleStatus, staleError := scmErrorCodeMessage(t, response, body)
	if staleStatus != http.StatusNotFound || staleError != missingLinkError {
		t.Fatalf("stale link = %d %q, missing link = %d %q; both must read as a missing link",
			staleStatus, staleError, missingLinkStatus, missingLinkError)
	}
}

func scmErrorCodeMessage(t *testing.T, response *http.Response, body []byte) (int, string) {
	t.Helper()
	var denial struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &denial); err != nil {
		t.Fatalf("decode error response %s: %v", body, err)
	}
	return response.StatusCode, denial.Error.Code + ": " + denial.Error.Message
}

func assertSCMValidation(t *testing.T, response *http.Response, body []byte, field string) {
	t.Helper()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusBadRequest, body)
	}
	var denial struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &denial); err != nil {
		t.Fatalf("decode validation denial: %v", err)
	}
	if denial.Error.Code != "invalid_request" || denial.Error.Details["field"] != field {
		t.Fatalf("validation denial = %+v, want field %q", denial.Error, field)
	}
}

func TestV2ItemSCMCreateBranchProviderFailure(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM provider error", shortKey("SCME"))
	itemID := CreateTestItem(t, server, workspaceID, "Failing work")
	fake := newFakeGitHubSCM(t)
	fake.failBranch = true
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})

	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/fails",
		})
	if response.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusInternalServerError, body)
	}
	if links := itemSCMLinks(t, server, itemID); len(links) != 0 {
		t.Fatalf("links after provider failure = %#v", links)
	}
}

func TestV2ItemSCMWritesRefuseDisabledConnections(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM disabled", shortKey("SCMX"))
	itemID := CreateTestItem(t, server, workspaceID, "Disabled connection work")
	fake := newFakeGitHubSCM(t)
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})

	branchPath := fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID)
	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost, branchPath, map[string]any{
		"workspace_repository_id": fixture.repositoryID,
		"branch_name":             "feature/before-disable",
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("initial branch status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	links := itemSCMLinks(t, server, itemID)
	if len(links) != 1 {
		t.Fatalf("initial links = %#v", links)
	}
	var branchLinkID int
	if err := server.DB().QueryRow(`SELECT id FROM item_scm_links WHERE item_id = ? AND link_type = 'branch'`, itemID).Scan(&branchLinkID); err != nil {
		t.Fatalf("read branch link: %v", err)
	}

	disable := func(query string) {
		t.Helper()
		if _, err := server.DB().ExecWrite(query); err != nil {
			t.Fatalf("disable SCM rows: %v", err)
		}
	}
	assertMissing := func(response *http.Response, body []byte, operation, message string) {
		t.Helper()
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d, want %d; body=%s", operation, response.StatusCode, http.StatusNotFound, body)
		}
		if !strings.Contains(string(body), message) {
			t.Fatalf("%s body = %s, want %q", operation, body, message)
		}
	}

	disable(fmt.Sprintf(`UPDATE workspace_scm_connections SET enabled = false WHERE id = %d`, fixture.connectionID))
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost, branchPath, map[string]any{
		"workspace_repository_id": fixture.repositoryID,
		"branch_name":             "feature/disabled-connection",
	})
	assertMissing(response, body, "disabled connection branch", "Repository not found")
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", branchLinkID), map[string]any{})
	assertMissing(response, body, "disabled connection pull request", "Item SCM link not found")

	disable(fmt.Sprintf(`UPDATE workspace_scm_connections SET enabled = true WHERE id = %d`, fixture.connectionID))
	disable(fmt.Sprintf(`UPDATE workspace_repositories SET is_active = false WHERE id = %d`, fixture.repositoryID))
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost, branchPath, map[string]any{
		"workspace_repository_id": fixture.repositoryID,
		"branch_name":             "feature/inactive-repository",
	})
	assertMissing(response, body, "inactive repository branch", "Repository not found")
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", branchLinkID), map[string]any{})
	assertMissing(response, body, "inactive repository pull request", "Item SCM link not found")

	if fake.branchCreates != 1 {
		t.Fatalf("provider branch creates = %d, want 1", fake.branchCreates)
	}
	if len(fake.pullBodies) != 0 {
		t.Fatalf("provider pull requests = %d, want 0", len(fake.pullBodies))
	}
}

func TestV2ItemSCMConflictsNameTheResource(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM conflicts", shortKey("SCMC"))
	itemID := CreateTestItem(t, server, workspaceID, "Conflicting work")
	fake := newFakeGitHubSCM(t)
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})

	fake.branchExists = true
	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/existing",
		})
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("branch conflict status = %d, want %d; body=%s", response.StatusCode, http.StatusConflict, body)
	}
	var conflict struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &conflict); err != nil {
		t.Fatalf("decode branch conflict: %v", err)
	}
	if conflict.Error.Code != "conflict" || !strings.Contains(conflict.Error.Message, "branch") ||
		strings.Contains(conflict.Error.Message, "pull request") {
		t.Fatalf("branch conflict = %+v", conflict.Error)
	}

	// A pull-request conflict keeps naming the pull request.
	fake.branchExists = false
	fake.failPR = true
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/existing-pr",
		})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("branch status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	var created struct {
		Data struct {
			LinkID int `json:"link_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode branch response: %v", err)
	}
	response, body = v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", created.Data.LinkID), map[string]any{})
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("pull request conflict status = %d, want %d; body=%s", response.StatusCode, http.StatusConflict, body)
	}
	if err := json.Unmarshal(body, &conflict); err != nil {
		t.Fatalf("decode pull request conflict: %v", err)
	}
	if !strings.Contains(conflict.Error.Message, "pull request") {
		t.Fatalf("pull request conflict = %+v", conflict.Error)
	}
}

func TestV2ItemSCMCreateBranchWithUnsetDefaultBranch(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM no default", shortKey("SCMN"))
	itemID := CreateTestItem(t, server, workspaceID, "Default branch work")
	fake := newFakeGitHubSCM(t)
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{
		baseURL: fake.server.URL, pat: "ghp_test",
	})
	if _, err := server.DB().ExecWrite(`UPDATE workspace_repositories SET default_branch = NULL WHERE id = ?`, fixture.repositoryID); err != nil {
		t.Fatalf("clear default branch: %v", err)
	}

	response, body := v2ItemSCMRequest(t, server, server.BearerToken, http.MethodPost,
		fmt.Sprintf("/rest/api/v2/items/%d/scm-links/create-branch", itemID),
		map[string]any{
			"workspace_repository_id": fixture.repositoryID,
			"branch_name":             "feature/no-default",
		})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusCreated, body)
	}
	if fake.branchCreates != 1 {
		t.Fatalf("provider branch creates = %d, want 1", fake.branchCreates)
	}
}

func TestV2ItemSCMCreatePRDoesNotDiscloseHiddenLinks(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM hidden link", shortKey("SCMH"))
	itemID := CreateTestItem(t, server, workspaceID, "Confidential work")
	fixture := seedItemSCMConnection(t, server, workspaceID, itemSCMConnectionSeed{})
	branchLinkID := insertItemSCMLink(t, server, itemID, fixture.repositoryID, "branch", "feature/hidden", "", "Hidden", "")
	LockDownWorkspace(t, server, workspaceID)

	username := "scmlinkhidden" + strings.ToLower(shortKey(""))
	_, username, password := CreateTestUserWithCredentials(t, server, username, username+"@example.test")
	_, token := CreateAuthCredentialsForUser(t, server, username, password)

	linkError := func(path string) (int, string) {
		t.Helper()
		response, body := v2ItemSCMRequest(t, server, token, http.MethodPost, path, map[string]any{})
		var document struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &document); err != nil {
			t.Fatalf("decode %s denial: %v; body=%s", path, err, body)
		}
		return response.StatusCode, document.Error.Code + ": " + document.Error.Message
	}

	hiddenStatus, hiddenMessage := linkError(fmt.Sprintf("/rest/api/v2/item-scm-links/%d/create-pr", branchLinkID))
	missingStatus, missingMessage := linkError("/rest/api/v2/item-scm-links/999999/create-pr")
	if hiddenStatus != http.StatusNotFound || missingStatus != http.StatusNotFound {
		t.Fatalf("statuses = %d/%d, want 404/404", hiddenStatus, missingStatus)
	}
	if hiddenMessage != missingMessage {
		t.Fatalf("hidden link error %q differs from missing link error %q", hiddenMessage, missingMessage)
	}
}
