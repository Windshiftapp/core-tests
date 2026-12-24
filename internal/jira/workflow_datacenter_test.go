//go:build test

package jira

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/time/rate"
)

const dcWorkflowDesignerLayout = `{
	"isDraft": false,
	"layout": {
		"statuses": [
			{"id": "S<1>", "name": "To Do", "initial": false, "statusId": "10000"},
			{"id": "I<1>", "name": "Create", "initial": true},
			{"id": "S<11>", "name": "Done", "initial": false, "statusId": "10001"}
		],
		"transitions": [
			{"id": "IA<1:I<1>:S<1>>", "name": "Create", "sourceId": "I<1>", "targetId": "S<1>",
			 "initial": true, "globalTransition": false,
			 "transitionOptions": [{"name": "Validators", "count": 1}, {"name": "Post Functions", "count": 3}]},
			{"id": "A<21:S<1>:S<11>>", "name": "Done", "sourceId": "S<1>", "targetId": "S<11>",
			 "globalTransition": false,
			 "transitionOptions": [{"name": "Conditions", "count": 2}, {"name": "Validators", "count": 1}]},
			{"id": "A<31:S<11>:S<11>>", "name": "Reopen", "sourceId": "S<11>", "targetId": "S<11>",
			 "globalTransition": true, "loopedTransition": true, "transitionOptions": []}
		]
	}
}`

func newDataCenterWorkflowTestClient(t *testing.T, scheme string, designerStatus int) (*dataCenterClient, *[]string) {
	t.Helper()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/2/project/10000/workflowscheme":
			_, _ = w.Write([]byte(scheme))
		case "/rest/workflowDesigner/latest/workflows":
			if designerStatus != http.StatusOK {
				http.Error(w, "not available", designerStatus)
				return
			}
			_, _ = w.Write([]byte(dcWorkflowDesignerLayout))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := &dataCenterClient{
		baseURL:    server.URL + "/rest/api/2",
		authHeader: "Bearer pat",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}
	return client, &paths
}

func TestDataCenterGetProjectWorkflowConfigurationMapsDesignerLayout(t *testing.T) {
	t.Parallel()

	scheme := `{"id":10100,"defaultWorkflow":"Default WF","issueTypeMappings":{"10001":"Special WF"}}`
	client, paths := newDataCenterWorkflowTestClient(t, scheme, http.StatusOK)

	config, err := client.GetProjectWorkflowConfiguration(context.Background(), "10000", []string{"10000", "10001"})
	if err != nil {
		t.Fatalf("GetProjectWorkflowConfiguration() error = %v", err)
	}

	if config.IssueTypeWorkflowIDs["10000"] != "Default WF" || config.IssueTypeWorkflowIDs["10001"] != "Special WF" {
		t.Fatalf("issue type mappings = %#v", config.IssueTypeWorkflowIDs)
	}
	if config.RulesComplete {
		t.Fatal("RulesComplete = true, want false: the designer API exposes guard counts, not definitions")
	}
	if len(config.Workflows) != 2 {
		t.Fatalf("workflows = %d, want 2", len(config.Workflows))
	}

	var defaultWorkflow *JiraWorkflowConfiguration
	for index := range config.Workflows {
		if config.Workflows[index].Name == "Default WF" {
			defaultWorkflow = &config.Workflows[index]
		}
	}
	if defaultWorkflow == nil {
		t.Fatal("Default WF missing from configuration")
	}
	if len(defaultWorkflow.StatusIDs) != 2 || defaultWorkflow.StatusIDs[0] != "10000" || defaultWorkflow.StatusIDs[1] != "10001" {
		t.Fatalf("status ids = %v, want [10000 10001]", defaultWorkflow.StatusIDs)
	}
	if len(defaultWorkflow.Transitions) != 3 {
		t.Fatalf("transitions = %d, want 3", len(defaultWorkflow.Transitions))
	}

	byName := map[string]JiraConfiguredWorkflowTransition{}
	for _, transition := range defaultWorkflow.Transitions {
		byName[transition.Name] = transition
	}
	create := byName["Create"]
	if create.Type != JiraWorkflowTransitionInitial || create.ToStatusID != "10000" {
		t.Fatalf("Create transition = %#v, want INITIAL -> 10000", create)
	}
	if create.ValidatorCount != 1 || create.ActionCount != 3 {
		t.Fatalf("Create counts = validators %d actions %d, want 1/3", create.ValidatorCount, create.ActionCount)
	}
	done := byName["Done"]
	if done.Type != JiraWorkflowTransitionDirected || len(done.FromStatusIDs) != 1 || done.FromStatusIDs[0] != "10000" || done.ToStatusID != "10001" {
		t.Fatalf("Done transition = %#v, want DIRECTED 10000 -> 10001", done)
	}
	if done.ConditionCount != 2 || done.ValidatorCount != 1 {
		t.Fatalf("Done counts = conditions %d validators %d, want 2/1", done.ConditionCount, done.ValidatorCount)
	}
	reopen := byName["Reopen"]
	if reopen.Type != JiraWorkflowTransitionGlobal || reopen.ToStatusID != "10001" {
		t.Fatalf("Reopen transition = %#v, want GLOBAL -> 10001", reopen)
	}

	// The scheme is read once; the designer is read once per distinct workflow.
	wantPaths := map[string]int{
		"/rest/api/2/project/10000/workflowscheme": 1,
		"/rest/workflowDesigner/latest/workflows":  2,
	}
	gotPaths := map[string]int{}
	for _, path := range *paths {
		gotPaths[path]++
	}
	for path, want := range wantPaths {
		if gotPaths[path] != want {
			t.Fatalf("request path %q called %d times, want %d (all: %v)", path, gotPaths[path], want, *paths)
		}
	}
}

func TestDataCenterGetProjectWorkflowConfigurationFallsBackWhenDesignerUnavailable(t *testing.T) {
	t.Parallel()

	scheme := `{"id":10100,"defaultWorkflow":"Default WF","issueTypeMappings":{}}`
	client, _ := newDataCenterWorkflowTestClient(t, scheme, http.StatusNotFound)

	_, err := client.GetProjectWorkflowConfiguration(context.Background(), "10000", []string{"10000"})
	if !errors.Is(err, ErrWorkflowConfigurationNotAvailable) {
		t.Fatalf("error = %v, want ErrWorkflowConfigurationNotAvailable", err)
	}
}

func TestDataCenterGetProjectWorkflowConfigurationFallsBackWhenSchemeMissing(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	client := &dataCenterClient{
		baseURL:    server.URL + "/rest/api/2",
		authHeader: "Bearer pat",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}

	_, err := client.GetProjectWorkflowConfiguration(context.Background(), "10000", []string{"10000"})
	if !errors.Is(err, ErrWorkflowConfigurationNotAvailable) {
		t.Fatalf("error = %v, want ErrWorkflowConfigurationNotAvailable", err)
	}
}

// Guards against the designer response shape silently changing under us.
func TestDataCenterWorkflowDesignerLayoutDecodes(t *testing.T) {
	t.Parallel()

	var layout jiraWorkflowDesignerResponse
	if err := json.Unmarshal([]byte(dcWorkflowDesignerLayout), &layout); err != nil {
		t.Fatalf("decode designer layout: %v", err)
	}
	if len(layout.Layout.Statuses) != 3 || len(layout.Layout.Transitions) != 3 {
		t.Fatalf("decoded statuses=%d transitions=%d", len(layout.Layout.Statuses), len(layout.Layout.Transitions))
	}
}
