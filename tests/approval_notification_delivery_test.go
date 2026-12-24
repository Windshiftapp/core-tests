package tests

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"windshift/internal/models"
)

func newInboxApprovalFixture(t *testing.T, ts *TestServer, workspaceID int, steps []models.ApprovalStep, observerIDs ...int) (reviewID, exitID int) {
	t.Helper()
	create := func(path string, input any) int {
		t.Helper()
		res := MakeAuthRequest(t, ts, http.MethodPost, path, input)
		defer res.Body.Close()
		if res.StatusCode != http.StatusCreated {
			AssertStatusCode(t, res, http.StatusCreated)
			t.FailNow()
		}
		var row struct{ ID int }
		DecodeJSON(t, res, &row)
		if row.ID == 0 {
			t.Fatalf("%s did not return an ID", path)
		}
		return row.ID
	}

	statuses := lookupDefaultStatuses(t, ts, workspaceID)
	reviewID = statuses.InProgress
	categories := MakeAuthRequest(t, ts, http.MethodGet, "/v2/status-categories", nil)
	AssertStatusCode(t, categories, http.StatusOK)
	var categoryList struct {
		Data []struct{ ID int } `json:"data"`
	}
	DecodeJSON(t, categories, &categoryList)
	categories.Body.Close()
	if len(categoryList.Data) == 0 {
		t.Fatal("no status categories")
	}
	exitID = create("/v2/statuses", map[string]any{"name": "Returned for revision", "category_id": categoryList.Data[0].ID})
	workflow := create("/v2/workflows", map[string]string{"name": "Inbox approval workflow"})
	transitions := MakeAuthRequest(t, ts, http.MethodPut, fmt.Sprintf("/v2/workflows/%d/transitions", workflow), map[string]any{"transitions": []map[string]any{
		{"from_status_id": nil, "to_status_id": statuses.Open},
		{"from_status_id": statuses.Open, "to_status_id": reviewID},
		{"from_status_id": reviewID, "to_status_id": statuses.Done},
		{"from_status_id": reviewID, "to_status_id": statuses.Open},
		{"from_status_id": reviewID, "to_status_id": exitID},
	}})
	defer transitions.Body.Close()
	AssertStatusCode(t, transitions, http.StatusOK)
	var routes struct {
		Data []struct {
			ID int
			To struct{ ID int }
		} `json:"data"`
	}
	DecodeJSON(t, transitions, &routes)
	var approve, deny int
	for _, route := range routes.Data {
		switch route.To.ID {
		case statuses.Done:
			approve = route.ID
		case statuses.Open:
			deny = route.ID
		}
	}
	if approve == 0 || deny == 0 {
		t.Fatalf("missing approval transition IDs: %+v", routes)
	}
	approvalSet := create("/v2/approval-sets", models.ApprovalSet{Name: "Inbox approvals", WorkflowID: workflow,
		SetStatuses: []models.ApprovalSetStatus{{StatusID: reviewID, ApproveTransitionID: approve, DenyTransitionID: deny, StepMode: "sequential", Steps: steps}},
	})
	config := create("/configuration-sets", map[string]any{"name": "Approval inbox configuration", "workflow_id": workflow,
		"approval_set_id": approvalSet, "workspace_ids": []int{workspaceID}})
	bindApprovalInbox(t, ts, config, observerIDs...)
	return reviewID, exitID
}

func bindApprovalInbox(t *testing.T, ts *TestServer, config int, observerIDs ...int) {
	t.Helper()
	scheme := models.NotificationSetting{Name: "Approval inbox rules", IsActive: true, CreatedBy: lookupAdminUser(t, ts).ID}
	recipients, err := json.Marshal(observerIDs)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{models.EventApprovalRequested, models.EventApprovalStepStarted, models.EventApprovalDecided, models.EventApprovalCompleted, models.EventApprovalCancelled, models.EventApprovalEscalated, models.EventStatusChanged} {
		scheme.EventRules = append(scheme.EventRules, models.NotificationEventRule{EventType: event, IsEnabled: true,
			CustomRecipients: string(recipients)})
	}
	created := MakeAuthRequest(t, ts, http.MethodPost, "/notification-settings", scheme)
	defer created.Body.Close()
	AssertStatusCode(t, created, http.StatusCreated)
	var row struct{ ID int }
	DecodeJSON(t, created, &row)
	bind := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/configuration-sets/%d/notification-settings", config),
		map[string]int{"notification_setting_id": row.ID})
	defer bind.Body.Close()
	AssertStatusCode(t, bind, http.StatusCreated)
}

