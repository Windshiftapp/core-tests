//go:build test

package tests

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"windshift/internal/models"
)

func TestAgentQAAuthoringEnforcesCollectionBoundsWithoutMutation(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	ws, _ := CreateTestWorkspace(t, ts, "QA limits", shortKey("QLM"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", ws)
	steps := make([]map[string]string, 100)
	labels := make([]int, 100)
	for i := range steps {
		steps[i] = map[string]string{"action": fmt.Sprintf("Action %d", i+1), "expected": fmt.Sprintf("Result %d", i+1)}
		label := qaRequest[models.TestLabel](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-labels", ws), map[string]any{"name": fmt.Sprintf("label-%03d", i)}, 201)
		labels[i] = label.ID
	}
	created := qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"title": "At the bounds", "steps": steps, "label_ids": labels}, 201)
	casePath := fmt.Sprintf("%s/%d", path, created.ID)
	before := qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
	if len(before.TestSteps) != 100 || len(before.Labels) != 100 {
		t.Fatalf("exact bounds were not persisted: steps=%d labels=%d", len(before.TestSteps), len(before.Labels))
	}
	for _, tc := range []struct {
		name, field, want string
		value             any
	}{
		{"steps overflow", "steps", "at most 100 steps are allowed", append(append([]map[string]string(nil), steps...), map[string]string{"action": "Overflow"})},
		{"labels overflow", "label_ids", "at most 100 labels are allowed", append(append([]int(nil), labels...), labels[0])},
		{"duplicate labels", "label_ids", "label IDs must be unique", []int{labels[0], labels[0]}},
	} {
		for _, method := range []string{http.MethodPost, http.MethodPatch} {
			t.Run(tc.name+" "+method, func(t *testing.T) {
				target := path
				if method == http.MethodPatch {
					target = casePath
				}
				denied := qaRequest[map[string]any](t, ts, method, target, map[string]any{"title": "Must not persist", tc.field: tc.value}, 400)
				if !reflect.DeepEqual(denied["error"], map[string]any{"code": "invalid_request", "message": tc.want}) {
					t.Fatalf("denial=%v", denied)
				}
				after := qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
				if !reflect.DeepEqual(after, before) {
					t.Fatalf("rejection mutated persisted case: before=%+v after=%+v", before, after)
				}
			})
		}
	}
	listed := qaRequest[[]models.TestCase](t, ts, http.MethodGet, path+"?all=true", nil, 200)
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("invalid creates persisted: %+v", listed)
	}
}

func TestAgentQABulkUpdateRejectsDuplicateCaseIDsBeforeWriting(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	ws, _ := CreateTestWorkspace(t, ts, "QA duplicate cases", shortKey("QDC"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", ws)
	created := qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"title": "Unchanged", "status": "draft"}, 201)
	denied := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/bulk", map[string]any{"operation": "update", "test_case_ids": []int{created.ID, created.ID}, "patch": map[string]any{"status": "inactive"}}, 400)
	if !reflect.DeepEqual(denied["error"], map[string]any{"code": "invalid_request", "message": "test_case_ids must be unique"}) {
		t.Fatalf("denial=%v", denied)
	}
	after := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, created.ID), nil, 200)
	if after.Status != "draft" || after.Title != "Unchanged" {
		t.Fatalf("duplicate batch mutated case: %+v", after)
	}
}

func TestAgentQAEffectivenessDeniesForeignMilestoneWithoutLeaks(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	ws, _ := CreateTestWorkspace(t, ts, "QA milestone scope", shortKey("QMS"))
	foreign, _ := CreateTestWorkspace(t, ts, "Foreign milestone", shortKey("QMF"))
	milestone := qaRequest[models.Milestone](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/milestones", foreign), map[string]any{"name": "Private foreign release"}, 201)
	if milestone.IsGlobal {
		t.Fatal("fixture must be a non-global milestone")
	}
	for _, id := range []int{milestone.ID, 2147483647} {
		denied := qaRequest[map[string]any](t, ts, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/test-reports/effectiveness?milestone_id=%d", ws, id), nil, 404)
		if !reflect.DeepEqual(denied["error"], map[string]any{"code": "not_found", "message": "Resource not found"}) || denied["data"] != nil {
			t.Fatalf("milestone denial=%v", denied)
		}
	}
}

func TestAgentQABDDUpdateRejectsStepsAndKeepsFormatImmutable(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	ws, _ := CreateTestWorkspace(t, ts, "QA BDD edits", shortKey("QBE"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", ws)
	const source = "Feature: Login\nScenario: Reject expired token\nGiven an expired token\nThen access is denied\n"
	created := qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"format": "bdd", "gherkin": source}, 201)
	casePath := fmt.Sprintf("%s/%d", path, created.ID)
	before := qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
	for _, tc := range []struct {
		name, want string
		body       map[string]any
	}{
		{"BDD steps", "BDD cases use gherkin, not steps", map[string]any{"title": "Must not persist", "steps": []map[string]string{{"action": "Mixed representation", "expected": "Must be refused"}}}},
		{"immutable format", "Request body is not valid JSON", map[string]any{"format": "steps", "title": "Must not persist"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			denied := qaRequest[map[string]any](t, ts, http.MethodPatch, casePath, tc.body, 400)
			if !reflect.DeepEqual(denied["error"], map[string]any{"code": "invalid_request", "message": tc.want}) {
				t.Fatalf("denial=%v", denied)
			}
			after := qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("invalid edit changed BDD case: %+v", after)
			}
		})
	}
	renamed := "Feature: Login\nScenario: Reject revoked token\nGiven a revoked token\nThen access is denied\n"
	qaRequest[models.TestCase](t, ts, http.MethodPatch, casePath, map[string]any{"gherkin": renamed}, 200)
	after := qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
	if after.Title != "Reject revoked token" || after.BDD.Gherkin != renamed || after.Format != "bdd" {
		t.Fatalf("source-only edit lost synchronized title: %+v", after)
	}
	qaRequest[models.TestCase](t, ts, http.MethodPatch, casePath, map[string]any{"gherkin": source, "title": "Explicit title wins"}, 200)
	after = qaRequest[models.TestCase](t, ts, http.MethodGet, casePath, nil, 200)
	if after.Title != "Explicit title wins" || after.BDD.Gherkin != source {
		t.Fatalf("explicit title did not win: %+v", after)
	}
}
