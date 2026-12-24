package tests

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

const pageExcerptBudget = 240

// TestPageExcerptTruncationKeepsValidUTF8 posts and patches a body whose
// multi-byte character straddles the 240-byte excerpt cutoff. PostgreSQL
// rejects an excerpt cut mid-rune (SQLSTATE 22021), so this runs on both
// engines: the round trip must persist the original body and a valid excerpt.
func TestPageExcerptTruncationKeepsValidUTF8(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Page excerpt UTF-8", shortKey("PEU"))

	createBody := strings.Repeat("a", 239) + "А"
	resp := MakeAuthRequest(t, server, http.MethodPost,
		fmt.Sprintf("/workspaces/%d/pages", workspaceID),
		map[string]any{"title": "Split character boundary", "content": createBody})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("create page: %d - %s", resp.StatusCode, string(raw))
	}
	var created struct {
		ID      int    `json:"id"`
		Content string `json:"content"`
		Excerpt string `json:"excerpt"`
	}
	DecodeJSON(t, resp, &created)
	if created.Content != createBody {
		t.Fatalf("created content = %q, want the original body", created.Content)
	}
	if !utf8.ValidString(created.Excerpt) {
		t.Fatalf("created excerpt is not valid UTF-8: %q", created.Excerpt)
	}
	if want := strings.Repeat("a", 239) + "…"; created.Excerpt != want {
		t.Fatalf("created excerpt = %q, want %q", created.Excerpt, want)
	}

	updateBody := strings.Repeat("a", 238) + "😀" + " updated tail"
	patch := MakeAuthRequest(t, server, http.MethodPatch,
		fmt.Sprintf("/workspaces/%d/pages/%d", workspaceID, created.ID),
		map[string]any{"content": updateBody})
	defer patch.Body.Close()
	if patch.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(patch.Body)
		t.Fatalf("update page: %d - %s", patch.StatusCode, string(raw))
	}
	var updated struct {
		Content string `json:"content"`
		Excerpt string `json:"excerpt"`
	}
	DecodeJSON(t, patch, &updated)
	if updated.Content != updateBody {
		t.Fatalf("updated content = %q, want the original body", updated.Content)
	}
	if !utf8.ValidString(updated.Excerpt) {
		t.Fatalf("updated excerpt is not valid UTF-8: %q", updated.Excerpt)
	}
	if want := strings.Repeat("a", 238) + "…"; updated.Excerpt != want {
		t.Fatalf("updated excerpt = %q, want %q", updated.Excerpt, want)
	}

	fetch := MakeAuthRequest(t, server, http.MethodGet,
		fmt.Sprintf("/workspaces/%d/pages/%d", workspaceID, created.ID), nil)
	defer fetch.Body.Close()
	AssertStatusCode(t, fetch, http.StatusOK)
	var stored struct {
		Content string `json:"content"`
		Excerpt string `json:"excerpt"`
	}
	DecodeJSON(t, fetch, &stored)
	if stored.Content != updateBody || stored.Excerpt != updated.Excerpt {
		t.Fatalf("reloaded page = %q / %q", stored.Content, stored.Excerpt)
	}
}

// TestPageExcerptEndingAtBudgetStaysIntact covers the untouched boundary: a
// body whose byte length equals the budget keeps no ellipsis.
func TestPageExcerptEndingAtBudgetStaysIntact(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Page excerpt at budget", shortKey("PEB"))

	// 238 ASCII bytes plus one two-byte rune lands exactly on the budget.
	body := strings.Repeat("a", pageExcerptBudget-2) + "é"
	resp := MakeAuthRequest(t, server, http.MethodPost,
		fmt.Sprintf("/workspaces/%d/pages", workspaceID),
		map[string]any{"title": "Exact budget", "content": body})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var page struct {
		Content string `json:"content"`
		Excerpt string `json:"excerpt"`
	}
	DecodeJSON(t, resp, &page)
	if page.Excerpt != body {
		t.Fatalf("excerpt = %q, want the untouched body %q", page.Excerpt, body)
	}
}
