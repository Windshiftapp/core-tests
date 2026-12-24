//go:build test

package jira

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/time/rate"
)

func newCompanionTestClient(t *testing.T, handler http.HandlerFunc) *dataCenterClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &dataCenterClient{
		baseURL:    server.URL + "/rest/api/2",
		authHeader: "Bearer pat",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}
}

func TestDataCenterGetProjectWorkflowConfigurationPrefersCompanion(t *testing.T) {
	t.Parallel()

	client := newCompanionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/windshift-import/1.0/capabilities":
			_, _ = w.Write([]byte(`{"pluginVersion":"1.0.0","capabilities":["workflows","screens"]}`))
		case "/rest/api/2/project/10000":
			_, _ = w.Write([]byte(`{"id":"10000","key":"WSCL"}`))
		case "/rest/windshift-import/1.0/project/WSCL/workflows":
			_, _ = w.Write([]byte(`{
				"defaultWorkflow":"WF","issueTypeWorkflowIds":{},
				"workflows":[{"id":"WF","name":"WF","statuses":[{"id":"1","name":"To Do"}],
					"transitions":[{"id":"21","name":"Done","type":"DIRECTED","fromStatusIds":["1"],"toStatusId":"2",
						"conditions":[{"type":"class","class":"com.atlassian.jira.workflow.condition.UserIsInGroupCondition","kind":"user_in_group","args":{"groupName":"devs"}}],
						"validators":[]}]}]}`))
		default:
			http.NotFound(w, r)
		}
	})

	config, err := client.GetProjectWorkflowConfiguration(context.Background(), "10000", []string{"10001"})
	if err != nil {
		t.Fatalf("GetProjectWorkflowConfiguration() error = %v", err)
	}
	if len(config.Workflows) != 1 || len(config.Workflows[0].Transitions) != 1 {
		t.Fatalf("config = %#v, want one workflow with one transition", config)
	}
	transition := config.Workflows[0].Transitions[0]
	if len(transition.Guards) != 1 {
		t.Fatalf("guards = %#v, want one", transition.Guards)
	}
	if transition.Guards[0].Kind != "user_in_group" || transition.Guards[0].Args["groupName"] != "devs" {
		t.Fatalf("guard = %#v, want user_in_group for devs", transition.Guards[0])
	}
	if config.IssueTypeWorkflowIDs["10001"] != "WF" {
		t.Fatalf("issue type mapping = %#v, want 10001 -> WF", config.IssueTypeWorkflowIDs)
	}
}

func TestDataCenterGetProjectScreenConfigurationUsesCompanion(t *testing.T) {
	t.Parallel()

	client := newCompanionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/windshift-import/1.0/capabilities":
			_, _ = w.Write([]byte(`{"pluginVersion":"1.0.0","capabilities":["workflows","screens"]}`))
		case "/rest/windshift-import/1.0/project/WSCL/screens":
			_, _ = w.Write([]byte(`{
				"issueTypeScreens":{"default":{"createScreenId":"10002","editScreenId":"10003","viewScreenId":"10003"}},
				"screens":[
					{"id":"10002","name":"Create Screen","description":"","tabCount":1,
					 "fields":[{"id":"summary","name":"Summary"},{"id":"customfield_10104","name":"Story Points"}]},
					{"id":"10003","name":"Edit Screen","description":"","tabCount":1,"fields":[{"id":"summary","name":"Summary"}]}
				]}`))
		default:
			http.NotFound(w, r)
		}
	})

	config, err := client.GetProjectScreenConfiguration(context.Background(), "10000", "WSCL", []string{"10001"})
	if err != nil {
		t.Fatalf("GetProjectScreenConfiguration() error = %v", err)
	}
	screens := config.IssueTypeScreens["default"]
	if screens.CreateScreenID != "10002" || screens.EditScreenID != "10003" || screens.ViewScreenID != "10003" {
		t.Fatalf("default screens = %#v, want create 10002 edit/view 10003", screens)
	}
	if len(config.Screens) != 2 {
		t.Fatalf("screens = %d, want 2", len(config.Screens))
	}
	fields := config.Screens[0].Fields
	if len(fields) != 2 || fields[1].ID != "customfield_10104" || fields[1].Name != "Story Points" {
		t.Fatalf("screen fields = %#v, want summary + customfield_10104", fields)
	}
}

func TestDataCenterGetProjectScreenConfigurationFallsBackWithoutCompanion(t *testing.T) {
	t.Parallel()

	client := newCompanionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	_, err := client.GetProjectScreenConfiguration(context.Background(), "10000", "WSCL", []string{"10001"})
	if err == nil {
		t.Fatal("expected ErrScreenConfigurationNotAvailable without the companion")
	}
}
