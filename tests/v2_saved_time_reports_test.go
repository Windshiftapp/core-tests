package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type savedTimeReportResponse struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	Mode              string `json:"mode"`
	CustomerID        *int   `json:"customer_id"`
	CustomerName      string `json:"customer_name"`
	ProjectID         *int   `json:"project_id"`
	ProjectName       string `json:"project_name"`
	DateFrom          string `json:"date_from"`
	DateTo            string `json:"date_to"`
	DescriptionFilter string `json:"description_filter"`
	CreatedAt         int64  `json:"created_at"`
}

func savedTimeReportPayload(name string) map[string]any {
	return map[string]any{
		"name":               name,
		"mode":               "personal",
		"customer_id":        3,
		"customer_name":      "Acme",
		"project_id":         9,
		"project_name":       "Website",
		"date_from":          "2026-02-01",
		"date_to":            "2026-02-28",
		"description_filter": "review",
	}
}

func TestV2SavedTimeReportsArePrivateAndValidated(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)

	empty := MakeAuthRequest(t, server, http.MethodGet, "/v2/time/reports", nil)
	defer empty.Body.Close()
	AssertStatusCode(t, empty, http.StatusOK)
	var initial []savedTimeReportResponse
	DecodeJSON(t, empty, &initial)
	if len(initial) != 0 {
		t.Fatalf("initial saved reports = %+v, want none", initial)
	}

	unicodeName := strings.Repeat("报", 41)
	payload := savedTimeReportPayload(unicodeName)
	payload["description_filter"] = "QA "
	created := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/reports", payload)
	defer created.Body.Close()
	AssertStatusCode(t, created, http.StatusCreated)
	var report savedTimeReportResponse
	DecodeJSON(t, created, &report)
	if report.ID == 0 || report.Name != unicodeName || report.Mode != "personal" {
		t.Fatalf("created saved report = %+v", report)
	}
	if report.DescriptionFilter != "QA " {
		t.Fatalf("description filter = %q, want the saved value unchanged", report.DescriptionFilter)
	}
	if report.CustomerName != "Acme" || report.ProjectName != "Website" {
		t.Fatalf("saved report labels = %+v, want snapshots", report)
	}
	if report.CreatedAt == 0 {
		t.Fatal("saved report created_at was not returned")
	}

	listed := MakeAuthRequest(t, server, http.MethodGet, "/v2/time/reports", nil)
	defer listed.Body.Close()
	AssertStatusCode(t, listed, http.StatusOK)
	var reports []savedTimeReportResponse
	DecodeJSON(t, listed, &reports)
	if len(reports) != 1 || reports[0].ID != report.ID {
		t.Fatalf("saved reports = %+v, want report %d", reports, report.ID)
	}

	invalidMode := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/reports", map[string]any{
		"name": "Bad mode", "mode": "team", "date_from": "2026-02-01", "date_to": "2026-02-28",
	})
	defer invalidMode.Body.Close()
	AssertStatusCode(t, invalidMode, http.StatusBadRequest)

	invalidDates := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/reports", map[string]any{
		"name": "Bad dates", "mode": "personal", "date_from": "2026-03-01", "date_to": "2026-02-01",
	})
	defer invalidDates.Body.Close()
	AssertStatusCode(t, invalidDates, http.StatusBadRequest)

	tooLong := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/reports", map[string]any{
		"name": "Unrunnable range", "mode": "personal", "date_from": "2026-01-01", "date_to": "2027-12-31",
	})
	defer tooLong.Body.Close()
	AssertStatusCode(t, tooLong, http.StatusBadRequest)

	missingProject := MakeAuthRequest(t, server, http.MethodPost, "/v2/time/reports", map[string]any{
		"name": "Bad project", "mode": "project", "date_from": "2026-02-01", "date_to": "2026-02-28",
	})
	defer missingProject.Body.Close()
	AssertStatusCode(t, missingProject, http.StatusBadRequest)

	_, username, password := CreateTestUserWithCredentials(t, server, "saved-report-user", "saved-report-user@example.com")
	otherCookie := CreateBearerTokenForUser(t, server, username, password)

	otherList := MakeAuthRequestWithToken(t, server, otherCookie, http.MethodGet, "/v2/time/reports", nil)
	defer otherList.Body.Close()
	AssertStatusCode(t, otherList, http.StatusOK)
	var otherReports []savedTimeReportResponse
	DecodeJSON(t, otherList, &otherReports)
	if len(otherReports) != 0 {
		t.Fatalf("other user's saved reports = %+v, want none", otherReports)
	}

	otherDelete := MakeAuthRequestWithToken(t, server, otherCookie, http.MethodDelete,
		fmt.Sprintf("/v2/time/reports/%d", report.ID), nil)
	defer otherDelete.Body.Close()
	AssertStatusCode(t, otherDelete, http.StatusNotFound)

	stillListed := MakeAuthRequest(t, server, http.MethodGet, "/v2/time/reports", nil)
	defer stillListed.Body.Close()
	AssertStatusCode(t, stillListed, http.StatusOK)
	var afterDeniedDelete []savedTimeReportResponse
	DecodeJSON(t, stillListed, &afterDeniedDelete)
	if len(afterDeniedDelete) != 1 || afterDeniedDelete[0].ID != report.ID {
		t.Fatalf("saved reports after denied delete = %+v", afterDeniedDelete)
	}

	deleted := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/v2/time/reports/%d", report.ID), nil)
	defer deleted.Body.Close()
	AssertStatusCode(t, deleted, http.StatusNoContent)

	finalList := MakeAuthRequest(t, server, http.MethodGet, "/v2/time/reports", nil)
	defer finalList.Body.Close()
	AssertStatusCode(t, finalList, http.StatusOK)
	var final []savedTimeReportResponse
	DecodeJSON(t, finalList, &final)
	if len(final) != 0 {
		t.Fatalf("saved reports after delete = %+v, want none", final)
	}
}
