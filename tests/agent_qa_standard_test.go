//go:build test

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/agentskills"
	"windshift/internal/models"
)

// The scripted model exercises real binding admission, skill disclosure, tools,
// mention chaining and persistence. It does not qualify a live model's judgment.
func TestAgentQAStandardDraftAndIndependentReview(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "Standard QA", shortKey("SQA"))
	itemID := CreateTestItem(t, ts, wsID, "Expired token returns 401 and creates no session")
	page := qaRequest[models.Page](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/pages", wsID), map[string]any{"title": "Team QA Standard", "content": agentskills.TestCaseStandardPage}, 201)
	skill := qaRequest[models.WorkspaceAgentSkill](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/agent-skills", wsID), map[string]any{
		"name": "test-case-standard", "description": "Draft and independently review QA cases", "body": agentskills.TestCaseStandardBody, "page_ids": []int{page.ID}, "enabled": true,
	}, 201)
	var mu sync.Mutex
	var caseID, reviewerID int
	var modelErrors []string
	finished := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "qa-scripted"}}})
			return
		}
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		review, step := false, 0
		for _, message := range req.Messages {
			if message.Role == "system" && strings.Contains(message.Content, "Purpose: qa-review") {
				review = true
			}
			if message.Role == "tool" {
				step++
				if strings.Contains(message.Content, `"error"`) {
					modelErrors = append(modelErrors, message.Content)
				}
				var created struct {
					ID    int
					Title string
					Body  string
				}
				payload := message.Content
				if start, end := strings.Index(payload, "{"), strings.LastIndex(payload, "}"); start >= 0 && end >= start {
					payload = payload[start : end+1]
				}
				_ = json.Unmarshal([]byte(payload), &created)
				if created.Title == "Reject expired login token" && created.ID > 0 {
					caseID = created.ID
				}
				if created.Body != "" && (!strings.Contains(created.Body, "TC-05") || !strings.Contains(created.Body, "Team QA Standard")) {
					modelErrors = append(modelErrors, "skill omitted saved standard page")
				}
			}
		}
		var name string
		var args any
		answer := "Draft handed to independent reviewer."
		if !review {
			switch step {
			case 0:
				name, args = "get_item", map[string]any{"item_id": itemID}
			case 1:
				name, args = "get_agent_skill", map[string]any{"skill_id": skill.ID}
			case 2:
				name, args = "create_test_case", map[string]any{"workspace_id": wsID, "title": "Reject expired login token", "status": "draft", "preconditions": "Synthetic fixture seed 2184; cleanup generated identity", "steps": []map[string]string{{"action": "Submit expired token", "data": "expired@example.invalid", "expected": "Works"}}}
			case 3:
				name, args = "add_comment", map[string]any{"item_id": itemID, "content": fmt.Sprintf("@{QA Reviewer#%d} Review case %d against the saved standard; reject generic oracles.", reviewerID, caseID)}
			}
		} else {
			answer = "REJECTED / TC-05: Works is not an observable oracle. REPAIRED / TC-05: HTTP 401; no session created. Re-read persisted case; remains draft. No execution claimed."
			switch step {
			case 0:
				name, args = "get_item", map[string]any{"item_id": itemID}
			case 1:
				name, args = "get_agent_skill", map[string]any{"skill_id": skill.ID}
			case 2:
				name, args = "get_test_case", map[string]any{"workspace_id": wsID, "test_case_id": caseID}
			case 3:
				name, args = "update_test_case", map[string]any{"workspace_id": wsID, "test_case_id": caseID, "steps": []map[string]string{{"action": "Submit expired token", "data": "expired@example.invalid", "expected": "HTTP 401; no session created"}}}
			case 4:
				name, args = "get_test_case", map[string]any{"workspace_id": wsID, "test_case_id": caseID}
			}
		}
		message := map[string]any{"role": "assistant", "content": answer}
		reason := "stop"
		if name != "" {
			raw, _ := json.Marshal(args)
			message["content"] = nil
			message["tool_calls"] = []map[string]any{{"id": fmt.Sprintf("call-%t-%d", review, step), "type": "function", "function": map[string]any{"name": name, "arguments": string(raw)}}}
			reason = "tool_calls"
		} else if review {
			select {
			case finished <- struct{}{}:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": reason}}})
	}))
	defer model.Close()
	connection := qaRequest[map[string]any](t, ts, http.MethodPost, "/admin/llm-connections", map[string]any{"name": "Scripted QA", "provider_type": "local", "model": "qa-scripted", "base_url": model.URL, "is_enabled": true}, 201)
	createProfile := func(purpose, handle string) models.WorkspaceAgentBinding {
		profile := qaRequest[models.WorkspaceAgentBinding](t, ts, http.MethodPost, fmt.Sprintf("/workspaces/%d/agent-profiles", wsID), map[string]any{
			"template_key": "qa_test_engineer", "profile_type": "standard", "name": handle, "handle": handle, "purpose": purpose,
			"instructions": "Activate test-case-standard and perform only the assigned pass.", "capability_groups": []string{"tests"}, "llm_connection_id": connection["id"], "skill_ids": []int{skill.ID},
		}, 201)
		if len(profile.CapabilityGroups) != 1 || profile.CapabilityGroups[0] != "tests" {
			t.Fatalf("created profile ignored tests capability: %+v", profile)
		}
		AssignWorkspaceRole(t, ts, profile.ActingUserID, wsID, "Administrator")
		qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("/workspaces/%d/agent-profiles/%d/ready", wsID, profile.ID), map[string]any{}, 200)
		return profile
	}
	reviewer := createProfile("qa-review", "qa-reviewer")
	drafter := createProfile("qa-draft", "qa-drafter")
	mu.Lock()
	reviewerID = reviewer.ActingUserID
	mu.Unlock()
	qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/comments", itemID), map[string]any{"content": fmt.Sprintf("@{QA Drafter#%d} Draft and hand off this criterion.", drafter.ActingUserID)}, 201)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	select {
	case <-finished:
	case <-ctx.Done():
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("review did not complete: model errors %v", modelErrors)
	}
	// Read the observable run state until the final comment transaction completes.
	var runs []models.AgentRun
	for {
		listed := qaRequest[struct {
			Runs []models.AgentRun `json:"runs"`
		}](t, ts, http.MethodGet, fmt.Sprintf("/v2/items/%d/agent-runs", itemID), nil, 200)
		runs = listed.Runs
		complete := len(runs) == 2
		for _, run := range runs {
			if run.Status == models.AgentRunStatusFailed {
				events := qaRequest[map[string]any](t, ts, http.MethodGet, fmt.Sprintf("/v2/agent-runs/%d/events", run.ID), nil, 200)
				mu.Lock()
				failures := append([]string(nil), modelErrors...)
				mu.Unlock()
				t.Fatalf("run failed: %s; events %v; tool failures %v", run.Error, events, failures)
			}
			if run.Status != models.AgentRunStatusSucceeded {
				complete = false
			}
		}
		if complete {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("runs did not finish: %+v", runs)
		default:
		}
	}
	var draftRun, reviewRun models.AgentRun
	for _, run := range runs {
		if run.BindingID != nil && *run.BindingID == drafter.ID {
			draftRun = run
		}
		if run.BindingID != nil && *run.BindingID == reviewer.ID {
			reviewRun = run
		}
	}
	if reviewRun.ParentRunID == nil || *reviewRun.ParentRunID != draftRun.ID || reviewRun.ChainDepth != draftRun.ChainDepth+1 {
		t.Fatalf("lineage = draft %+v review %+v", draftRun, reviewRun)
	}
	mu.Lock()
	savedCaseID := caseID
	failures := append([]string(nil), modelErrors...)
	mu.Unlock()
	if len(failures) > 0 {
		t.Fatalf("model tool errors: %v", failures)
	}
	got := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/test-cases/%d", wsID, savedCaseID), nil, 200)
	if got.Status != "draft" || len(got.TestSteps) != 1 || got.TestSteps[0].Expected != "HTTP 401; no session created" || got.TestSteps[0].Data != "expired@example.invalid" {
		t.Fatalf("review did not persist repair: %+v", got)
	}
	commentPage := qaRequest[struct {
		Comments []models.Comment `json:"comments"`
	}](t, ts, http.MethodGet, fmt.Sprintf("/v2/items/%d/comments", itemID), nil, 200)
	comments := commentPage.Comments
	found := false
	for _, comment := range comments {
		if comment.AuthorID != nil && *comment.AuthorID == reviewer.ActingUserID && strings.Contains(comment.Content, "REJECTED / TC-05") && strings.Contains(comment.Content, "REPAIRED / TC-05") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no independent rejection/repair evidence: %+v", comments)
	}
}
