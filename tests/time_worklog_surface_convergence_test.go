package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

type surfaceWorklog struct {
	ID                int             `json:"id"`
	ProjectID         int             `json:"project_id"`
	Description       string          `json:"description"`
	DurationMinutes   int             `json:"duration_minutes"`
	ProjectMaxHours   json.RawMessage `json:"project_max_hours"`
	ProjectTotalHours json.RawMessage `json:"project_total_hours"`
}

func (w surfaceWorklog) assertNoProjectBudget(t *testing.T) {
	t.Helper()
	if w.ProjectMaxHours != nil || w.ProjectTotalHours != nil {
		t.Errorf("worklog %d included project_max_hours=%s project_total_hours=%s", w.ID, w.ProjectMaxHours, w.ProjectTotalHours)
	}
}

func TestTimeWorklogLifecycleConvergesAcrossSessionAndBearerSurfaces(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	projectID := createTimeProjectFixture(t, server, "Worklog convergence")
	projectURL := fmt.Sprintf("/rest/api/v2/time/projects/%d", projectID)
	budget := MakeBearerRequest(t, server, http.MethodPatch, projectURL, map[string]any{
		"settings": map[string]any{"max_hours": 20},
	})
	defer budget.Body.Close()
	AssertStatusCode(t, budget, http.StatusOK)

	create := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/worklogs", map[string]any{
		"project_id": projectID, "description": "Session worklog", "date": "2026-09-02", "duration": "75m",
	})
	defer create.Body.Close()
	AssertStatusCode(t, create, http.StatusCreated)
	var worklog surfaceWorklog
	DecodeJSON(t, create, &worklog)
	worklog.assertNoProjectBudget(t)
	if worklog.ID == 0 || worklog.ProjectID != projectID || worklog.DurationMinutes != 75 {
		t.Fatalf("session-created worklog = %+v", worklog)
	}

	for _, endpoint := range []string{"/rest/api/v2/time/worklogs", "/rest/api/v1/time/worklogs"} {
		t.Run(endpoint, func(t *testing.T) {
			list := MakeBearerRequest(t, server, http.MethodGet, fmt.Sprintf("%s?project_id=%d", endpoint, projectID), nil)
			defer list.Body.Close()
			AssertStatusCode(t, list, http.StatusOK)
			var page struct {
				Data []surfaceWorklog `json:"data"`
			}
			DecodeJSON(t, list, &page)
			if len(page.Data) != 1 || page.Data[0].ID != worklog.ID || page.Data[0].DurationMinutes != 75 {
				t.Fatalf("bearer worklog list = %+v", page.Data)
			}
			page.Data[0].assertNoProjectBudget(t)
		})
	}

	getProject := MakeBearerRequest(t, server, http.MethodGet, projectURL, nil)
	defer getProject.Body.Close()
	AssertStatusCode(t, getProject, http.StatusOK)
	var project struct {
		TotalHours float64 `json:"total_hours"`
		Settings   struct {
			MaxHours float64 `json:"max_hours"`
		} `json:"settings"`
	}
	DecodeJSON(t, getProject, &project)
	if project.TotalHours != 1.25 || project.Settings.MaxHours != 20 {
		t.Fatalf("project budget = %+v, want 1.25 of 20 hours", project)
	}

	update := MakeBearerRequest(t, server, http.MethodPatch,
		fmt.Sprintf("/rest/api/v2/time/worklogs/%d", worklog.ID), map[string]any{"description": "Bearer description"})
	defer update.Body.Close()
	AssertStatusCode(t, update, http.StatusOK)
	var updated surfaceWorklog
	DecodeJSON(t, update, &updated)
	updated.assertNoProjectBudget(t)

	get := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/time/worklogs/%d", worklog.ID), nil)
	defer get.Body.Close()
	AssertStatusCode(t, get, http.StatusOK)
	var detail surfaceWorklog
	DecodeJSON(t, get, &detail)
	detail.assertNoProjectBudget(t)
	if detail.Description != "Bearer description" || detail.DurationMinutes != 75 {
		t.Fatalf("session worklog after bearer update = %+v", detail)
	}

	remove := MakeBearerRequest(t, server, http.MethodDelete,
		fmt.Sprintf("/rest/api/v2/time/worklogs/%d", worklog.ID), nil)
	defer remove.Body.Close()
	AssertStatusCode(t, remove, http.StatusNoContent)

	deleted := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/time/worklogs/%d", worklog.ID), nil)
	defer deleted.Body.Close()
	AssertStatusCode(t, deleted, http.StatusNotFound)
}
