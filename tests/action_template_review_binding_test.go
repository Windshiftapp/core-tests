package tests

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestReviewLinkedPRTemplateRequiresReadyCodingAgent(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Review template binding", shortKey("RTB"))

	list := MakeAuthRequest(t, server, http.MethodGet, "/action-templates", nil)
	defer list.Body.Close()
	AssertStatusCode(t, list, http.StatusOK)
	var templates []struct {
		Key                        string `json:"key"`
		TriggerType                string `json:"trigger_type"`
		RequiresCodingAgentBinding bool   `json:"requires_coding_agent_binding"`
	}
	DecodeJSON(t, list, &templates)
	found := false
	for _, template := range templates {
		if template.Key == "review_linked_pr" {
			found = true
			if !template.RequiresCodingAgentBinding {
				t.Error("review_linked_pr must advertise requires_coding_agent_binding")
			}
			if template.TriggerType != "scm_pr_linked" {
				t.Errorf("trigger_type = %q, want scm_pr_linked", template.TriggerType)
			}
		}
	}
	if !found {
		t.Fatal("review_linked_pr missing from the template registry")
	}

	applyPath := fmt.Sprintf("/v2/workspaces/%d/action-templates/review_linked_pr/apply", workspaceID)
	missing := MakeAuthRequest(t, server, http.MethodPost, applyPath, nil)
	defer missing.Body.Close()
	AssertStatusCode(t, missing, http.StatusBadRequest)
	missingBody, _ := io.ReadAll(missing.Body)
	if !strings.Contains(string(missingBody), "ready coding agent") {
		t.Fatalf("missing-binding response = %s", missingBody)
	}

	invalid := MakeAuthRequest(t, server, http.MethodPost, applyPath, map[string]any{"binding_id": 999999})
	defer invalid.Body.Close()
	AssertStatusCode(t, invalid, http.StatusBadRequest)
	invalidBody, _ := io.ReadAll(invalid.Body)
	if !strings.Contains(string(invalidBody), "not a ready Coding agent") {
		t.Fatalf("invalid-binding response = %s", invalidBody)
	}
}
