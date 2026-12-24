//go:build test

package wscli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// runSemantics executes the CLI with the standard test credentials and no
// workspace default, so only the arguments and mocked server decide the path.
func runSemantics(t *testing.T, serverURL, stdinBody string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(stdinBody), &out, &errOut, map[string]string{
		"WS_URL":       serverURL,
		"WS_TOKEN":     "test-token",
		"WS_WORKSPACE": "",
	})
	return code, out.String(), errOut.String()
}

func patchBodies(requests []recordedRequest) []string {
	var bodies []string
	for _, request := range requests {
		if request.Method == http.MethodPatch {
			bodies = append(bodies, request.Body)
		}
	}
	return bodies
}

func milestonePage(w http.ResponseWriter, page int, milestones []map[string]any, totalPages, totalItems int) {
	writeJSON(w, http.StatusOK, map[string]any{
		"data": milestones,
		"pagination": map[string]any{
			"page": page, "total_pages": totalPages, "total_items": totalItems,
		},
	})
}

func itemPage(w http.ResponseWriter, items []map[string]any) {
	writeJSON(w, http.StatusOK, map[string]any{
		"data": items,
		"pagination": map[string]any{
			"page": 1, "total_pages": 1, "total_items": len(items),
		},
	})
}

func TestMilestoneWritePrefersExactNameAcrossPagesAndRejectsAmbiguity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/v2/items/42":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 42, "workspace_id": 7, "title": "Item", "workspace_item_number": 42,
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/v2/workspaces/7/milestones":
			switch r.URL.Query().Get("page") {
			case "1":
				milestonePage(w, 1, []map[string]any{
					{"id": 10, "name": "Release 10"},
					{"id": 20, "name": "Dup"},
				}, 2, 3)
			case "2":
				milestonePage(w, 2, []map[string]any{
					{"id": 11, "name": "Release 1"},
					{"id": 21, "name": "dup"},
				}, 2, 3)
			default:
				http.Error(w, "unexpected page", http.StatusBadRequest)
			}
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/api/v2/items/42":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 42, "workspace_id": 7, "title": "Item", "workspace_item_number": 42,
				"milestones": []map[string]any{{"id": 11, "name": "Release 1"}},
			}})
		default:
			http.NotFound(w, r)
		}
	})

	code, _, errOut := runSemantics(t, server.URL, "", "task", "set-milestone", "42", "Release 1")
	if code != 0 {
		t.Fatalf("exact milestone name returned %d: %s", code, errOut)
	}
	patches := patchBodies(requests())
	if len(patches) != 1 || !strings.Contains(patches[0], `"milestone_ids":[11]`) {
		t.Fatalf("expected one PATCH selecting milestone 11, got %v", patches)
	}

	code, _, errOut = runSemantics(t, server.URL, "", "task", "set-milestone", "42", "Release")
	if code == 0 {
		t.Fatal("ambiguous milestone name succeeded, want non-zero")
	}
	if !strings.Contains(errOut, "ambiguous") || !strings.Contains(errOut, "10") || !strings.Contains(errOut, "11") {
		t.Fatalf("ambiguous error does not name both candidates: %s", errOut)
	}
	if got := patchBodies(requests()); len(got) != 1 {
		t.Fatalf("ambiguous name wrote to the item: %v", got)
	}
}