func approvalInboxSources(t *testing.T, ts *TestServer, session string, itemID int) map[string]int {
	t.Helper()
	found := make(map[string]int)
	for _, row := range auditInbox(t, ts, session) {
		if row.ItemID != nil && *row.ItemID == itemID && strings.HasPrefix(row.SourceType, "approval.") {
			found[row.SourceType]++
		}
	}
	return found
}

func newApprovalInboxMember(t *testing.T, ts *TestServer, workspace int, name string) (int, string) {
	t.Helper()
	id, username, password := CreateTestUserWithCredentials(t, ts, name, name+"@example.test")
	AssignWorkspaceRole(t, ts, id, workspace, "Editor")
	return id, CreateBearerTokenForUser(t, ts, username, password)
}

func TestApprovalInboxPortalVoteNotifiesInternalRequester(t *testing.T) {
	for _, sequential := range []bool{false, true} {
		t.Run(fmt.Sprintf("next_step=%t", sequential), func(t *testing.T) {
			ts, _ := StartIsolatedTestServer(t, GetDBType())
			CreateBearerToken(t, ts)
			workspace, _ := CreateTestWorkspace(t, ts, "Portal vote inbox", shortKey("PVI"))
			slug, channel := SetupPortalChannel(t, ts, workspace)
			_, customer := CreatePortalCustomerWithSession(t, ts, channel, "Portal voter", "portal-voter@example.test")
			observerID, observer := newApprovalInboxMember(t, ts, workspace, "vote_observer")
			requesterID := lookupAdminUser(t, ts).ID
			steps := []models.ApprovalStep{{Name: "Customer vote", QuorumMode: "any", ApproverSource: "creator", OnLeaveStrategy: "keep"}}
			if sequential {
				steps = append(steps, models.ApprovalStep{DisplayOrder: 1, Name: "Requester vote", QuorumMode: "any",
					ApproverSource: "user", ApproverUserID: &requesterID, AllowSelfApproval: true, OnLeaveStrategy: "keep"})
			}
			review, _ := newInboxApprovalFixture(t, ts, workspace, steps, requesterID, observerID)
			item := SubmitPortalRequest(t, ts, slug, customer, "Portal vote item")
			transition := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", item), map[string]int{"to_status_id": review})
			AssertStatusCode(t, transition, http.StatusOK)
			transition.Body.Close()
			checkStatuses := func(session string, want int) {
				t.Helper()
				var count int
				for _, row := range auditInbox(t, ts, session) {
					if row.ItemID != nil && *row.ItemID == item && row.SourceType == models.EventStatusChanged {
						count++
					}
				}
				if count != want {
					t.Errorf("status notices = %d, want %d", count, want)
				}
			}
			checkStatuses(ts.SessionCookie, 0)
			checkStatuses(observer, 1)
			timeline := MakeAuthRequest(t, ts, http.MethodGet, fmt.Sprintf("/v2/items/%d/approvals", item), nil)
			AssertStatusCode(t, timeline, http.StatusOK)
			var history struct {
				Data []models.ApprovalRequest `json:"data"`
			}
			DecodeJSON(t, timeline, &history)
			timeline.Body.Close()
			if len(history.Data) != 1 {
				t.Fatalf("approval timeline: %+v", history)
			}
			vote := MakePortalRequest(t, ts, customer, http.MethodPost, fmt.Sprintf("/portal/%s/approvals/%d/decide", slug, history.Data[0].ID),
				map[string]string{"decision": "approve"})
			defer vote.Body.Close()
			AssertStatusCode(t, vote, http.StatusOK)

			requesterWant := map[string]int{models.EventApprovalDecided: 1}
			observerWant := map[string]int{models.EventApprovalRequested: 1, models.EventApprovalStepStarted: 1, models.EventApprovalDecided: 1}
			if sequential {
				requesterWant[models.NotificationSourceApprovalStep] = 1
				observerWant[models.EventApprovalStepStarted] = 2
			} else {
				requesterWant[models.EventApprovalCompleted] = 1
				observerWant[models.EventApprovalCompleted] = 1
			}
			if got := approvalInboxSources(t, ts, ts.SessionCookie, item); !maps.Equal(got, requesterWant) {
				t.Errorf("requester inbox = %v, want %v", got, requesterWant)
			}
			if got := approvalInboxSources(t, ts, observer, item); !maps.Equal(got, observerWant) {
				t.Errorf("observer inbox = %v, want %v", got, observerWant)
			}
			requesterStatuses, observerStatuses := 1, 2
			if sequential {
				requesterStatuses, observerStatuses = 0, 1
			}
			checkStatuses(ts.SessionCookie, requesterStatuses)
			checkStatuses(observer, observerStatuses)
		})
	}
}

