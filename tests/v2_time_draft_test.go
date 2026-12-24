package tests

import (
	"fmt"
	"net/http"
	"testing"
)

type draftResponse struct {
	ID              int    `json:"id"`
	ProjectID       *int   `json:"project_id"`
	ItemID          *int   `json:"item_id"`
	Description     string `json:"description"`
	Date            *int64 `json:"date"`
	DurationMinutes *int   `json:"duration_minutes"`
	Version         int    `json:"version"`
}

func startProjectlessTimer(t *testing.T, s *TestServer, workspaceID int) int {
	t.Helper()
	resp := MakeAuthRequest(t, s, http.MethodPost, "/time/timers", map[string]any{
		"workspace_id": workspaceID,
		"description":  "projectless work",
	})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var timer struct {
		ID int `json:"id"`
	}
	DecodeJSON(t, resp, &timer)
	return timer.ID
}

func stopTimerForDraft(t *testing.T, s *TestServer, timerID int) int {
	t.Helper()
	resp := MakeAuthRequest(t, s, http.MethodPost, "/time/timers/active/stop", map[string]any{"timer_id": timerID})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var stopped struct {
		Booked    bool `json:"booked"`
		DraftID   *int `json:"draft_id"`
		WorklogID *int `json:"worklog_id"`
	}
	DecodeJSON(t, resp, &stopped)
	if stopped.Booked || stopped.DraftID == nil {
		t.Fatalf("incomplete stop = %+v, want a draft", stopped)
	}
	return *stopped.DraftID
}

func TestV2TimerDraftLifecycle(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	workspaceID, _ := CreateTestWorkspace(t, s, "Draft lifecycle", "DLW")
	projectID := createTimeProjectFixture(t, s, "Draft lifecycle project")

	draftID := stopTimerForDraft(t, s, startProjectlessTimer(t, s, workspaceID))

	// The draft is projectless and readable by its owner.
	getResp := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil)
	defer getResp.Body.Close()
	AssertStatusCode(t, getResp, http.StatusOK)
	var draft draftResponse
	DecodeJSON(t, getResp, &draft)
	if draft.ProjectID != nil {
		t.Fatalf("draft project_id = %v, want null", *draft.ProjectID)
	}
	if draft.Version == 0 {
		t.Fatal("draft version was not returned")
	}

	// Complete the booking information.
	patchResp := MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/time/worklog-drafts/%d", draftID), map[string]any{
		"version": draft.Version, "project_id": projectID, "description": "projectless work",
		"date": "2026-07-14", "duration": "1h",
	})
	defer patchResp.Body.Close()
	AssertStatusCode(t, patchResp, http.StatusOK)
	var patched draftResponse
	DecodeJSON(t, patchResp, &patched)
	if patched.ProjectID == nil || *patched.ProjectID != projectID {
		t.Fatalf("patched draft project_id = %v, want %d", patched.ProjectID, projectID)
	}
	if patched.Version <= draft.Version {
		t.Fatalf("patched version = %d, want > %d", patched.Version, draft.Version)
	}

	// Book it.
	bookResp := MakeAuthRequest(t, s, http.MethodPost, fmt.Sprintf("/time/worklog-drafts/%d/book", draftID), map[string]any{
		"version": patched.Version, "project_id": projectID, "description": "projectless work",
		"date": "2026-07-14", "duration": "1h", "idempotency_key": "draft-book-lifecycle",
	})
	defer bookResp.Body.Close()
	AssertStatusCode(t, bookResp, http.StatusOK)
	var worklog struct {
		ID        int `json:"id"`
		ProjectID int `json:"project_id"`
	}
	DecodeJSON(t, bookResp, &worklog)
	if worklog.ID == 0 || worklog.ProjectID != projectID {
		t.Fatalf("booked worklog = %+v, want project %d", worklog, projectID)
	}

	// The draft is consumed.
	goneResp := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil)
	defer goneResp.Body.Close()
	AssertStatusCode(t, goneResp, http.StatusNotFound)
}

func TestV2DraftPatchPreservesOmittedFields(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	workspaceID, _ := CreateTestWorkspace(t, s, "Draft patch", "DPW")

	timerID := startProjectlessTimer(t, s, workspaceID)
	// Stop immediately: a timer stopped within its starting second persists
	// start_time == end_time and 0 minutes, which the merge patch must preserve.
	draftID := stopTimerForDraft(t, s, timerID)

	getResp := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil)
	defer getResp.Body.Close()
	AssertStatusCode(t, getResp, http.StatusOK)
	var draft draftResponse
	DecodeJSON(t, getResp, &draft)
	if draft.Date == nil || draft.DurationMinutes == nil {
		t.Fatalf("draft is missing its stored interval: %+v", draft)
	}

	// A description-only merge patch must keep the omitted date and duration.
	patchResp := MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/time/worklog-drafts/%d", draftID), map[string]any{
		"version": draft.Version, "description": "updated only",
	})
	defer patchResp.Body.Close()
	AssertStatusCode(t, patchResp, http.StatusOK)
	var patched draftResponse
	DecodeJSON(t, patchResp, &patched)
	if patched.Description != "updated only" {
		t.Fatalf("description = %q, want 'updated only'", patched.Description)
	}
	if patched.Date == nil || *patched.Date != *draft.Date {
		t.Fatalf("omitted date changed: got %v want %v", patched.Date, draft.Date)
	}
	if patched.DurationMinutes == nil || *patched.DurationMinutes != *draft.DurationMinutes {
		t.Fatalf("omitted duration changed: got %v want %v", patched.DurationMinutes, draft.DurationMinutes)
	}
}

func TestV2DraftOwnershipHidesOtherUsersDrafts(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	workspaceID, _ := CreateTestWorkspace(t, s, "Draft ownership", "DOW")

	draftID := stopTimerForDraft(t, s, startProjectlessTimer(t, s, workspaceID))

	_, username, password := CreateTestUserWithCredentials(t, s, "draft-other", "draft-other@example.com")
	otherCookie := CreateBearerTokenForUser(t, s, username, password)

	worklogPolicyRequest(t, s, otherCookie, "GET", fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil, http.StatusNotFound, nil)
	worklogPolicyRequest(t, s, otherCookie, "PATCH", fmt.Sprintf("/time/worklog-drafts/%d", draftID), map[string]any{
		"version": 1, "description": "hijack", "date": "2026-07-14", "duration": "1h",
	}, http.StatusNotFound, nil)
	worklogPolicyRequest(t, s, otherCookie, "DELETE", fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil, http.StatusNotFound, nil)
	worklogPolicyRequest(t, s, otherCookie, "POST", fmt.Sprintf("/time/worklog-drafts/%d/book", draftID), map[string]any{
		"version": 1, "project_id": 1, "description": "hijack", "date": "2026-07-14", "duration": "1h",
	}, http.StatusNotFound, nil)

	// The owner's draft is untouched.
	getResp := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/time/worklog-drafts/%d", draftID), nil)
	defer getResp.Body.Close()
	AssertStatusCode(t, getResp, http.StatusOK)
}