func TestTaskMilestoneFilterUsesExactNameAcrossPages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/v2/workspaces/7/milestones":
			switch r.URL.Query().Get("page") {
			case "1":
				milestonePage(w, 1, []map[string]any{
					{"id": 10, "name": "Release 10"},
					{"id": 20, "name": "Dup"},
				}, 2, 3)
			case "2":
				milestonePage(w, 2, []map[string]any{
					{"id": 11, "name": "Release 1"},
					{"id": 21, "name": "dup"},
				}, 2, 3)
			default:
				http.Error(w, "unexpected page", http.StatusBadRequest)
			}
		case r.URL.Path == "/rest/api/v2/items":
			itemPage(w, nil)
		default:
			http.NotFound(w, r)
		}
	})

	code, _, errOut := runSemantics(t, server.URL, "", "task", "ls", "-w", "7", "--milestone", "Release 1")
	if code != 0 {
		t.Fatalf("task ls returned %d: %s", code, errOut)
	}
	var itemQuery string
	for _, request := range requests() {
		if request.Path == "/rest/api/v2/items" {
			itemQuery = request.Query
		}
	}
	if !strings.Contains(itemQuery, "milestone_id=11") {
		t.Fatalf("item list query = %q, want milestone_id=11", itemQuery)
	}

	code, _, errOut = runSemantics(t, server.URL, "", "task", "ls", "-w", "7", "--milestone", "Dup")
	if code == 0 {
		t.Fatal("ambiguous list filter succeeded, want non-zero")
	}
	if !strings.Contains(errOut, "ambiguous") {
		t.Fatalf("ambiguous list filter error = %s", errOut)
	}
}

func TestTaskCreatedUsesSupportedCreatorFilter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/users/me":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 5, "full_name": "Ada", "email": "ada@example.com", "username": "ada",
			}})
		case "/rest/api/v2/items":
			itemPage(w, nil)
		default:
			http.NotFound(w, r)
		}
	})

	code, _, errOut := runSemantics(t, server.URL, "", "task", "created")
	if code != 0 {
		t.Fatalf("task created returned %d: %s", code, errOut)
	}
	var itemQuery string
	for _, request := range requests() {
		if request.Path == "/rest/api/v2/items" {
			itemQuery = request.Query
		}
	}
	if !strings.Contains(itemQuery, "sub_ql=creator+%3D+5") {
		t.Fatalf("item list query = %q, want sub_ql creator = 5", itemQuery)
	}
	if strings.Contains(itemQuery, "creator_id") {
		t.Fatalf("item list query still sends the ignored creator_id: %q", itemQuery)
	}
}

func TestTaskDateFiltersUseV2QlBounds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/v2/items" {
			http.NotFound(w, r)
			return
		}
		itemPage(w, nil)
	})

	code, _, errOut := runSemantics(t, server.URL, "", "task", "ls", "--created", "today", "--updated", "-7d")
	if code != 0 {
		t.Fatalf("task ls returned %d: %s", code, errOut)
	}
	var itemQuery string
	for _, request := range requests() {
		if request.Path == "/rest/api/v2/items" {
			itemQuery = request.Query
		}
	}
	for _, want := range []string{"sub_ql=", "created+%3E%3D+", "created+%3C+", "updated+%3E%3D+", "updated+%3C+"} {
		if !strings.Contains(itemQuery, want) {
			t.Fatalf("item list query = %q, missing %q", itemQuery, want)
		}
	}
	for _, unwanted := range []string{"created_after", "created_before", "updated_after", "updated_before"} {
		if strings.Contains(itemQuery, unwanted) {
			t.Fatalf("item list query still sends %q: %q", unwanted, itemQuery)
		}
	}
}