func TestApprovalInboxLegacyAndMCPTransitions(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	workspace, _ := CreateTestWorkspace(t, ts, "Approval transition inbox", shortKey("ATI"))
	approverID, approver := newApprovalInboxMember(t, ts, workspace, "transition_approver")
	observerID, observer := newApprovalInboxMember(t, ts, workspace, "transition_observer")
	review, exit := newInboxApprovalFixture(t, ts, workspace,
		[]models.ApprovalStep{{Name: "Review step", QuorumMode: "any", ApproverSource: "user", ApproverUserID: &approverID, OnLeaveStrategy: "keep"}}, observerID)
	for _, surface := range []string{"legacy bearer", "MCP"} {
		t.Run(surface, func(t *testing.T) {
			item := CreateTestItem(t, ts, workspace, "Transition through "+surface)
			transition := func(status int) {
				t.Helper()
				body := map[string]int{"to_status_id": status}
				if surface == "MCP" {
					args := map[string]any{"item_id": item, "to_status_id": status}
					callTool(t, dialMCP(t, ts), "transition_item", args, nil)
					return
				}
				res := MakeBearerRequest(t, ts, http.MethodPost, fmt.Sprintf("/rest/api/v1/items/%d/transition", item), body)
				defer res.Body.Close()
				AssertStatusCode(t, res, http.StatusOK)
				if res.Header.Get("Deprecation") != "true" {
					t.Fatal("request did not exercise the legacy bearer transition")
				}
			}
			transition(review)
			if got := approvalInboxSources(t, ts, approver, item); !maps.Equal(got, map[string]int{models.NotificationSourceApprovalStep: 1}) {
				t.Errorf("approver inbox on entry = %v, want one direct step notification", got)
			}
			transition(exit)
			want := map[string]int{models.EventApprovalRequested: 1, models.EventApprovalStepStarted: 1, models.EventApprovalCancelled: 1}
			if got := approvalInboxSources(t, ts, observer, item); !maps.Equal(got, want) {
				t.Fatalf("observer inbox = %v, want %v", got, want)
			}
		})
	}
}

func TestApprovalInboxEscalationReassignment(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	workspace, _ := CreateTestWorkspace(t, ts, "Approval escalation inbox", shortKey("AEI"))
	initialID, initial := newApprovalInboxMember(t, ts, workspace, "escalation_initial")
	replacementID, replacement := newApprovalInboxMember(t, ts, workspace, "escalation_replacement")
	observerID, observer := newApprovalInboxMember(t, ts, workspace, "escalation_observer")
	review, _ := newInboxApprovalFixture(t, ts, workspace, []models.ApprovalStep{{
		Name: "Escalating approval", QuorumMode: "any", ApproverSource: "user", ApproverUserID: &initialID,
		OnLeaveStrategy: "keep", EscalationAction: "reassign", EscalationTargetSource: "user", EscalationTargetUserID: &replacementID,
	}}, observerID)
	item := CreateTestItem(t, ts, workspace, "Reassign approval on escalation")
	res := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", item), map[string]int{"to_status_id": review})
	AssertStatusCode(t, res, http.StatusOK)
	res.Body.Close()
	res = MakeAuthRequest(t, ts, http.MethodGet, fmt.Sprintf("/v2/items/%d/approvals", item), nil)
	AssertStatusCode(t, res, http.StatusOK)
	var history struct {
		Data []models.ApprovalRequest `json:"data"`
	}
	DecodeJSON(t, res, &history)
	res.Body.Close()
	if len(history.Data) != 1 || len(history.Data[0].StepInstances) != 1 {
		t.Fatalf("expected one approval with one step, got %+v", history)
	}
	req := history.Data[0]
	if got := approvalInboxSources(t, ts, replacement, item); len(got) != 0 {
		t.Fatalf("replacement had notices before escalation: %v", got)
	}
	res = MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/approvals/%d/steps/%d/escalations", req.ID, req.StepInstances[0].ID), nil)
	AssertStatusCode(t, res, http.StatusOK)
	res.Body.Close()

	for _, check := range []struct {
		name, session string
		want          map[string]int
	}{
		{"original approver", initial, map[string]int{}}, // Its old step notification is no longer visible.
		{"replacement", replacement, map[string]int{models.NotificationSourceApprovalStep: 1}},
		{"observer", observer, map[string]int{models.EventApprovalRequested: 1, models.EventApprovalStepStarted: 1, models.EventApprovalEscalated: 1}},
	} {
		if got := approvalInboxSources(t, ts, check.session, item); !maps.Equal(got, check.want) {
			t.Errorf("%s inbox = %v, want %v", check.name, got, check.want)
		}
	}
}
