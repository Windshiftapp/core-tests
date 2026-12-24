package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// v2ItemSCMLink mirrors the allowlisted item SCM link projection. It
// intentionally omits provider credential fields so a response that leaked one
// would decode into the raw body assertion instead of a typed field.
type v2ItemSCMLink struct {
	ID                    int    `json:"id"`
	ItemID                int    `json:"item_id"`
	WorkspaceRepositoryID int    `json:"workspace_repository_id"`
	LinkType              string `json:"link_type"`
	ExternalID            string `json:"external_id"`
	ExternalURL           string `json:"external_url"`
	Title                 string `json:"title"`
	State                 string `json:"state"`
	AuthorExternalID      string `json:"author_external_id"`
	AuthorName            string `json:"author_name"`
	DetectionSource       string `json:"detection_source"`
	RepositoryName        string `json:"repository_name"`
	RepositoryURL         string `json:"repository_url"`
	ProviderType          string `json:"provider_type"`
}

type itemSCMFixture struct {
	providerID   int
	connectionID int
	repositoryID int
}

// seedItemSCMFixture stores the provider/connection/repository rows directly.
// No credentials are configured, so a handler that built a provider would fail
// instead of returning stored links.
func seedItemSCMFixture(t *testing.T, server *TestServer, workspaceID int, repositoryURL string) itemSCMFixture {
	t.Helper()
	db := server.DB()
	var fixture itemSCMFixture
	slug := shortKey("SCMP")
	if err := db.QueryRowWrite(`
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES (?, ?, 'github', 'pat', true) RETURNING id
	`, slug, "SCM "+slug).Scan(&fixture.providerID); err != nil {
		t.Fatalf("seed SCM provider: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id, enabled)
		VALUES (?, ?, true) RETURNING id
	`, workspaceID, fixture.providerID).Scan(&fixture.connectionID); err != nil {
		t.Fatalf("seed SCM connection: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO workspace_repositories (
			workspace_scm_connection_id, repository_external_id, repository_name, repository_url
		) VALUES (?, ?, ?, ?) RETURNING id
	`, fixture.connectionID, "repo-"+slug, "org/repo", repositoryURL).Scan(&fixture.repositoryID); err != nil {
		t.Fatalf("seed SCM repository: %v", err)
	}
	return fixture
}

func insertItemSCMLink(t *testing.T, server *TestServer, itemID, repositoryID int, linkType, externalID, externalURL, title, state string) int {
	t.Helper()
	var id int
	if err := server.DB().QueryRowWrite(`
		INSERT INTO item_scm_links (
			item_id, workspace_repository_id, link_type, external_id,
			external_url, title, state, detection_source
		) VALUES (?, ?, ?, ?, ?, ?, ?, 'manual') RETURNING id
	`, itemID, repositoryID, linkType, externalID, externalURL, title, state).Scan(&id); err != nil {
		t.Fatalf("seed item SCM link: %v", err)
	}
	return id
}

func v2ItemSCMLinksRequest(t *testing.T, server *TestServer, token, reference string) (*http.Response, []byte, []v2ItemSCMLink) {
	t.Helper()
	response := MakeBearerRequestWithToken(t, server, token, http.MethodGet,
		"/rest/api/v2/items/"+reference+"/scm-links", nil)
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatalf("read SCM links response: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		return response, body, nil
	}
	var document struct {
		Data []v2ItemSCMLink `json:"data"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("decode SCM links response %s: %v", body, err)
	}
	return response, body, document.Data
}

func itemNumber(t *testing.T, server *TestServer, itemID int) int {
	t.Helper()
	var number int
	if err := server.DB().QueryRow(`SELECT workspace_item_number FROM items WHERE id = ?`, itemID).Scan(&number); err != nil {
		t.Fatalf("read item number for %d: %v", itemID, err)
	}
	return number
}

func TestV2ItemSCMLinksNumericAndKeyReferences(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey := CreateTestWorkspace(t, server, "SCM links", shortKey("SCM"))
	itemID := CreateTestItem(t, server, workspaceID, "Linked work")
	fixture := seedItemSCMFixture(t, server, workspaceID, "https://user:ghp_secret@github.com/org/repo.git?access_token=abc&tab=files")
	commitID := insertItemSCMLink(t, server, itemID, fixture.repositoryID,
		"commit", "abc123", "https://github.com/org/repo/commit/abc123", "Commit title", "")
	prID := insertItemSCMLink(t, server, itemID, fixture.repositoryID, "pull_request", "42",
		"https://user:ghp_secret@github.com/org/repo/pull/42?access_token=abc&tab=files",
		"Pull request title", "open")

	reference := fmt.Sprintf("%s-%d", workspaceKey, itemNumber(t, server, itemID))
	for _, target := range []string{strconv.Itoa(itemID), reference} {
		t.Run(target, func(t *testing.T) {
			response, body, links := v2ItemSCMLinksRequest(t, server, server.BearerToken, target)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusOK, body)
			}
			want := []v2ItemSCMLink{
				{
					ID: prID, ItemID: itemID, WorkspaceRepositoryID: fixture.repositoryID,
					LinkType: "pull_request", ExternalID: "42",
					ExternalURL:     "https://github.com/org/repo/pull/42",
					Title:           "Pull request title",
					State:           "open",
					DetectionSource: "manual",
					RepositoryName:  "org/repo",
					RepositoryURL:   "https://github.com/org/repo.git",
					ProviderType:    "github",
				},
				{
					ID: commitID, ItemID: itemID, WorkspaceRepositoryID: fixture.repositoryID,
					LinkType: "commit", ExternalID: "abc123",
					ExternalURL:     "https://github.com/org/repo/commit/abc123",
					Title:           "Commit title",
					DetectionSource: "manual",
					RepositoryName:  "org/repo",
					RepositoryURL:   "https://github.com/org/repo.git",
					ProviderType:    "github",
				},
			}
			if !reflect.DeepEqual(links, want) {
				t.Fatalf("links = %#v, want %#v", links, want)
			}
			for _, secret := range []string{"ghp_secret", "access_token", "user:"} {
				if strings.Contains(string(body), secret) {
					t.Fatalf("response leaked %q: %s", secret, body)
				}
			}
		})
	}
}

func TestV2ItemSCMLinksEmptyAndHiddenItems(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM visibility", shortKey("SCMV"))
	emptyItem := CreateTestItem(t, server, workspaceID, "No links")
	linkedItem := CreateTestItem(t, server, workspaceID, "Has links")
	fixture := seedItemSCMFixture(t, server, workspaceID, "https://github.com/org/repo")
	insertItemSCMLink(t, server, linkedItem, fixture.repositoryID, "branch", "feature/x", "", "", "")
	LockDownWorkspace(t, server, workspaceID)

	response, body, links := v2ItemSCMLinksRequest(t, server, server.BearerToken, strconv.Itoa(emptyItem))
	if response.StatusCode != http.StatusOK || len(links) != 0 {
		t.Fatalf("empty item status/data = %d/%s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), `"data":[]`) {
		t.Fatalf("empty item data is not an empty array: %s", body)
	}

	username := "scmviewer" + strings.ToLower(shortKey(""))
	_, username, password := CreateTestUserWithCredentials(t, server, username, username+"@example.test")
	_, token := CreateAuthCredentialsForUser(t, server, username, password)
	response, body, links = v2ItemSCMLinksRequest(t, server, token, strconv.Itoa(linkedItem))
	if response.StatusCode != http.StatusNotFound || links != nil {
		t.Fatalf("hidden item status/data = %d/%s", response.StatusCode, body)
	}
	var denial struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &denial); err != nil {
		t.Fatalf("decode hidden-item denial: %v", err)
	}
	if denial.Error.Code != "not_found" || denial.Error.Message != "Item not found" {
		t.Fatalf("hidden-item denial = %+v", denial.Error)
	}

	response, body, _ = v2ItemSCMLinksRequest(t, server, server.BearerToken, strconv.Itoa(linkedItem+1_000_000))
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing item status = %d, want %d; body=%s", response.StatusCode, http.StatusNotFound, body)
	}

	response, body, _ = v2ItemSCMLinksRequest(t, server, server.BearerToken, "not-a-key")
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed reference status = %d, want %d; body=%s", response.StatusCode, http.StatusBadRequest, body)
	}
	var malformed struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &malformed); err != nil || malformed.Error.Code != "invalid_request" {
		t.Fatalf("malformed reference denial = %+v, %v", malformed.Error, err)
	}
}

func TestV2ItemSCMLinksRequiresItemsReadScope(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM scope", shortKey("SCMS"))
	itemID := CreateTestItem(t, server, workspaceID, "Scoped item")
	token := createTokenWithScopesAsUser(t, server, "admin", "testpass123", []string{"workspaces:read"})

	response, body, _ := v2ItemSCMLinksRequest(t, server, token, strconv.Itoa(itemID))
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", response.StatusCode, http.StatusForbidden, body)
	}
	var denial struct {
		Error struct {
			Code    string              `json:"code"`
			Message string              `json:"message"`
			Details map[string][]string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &denial); err != nil {
		t.Fatalf("decode scope denial: %v", err)
	}
	if denial.Error.Code != "insufficient_permission" || denial.Error.Message != "Token lacks a required scope" ||
		!reflect.DeepEqual(denial.Error.Details, map[string][]string{"required": {"items:read"}}) {
		t.Fatalf("scope denial = %+v", denial.Error)
	}
}

func TestV2ItemSCMLinksInactiveWorkspaceMatchesItemVisibility(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SCM inactive", shortKey("SCMI"))
	itemID := CreateTestItem(t, server, workspaceID, "Inactive workspace item")
	LockDownWorkspace(t, server, workspaceID)
	username := "scminactive" + strings.ToLower(shortKey(""))
	userID, username, password := CreateTestUserWithCredentials(t, server, username, username+"@example.test")
	AssignWorkspaceRole(t, server, userID, workspaceID, "Viewer")
	_, token := CreateAuthCredentialsForUser(t, server, username, password)

	response, body, _ := v2ItemSCMLinksRequest(t, server, token, strconv.Itoa(itemID))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("active workspace viewer status = %d; body=%s", response.StatusCode, body)
	}

	if _, err := server.DB().ExecWrite(`UPDATE workspaces SET active = false WHERE id = ?`, workspaceID); err != nil {
		t.Fatalf("deactivate workspace: %v", err)
	}

	response, body, _ = v2ItemSCMLinksRequest(t, server, token, strconv.Itoa(itemID))
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("inactive workspace viewer status = %d, want %d; body=%s", response.StatusCode, http.StatusNotFound, body)
	}

	response, body, _ = v2ItemSCMLinksRequest(t, server, server.BearerToken, strconv.Itoa(itemID))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("inactive workspace admin status = %d; body=%s", response.StatusCode, body)
	}
}

func TestV2ItemSCMLinksExcludesOtherWorkspaceRepositories(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	sourceWorkspaceID, _ := CreateTestWorkspace(t, server, "SCM source", shortKey("SCMSO"))
	destinationWorkspaceID, _ := CreateTestWorkspace(t, server, "SCM destination", shortKey("SCMSD"))
	itemID := CreateTestItem(t, server, destinationWorkspaceID, "Destination item")

	sourceFixture := seedItemSCMFixture(t, server, sourceWorkspaceID, "https://github.com/org/source-repo")
	destinationFixture := seedItemSCMFixture(t, server, destinationWorkspaceID, "https://github.com/org/destination-repo")
	// A stale source-workspace row, as left by a workspace move before links
	// were cleared, must not surface beside the destination link.
	insertItemSCMLink(t, server, itemID, sourceFixture.repositoryID, "pull_request", "1",
		"https://github.com/org/source-repo/pull/1", "Source PR", "open")
	destinationLinkID := insertItemSCMLink(t, server, itemID, destinationFixture.repositoryID, "pull_request", "2",
		"https://github.com/org/destination-repo/pull/2", "Destination PR", "open")

	response, body, links := v2ItemSCMLinksRequest(t, server, server.BearerToken, strconv.Itoa(itemID))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d; body=%s", response.StatusCode, body)
	}
	if len(links) != 1 || links[0].ID != destinationLinkID || links[0].ExternalID != "2" {
		t.Fatalf("links = %#v, want only the destination-workspace link", links)
	}
	for _, leaked := range []string{"source-repo", "Source PR"} {
		if strings.Contains(string(body), leaked) {
			t.Fatalf("response leaked source-workspace SCM metadata %q: %s", leaked, body)
		}
	}
}