func TestTaskGetLoadsRelatedCollectionsFromV2(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	comments := make([]map[string]any, 12)
	for i := range comments {
		comments[i] = map[string]any{
			"id": i + 1, "item_id": 42, "content": fmt.Sprintf("comment %d", i+1),
			"created_at": "2026-10-01T10:00:00Z", "updated_at": "2026-10-01T10:00:00Z",
		}
	}

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/items/42":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 42, "workspace_id": 7, "title": "Item", "workspace_item_number": 42,
			}})
		case "/rest/api/v2/items/42/available-transitions":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"available_transitions": []map[string]any{{"id": 3, "name": "Done", "category_color": "#00ff00"}},
			}})
		case "/rest/api/v2/items/42/comments":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"comments": comments, "has_more": false}})
		case "/rest/api/v2/items/42/attachments":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{
				"id": 9, "item_id": 42, "filename": "shot.png", "original_filename": "shot.png",
				"mime_type": "image/png", "file_size": 10, "created_at": "2026-10-01T10:00:00Z",
			}}})
		case "/rest/api/v2/items/42/children":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	})

	code, out, errOut := runSemantics(t, server.URL, "", "task", "get", "42")
	if code != 0 {
		t.Fatalf("task get returned %d: %s", code, errOut)
	}
	var item Item
	if err := json.Unmarshal([]byte(out), &item); err != nil {
		t.Fatalf("decode item: %v\n%s", err, out)
	}
	if len(item.Comments) != taskGetCommentLimit {
		t.Fatalf("comments = %d, want %d", len(item.Comments), taskGetCommentLimit)
	}
	if len(item.Attachments) != 1 || item.Attachments[0].ID != 9 {
		t.Fatalf("attachments = %+v, want attachment 9", item.Attachments)
	}
	if len(item.Transitions) != 1 || item.Transitions[0].ToStatusID != 3 {
		t.Fatalf("transitions = %+v, want transition to 3", item.Transitions)
	}
	code, tableOut, tableErr := runSemantics(t, server.URL, "", "task", "get", "42", "-o", "table")
	if code != 0 {
		t.Fatalf("task get -o table returned %d: %s", code, tableErr)
	}
	if !strings.Contains(tableOut, "Recent Comments:") || !strings.Contains(tableOut, "comment 1") {
		t.Fatalf("table output omits comments:\n%s", tableOut)
	}

	paths := make(map[string]bool)
	for _, request := range requests() {
		paths[request.Path] = true
	}
	for _, want := range []string{
		"/rest/api/v2/items/42/available-transitions",
		"/rest/api/v2/items/42/comments",
		"/rest/api/v2/items/42/attachments",
	} {
		if !paths[want] {
			t.Fatalf("missing related read %s; requests: %+v", want, requests())
		}
	}
}

func TestTaskGetReportsFailedRelatedRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, _ := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/items/42":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 42, "workspace_id": 7, "title": "Item", "workspace_item_number": 42,
			}})
		case "/rest/api/v2/items/42/comments":
			http.Error(w, "comments unavailable", http.StatusServiceUnavailable)
		case "/rest/api/v2/items/42/available-transitions":
			writeJSON(w, http.StatusOK, map[string]any{"available_transitions": []map[string]any{}})
		case "/rest/api/v2/items/42/attachments", "/rest/api/v2/items/42/children":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	})

	code, out, errOut := runSemantics(t, server.URL, "", "task", "get", "42")
	if code != 0 {
		t.Fatalf("task get returned %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "could not load comments") {
		t.Fatalf("stderr does not report the failed comment read: %s", errOut)
	}
	if strings.Contains(out, `"comments"`) {
		t.Fatalf("output claims comments were loaded:\n%s", out)
	}
}

func TestCommentCommandPathsShareBehavior(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/rest/api/v2/items/42/comments" {
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": 1, "item_id": 42, "content": "hello",
				"created_at": "2026-10-01T10:00:00Z", "updated_at": "2026-10-01T10:00:00Z",
			}})
			return
		}
		http.NotFound(w, r)
	})

	code, legacyOut, legacyErr := runSemantics(t, server.URL, "", "comment", "add", "42", "-m", "hello")
	if code != 0 {
		t.Fatalf("ws comment add returned %d: %s", code, legacyErr)
	}
	code, taskOut, taskErr := runSemantics(t, server.URL, "", "task", "comment", "add", "42", "-m", "hello")
	if code != 0 {
		t.Fatalf("ws task comment add returned %d: %s", code, taskErr)
	}
	if legacyOut != taskOut {
		t.Fatalf("comment spellings produced different output:\nlegacy: %s\ntask:   %s", legacyOut, taskOut)
	}
	var posts int
	for _, request := range requests() {
		if request.Method == http.MethodPost {
			posts++
			if request.Body != `{"content":"hello"}` {
				t.Fatalf("posted body = %q, want {\"content\":\"hello\"}", request.Body)
			}
		}
	}
	if posts != 2 {
		t.Fatalf("POST count = %d, want 2", posts)
	}
}

