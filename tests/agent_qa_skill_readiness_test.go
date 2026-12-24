//go:build test

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"windshift/internal/agentskills"
	"windshift/internal/models"
	"windshift/internal/services"
)

func TestAgentQASkillBudgetsSurfaceBeforeRunAdmission(t *testing.T) {
	for _, scenario := range []string{"attachment count", "aggregate content", "legacy attachment count"} {
		t.Run(scenario, func(t *testing.T) {
			ts, cleanup := StartIsolatedTestServer(t, GetDBType())
			defer cleanup()
			CreateBearerToken(t, ts)
			ws, _ := CreateTestWorkspace(t, ts, "Skill readiness", shortKey("SKR"))
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "qa"}}})
			}))
			defer model.Close()
			connection := qaRequest[map[string]any](t, ts, http.MethodPost, "/admin/llm-connections", map[string]any{"name": "QA", "provider_type": "local", "model": "qa", "base_url": model.URL, "is_enabled": true}, 201)
			count, body := 33, "small"
			if scenario == "aggregate content" {
				count, body = 2, strings.Repeat("x", 33000)
			}
			ids := make([]int, count)
			for i := range ids {
				skill := qaRequest[models.WorkspaceAgentSkill](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/agent-skills", ws), map[string]any{"name": fmt.Sprintf("skill-%02d", i), "body": body, "enabled": true}, 201)
				ids[i] = skill.ID
			}
			profile := qaRequest[models.WorkspaceAgentBinding](t, ts, http.MethodPost, fmt.Sprintf("/workspaces/%d/agent-profiles", ws), map[string]any{
				"template_key": "qa_test_engineer", "profile_type": "standard", "name": "QA", "handle": "qa-readiness", "llm_connection_id": connection["id"], "skill_ids": []int{ids[0]},
			}, 201)
			AssignWorkspaceRole(t, ts, profile.ActingUserID, ws, "Administrator")
			profilePath := fmt.Sprintf("/workspaces/%d/agent-profiles/%d", ws, profile.ID)
			configPath := fmt.Sprintf("/workspaces/%d/agent-bindings/%d/agent-config", ws, profile.ID)
			if scenario == "attachment count" {
				listPath := fmt.Sprintf("/workspaces/%d/agent-bindings", ws)
				before := qaRequest[[]map[string]any](t, ts, http.MethodGet, listPath, nil, 200)
				denied := qaRequest[map[string]any](t, ts, http.MethodPut, configPath, map[string]any{"instructions": "Must not persist", "skill_ids": ids}, 400)
				if denied["error"] != agentskills.ErrSnapshotTooLarge.Error() || denied["code"] != "INVALID_INPUT" {
					t.Fatalf("denial=%v", denied)
				}
				after := qaRequest[[]map[string]any](t, ts, http.MethodGet, listPath, nil, 200)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("rejected config mutated profile: before=%v after=%v", before, after)
				}
				qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("/workspaces/%d/agent-profiles", ws), map[string]any{
					"template_key": "qa_test_engineer", "profile_type": "standard", "name": "Overflow", "handle": "qa-overflow", "llm_connection_id": connection["id"], "skill_ids": ids,
				}, 400)
				after = qaRequest[[]map[string]any](t, ts, http.MethodGet, listPath, nil, 200)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("rejected creation persisted a binding: %v", after)
				}
				// Duplicate IDs do not consume additional attachment slots.
				qaRequest[map[string]any](t, ts, http.MethodPut, configPath, map[string]any{"skill_ids": append(ids[:32:32], ids[0])}, 200)
			} else {
				if scenario == "legacy attachment count" {
					qaRequest[models.WorkspaceAgentBinding](t, ts, http.MethodPost, profilePath+"/ready", nil, 200)
					// Legacy-only fixture: older deployments allowed attachments the API now rejects.
					for _, id := range ids[1:] {
						if _, err := ts.DB().Exec("INSERT INTO workspace_agent_binding_skills (binding_id, skill_id) VALUES (?, ?)", profile.ID, id); err != nil {
							t.Fatal(err)
						}
					}
					catalog := qaRequest[[]struct {
						Available    bool   `json:"available"`
						Availability string `json:"availability"`
					}](t, ts, http.MethodGet, fmt.Sprintf("/workspaces/%d/agent-profiles", ws), nil, 200)
					if len(catalog) != 1 || catalog[0].Available || catalog[0].Availability != "needs_setup" {
						t.Fatalf("legacy Ready profile still advertised as available: %+v", catalog)
					}
				} else {
					qaRequest[map[string]any](t, ts, http.MethodPut, configPath, map[string]any{"skill_ids": ids}, 200)
				}
				for _, endpoint := range []struct {
					method, suffix string
					status         int
				}{{http.MethodGet, "/validation", 200}, {http.MethodPost, "/ready", 422}} {
					validation := qaRequest[services.ProfileValidationResult](t, ts, endpoint.method, profilePath+endpoint.suffix, nil, endpoint.status)
					if validation.Ready || len(validation.Errors) != 1 || validation.Errors[0].Code != "skill_snapshot_invalid" || validation.Errors[0].Message != agentskills.ErrSnapshotTooLarge.Error() || validation.Errors[0].Dependency != "skills" || validation.Errors[0].Hint == "" {
						t.Fatalf("validation=%+v", validation)
					}
				}
				if scenario == "aggregate content" {
					qaRequest[models.WorkspaceAgentSkill](t, ts, http.MethodPatch, fmt.Sprintf("/v2/workspaces/%d/agent-skills/%d", ws, ids[1]), map[string]any{"body": "smaller"}, 200)
				} else {
					qaRequest[map[string]any](t, ts, http.MethodPut, configPath, map[string]any{"skill_ids": ids[:32]}, 200)
				}
			}
			validation := qaRequest[services.ProfileValidationResult](t, ts, http.MethodGet, profilePath+"/validation", nil, 200)
			if !validation.Ready || len(validation.Errors) != 0 {
				t.Fatalf("recovered validation=%+v", validation)
			}
			ready := qaRequest[models.WorkspaceAgentBinding](t, ts, http.MethodPost, profilePath+"/ready", nil, 200)
			if ready.Lifecycle != models.AgentLifecycleReady {
				t.Fatalf("lifecycle=%s", ready.Lifecycle)
			}
		})
	}
}