func TestAssetSetAndTypePathsShareOutput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/asset-sets":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{
				"id": 2, "name": "Fleet", "is_default": true, "asset_count": 1, "asset_type_count": 1,
			}}})
		case "/rest/api/v2/asset-sets/2/types":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{
				"id": 4, "set_id": 2, "name": "Laptop", "is_active": true, "asset_count": 1,
				"fields": []map[string]any{},
			}}})
		case "/rest/api/v2/asset-sets/2/assets":
			writeJSON(w, http.StatusOK, map[string]any{
				"data": []map[string]any{{
					"id": 8, "set_id": 2, "title": "ThinkPad", "asset_type_id": 4,
					"created_at": "2026-10-01T10:00:00Z", "updated_at": "2026-10-02T10:00:00Z",
					"asset_type": map[string]any{"id": 4, "name": "Laptop"},
					"status":     map[string]any{"id": 2, "name": "Active"},
				}},
				"pagination": map[string]any{"page": 1, "total_pages": 1, "total_items": 1},
			})
		default:
			http.NotFound(w, r)
		}
	})

	code, topOut, topErr := runSemantics(t, server.URL, "", "asset-set", "ls")
	if code != 0 {
		t.Fatalf("ws asset-set ls returned %d: %s", code, topErr)
	}
	code, nestedOut, nestedErr := runSemantics(t, server.URL, "", "asset", "set", "ls")
	if code != 0 {
		t.Fatalf("ws asset set ls returned %d: %s", code, nestedErr)
	}
	if topOut != nestedOut {
		t.Fatalf("asset set spellings produced different output:\n%s\n%s", topOut, nestedOut)
	}

	code, topOut, topErr = runSemantics(t, server.URL, "", "asset-type", "ls", "-s", "2")
	if code != 0 {
		t.Fatalf("ws asset-type ls returned %d: %s", code, topErr)
	}
	code, nestedOut, nestedErr = runSemantics(t, server.URL, "", "asset", "type", "ls", "-s", "2")
	if code != 0 {
		t.Fatalf("ws asset type ls returned %d: %s", code, nestedErr)
	}
	if topOut != nestedOut {
		t.Fatalf("asset type spellings produced different output:\n%s\n%s", topOut, nestedOut)
	}

	code, csvOut, csvErr := runSemantics(t, server.URL, "", "asset", "ls", "-s", "2", "-o", "csv")
	if code != 0 {
		t.Fatalf("ws asset ls -o csv returned %d: %s", code, csvErr)
	}
	if !strings.HasPrefix(csvOut, "ID,TITLE,TYPE,STATUS,CATEGORY,UPDATED\n") {
		t.Fatalf("asset CSV has the wrong header or fell back to JSON:\n%s", csvOut)
	}
	if !strings.Contains(csvOut, "8,ThinkPad,Laptop,Active,,2026-10-02T10:00:00Z") {
		t.Fatalf("asset CSV row = %q", csvOut)
	}

	code, csvOut, csvErr = runSemantics(t, server.URL, "", "asset", "type", "ls", "-s", "2", "-o", "csv")
	if code != 0 {
		t.Fatalf("ws asset type ls -o csv returned %d: %s", code, csvErr)
	}
	if !strings.HasPrefix(csvOut, "ID,NAME,FIELDS,ASSETS,ACTIVE\n") {
		t.Fatalf("asset type CSV has the wrong header or fell back to JSON:\n%s", csvOut)
	}

	// Both spellings must issue the same reads, without any mutation.
	for _, request := range requests() {
		if request.Method != http.MethodGet {
			t.Fatalf("read command issued %s %s", request.Method, request.Path)
		}
	}
}

func TestListSpellingsAndGroupErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, _ := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/items":
			itemPage(w, nil)
		case "/rest/api/v2/workspaces/7/pages":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	})

	for _, args := range [][]string{
		{"task", "ls"},
		{"task", "list"},
		{"page", "list", "-w", "7"},
		{"page", "ls", "-w", "7"},
	} {
		code, out, errOut := runSemantics(t, server.URL, "", args...)
		if code != 0 {
			t.Fatalf("%v returned %d: %s", args, code, errOut)
		}
		if strings.Contains(out, "Usage:") {
			t.Fatalf("%v printed parent help instead of running:\n%s", args, out)
		}
	}

	code, out, _ := runSemantics(t, server.URL, "", "task")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("bare group: code=%d out=%q", code, out)
	}
	code, _, errOut := runSemantics(t, server.URL, "", "task", "frobnicate")
	if code == 0 || !strings.Contains(errOut, `unknown command "frobnicate" for "ws task"`) {
		t.Fatalf("unknown child: code=%d stderr=%q", code, errOut)
	}
	code, out, _ = runSemantics(t, server.URL, "", "task", "comment", "help")
	if code != 0 || !strings.Contains(out, "Add a comment to a task") {
		t.Fatalf("trailing help: code=%d out=%q", code, out)
	}
}

func TestWorkspaceKeyResolvesAfterFirstPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, requests := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/workspaces":
			switch r.URL.Query().Get("page") {
			case "1":
				workspaces := make([]map[string]any, 100)
				for i := range workspaces {
					workspaces[i] = map[string]any{"id": i + 1, "key": fmt.Sprintf("WS%d", i+1), "name": "Workspace"}
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"data":       workspaces,
					"pagination": map[string]any{"page": 1, "total_pages": 2, "total_items": 101},
				})
			case "2":
				writeJSON(w, http.StatusOK, map[string]any{
					"data":       []map[string]any{{"id": 99, "key": "LATE", "name": "Late"}},
					"pagination": map[string]any{"page": 2, "total_pages": 2, "total_items": 101},
				})
			default:
				http.Error(w, "unexpected page", http.StatusBadRequest)
			}
		case "/rest/api/v2/items":
			itemPage(w, nil)
		default:
			http.NotFound(w, r)
		}
	})

	code, _, errOut := runSemantics(t, server.URL, "", "task", "ls", "-w", "LATE")
	if code != 0 {
		t.Fatalf("task ls with a page-two workspace returned %d: %s", code, errOut)
	}
	var itemQuery string
	for _, request := range requests() {
		if request.Path == "/rest/api/v2/items" {
			itemQuery = request.Query
		}
	}
	if !strings.Contains(itemQuery, "workspace_id=99") {
		t.Fatalf("item list query = %q, want workspace_id=99", itemQuery)
	}

	code, _, errOut = runSemantics(t, server.URL, "", "task", "ls", "-w", "MISSING")
	if code == 0 || !strings.Contains(errOut, "workspace not found: MISSING") {
		t.Fatalf("missing workspace: code=%d stderr=%q", code, errOut)
	}
}

func TestAuthRefreshRotatesProjectTokenFromSubdirectory(t *testing.T) {
	home := t.TempDir()
	writeGlobalConfig(t, home, "https://global.example.com", "global-old")
	t.Setenv("HOME", home)

	project := t.TempDir()
	writeFile(t, filepath.Join(project, "ws.toml"),
		"[server]\nurl = \"https://project.example.com\"\ntoken = \"project-old\"\n[defaults]\nworkspace_key = \"ENG\"\n")
	sub := filepath.Join(project, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Chdir(sub)

	prevTTY, prevManual := stdinIsTTY, initManual
	stdinIsTTY = func() bool { return true }
	initManual = true
	t.Cleanup(func() { stdinIsTTY, initManual = prevTTY, prevManual })

	code, out, errOut := runSemantics(t, "", "project-new\n", "auth", "refresh")
	if code != 0 {
		t.Fatalf("auth refresh returned %d: %s\n%s", code, errOut, out)
	}

	var projectCfg Config
	if _, err := toml.DecodeFile(filepath.Join(project, "ws.toml"), &projectCfg); err != nil {
		t.Fatalf("decode project config: %v", err)
	}
	if projectCfg.Server.Token != "project-new" {
		t.Fatalf("project token = %q, want project-new", projectCfg.Server.Token)
	}
	var globalCfg Config
	if _, err := toml.DecodeFile(filepath.Join(home, ".config", "ws", "config.toml"), &globalCfg); err != nil {
		t.Fatalf("decode global config: %v", err)
	}
	if globalCfg.Server.Token != "global-old" {
		t.Fatalf("global token = %q, want global-old unchanged", globalCfg.Server.Token)
	}
	if _, err := os.Stat(filepath.Join(sub, "ws.toml")); !os.IsNotExist(err) {
		t.Fatalf("auth refresh created a stray ws.toml in the subdirectory: %v", err)
	}
}

func TestInitRefreshFromSubdirectoryRotatesProjectOwner(t *testing.T) {
	home := t.TempDir()
	writeGlobalConfig(t, home, "https://global.example.com", "global-old")
	t.Setenv("HOME", home)

	server, _ := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/workspaces":
			writeJSON(w, http.StatusOK, map[string]any{
				"data":       []map[string]any{{"id": 7, "key": "ENG", "name": "Engineering"}},
				"pagination": map[string]any{"page": 1, "total_pages": 1, "total_items": 1},
			})
		case "/rest/api/v2/workspaces/7":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"id": 7, "key": "ENG", "name": "Engineering"}})
		case "/rest/api/v2/workspaces/7/statuses", "/rest/api/v2/workspaces/7/item-types", "/rest/api/v2/workspaces/7/workflows":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	})

	project := t.TempDir()
	writeFile(t, filepath.Join(project, "ws.toml"),
		fmt.Sprintf("[server]\nurl = %q\ntoken = \"project-old\"\n[defaults]\nworkspace_key = \"ENG\"\n", server.URL))
	sub := filepath.Join(project, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Chdir(sub)

	prevTTY, prevManual := stdinIsTTY, initManual
	stdinIsTTY = func() bool { return true }
	initManual = true
	t.Cleanup(func() { stdinIsTTY, initManual = prevTTY, prevManual })

	code, out, errOut := runSemantics(t, "", "project-new\n", "init", "--refresh")
	if code != 0 {
		t.Fatalf("init --refresh returned %d: %s\n%s", code, errOut, out)
	}

	var projectCfg Config
	if _, err := toml.DecodeFile(filepath.Join(project, "ws.toml"), &projectCfg); err != nil {
		t.Fatalf("decode project config: %v", err)
	}
	if projectCfg.Server.Token != "project-new" {
		t.Fatalf("project token = %q, want project-new", projectCfg.Server.Token)
	}
	var globalCfg Config
	if _, err := toml.DecodeFile(filepath.Join(home, ".config", "ws", "config.toml"), &globalCfg); err != nil {
		t.Fatalf("decode global config: %v", err)
	}
	if globalCfg.Server.Token != "global-old" {
		t.Fatalf("global token = %q, want global-old unchanged", globalCfg.Server.Token)
	}
	if _, err := os.Stat(filepath.Join(sub, "ws.toml")); !os.IsNotExist(err) {
		t.Fatalf("init --refresh created a stray ws.toml in the subdirectory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, "WINDSHIFT.md")); err != nil {
		t.Fatalf("init --refresh did not write WINDSHIFT.md next to the project config: %v", err)
	}
}

func TestConfigAliasesRefreshMatchesConfigRefresh(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	server, _ := milestoneCommentServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/v2/workspaces":
			writeJSON(w, http.StatusOK, map[string]any{
				"data":       []map[string]any{{"id": 7, "key": "ENG", "name": "Engineering"}},
				"pagination": map[string]any{"page": 1, "total_pages": 1, "total_items": 1},
			})
		case "/rest/api/v2/workspaces/7/statuses":
			writeJSON(w, http.StatusOK, v2StatusDocument([]Status{{ID: 3, Name: "Done", IsCompleted: true}}))
		default:
			http.NotFound(w, r)
		}
	})

	for _, spelling := range [][]string{{"config", "refresh"}, {"config", "aliases", "refresh"}} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "ws.toml"), "[defaults]\nworkspace_key = \"ENG\"\n")
		t.Chdir(dir)

		code, out, errOut := runSemantics(t, server.URL, "", spelling...)
		if code != 0 {
			t.Fatalf("%v returned %d: %s\n%s", spelling, code, errOut, out)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "ws.toml"))
		if err != nil {
			t.Fatalf("read ws.toml: %v", err)
		}
		if !strings.Contains(string(raw), "status_aliases") {
			t.Fatalf("%v did not write aliases:\n%s", spelling, raw)
		}
	}
}
