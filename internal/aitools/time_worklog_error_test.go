//go:build test

package aitools

import (
	"errors"
	"strings"
	"testing"

	"windshift/internal/services"
	"windshift/internal/testutils"
)

// TestWorklogServiceErrorKeepsStorageFailuresAsGoErrors guards the log_time
// contract: known input errors are tool payloads, but an unexpected storage
// failure must stay a Go error so MCP marks the call failed instead of
// reporting success with an error field.
func TestWorklogServiceErrorKeepsStorageFailuresAsGoErrors(t *testing.T) {
	payload, err := worklogServiceError(services.ErrWorklogInvalidInput)
	if err != nil {
		t.Fatalf("input error returned a Go error: %v", err)
	}
	if payload == nil || payload["error"] == "" {
		t.Fatalf("input error payload = %v, want an error message", payload)
	}

	storage := errors.New("disk full")
	payload, err = worklogServiceError(storage)
	if !errors.Is(err, storage) {
		t.Fatalf("storage failure error = %v, want %v", err, storage)
	}
	if payload != nil {
		t.Fatalf("storage failure payload = %v, want nil", payload)
	}
}

// TestTimeWorklogServiceSanitizesDescriptionAndWarns proves log_time's shared
// worklog service applies the description policy and reports it, which the tool
// now forwards as a warnings field.
func TestTimeWorklogServiceSanitizesDescriptionAndWarns(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	db := tdb.GetDatabase()

	userID := testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, password_hash, is_active, created_at, updated_at)
		VALUES ('worklog-warnings@example.com', 'worklog-warnings', 'Work', 'Log', 'hash', true, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`)
	customerID := testutils.InsertID(t, db, `
		INSERT INTO customer_organisations(name) VALUES ('Warnings customer')
	`)
	projectID := testutils.InsertID(t, db, `
		INSERT INTO time_projects(name, status, customer_id) VALUES ('Warnings project', 'Active', ?)
	`, customerID)

	result, err := services.NewTimeWorklogService(db).Create(userID, services.WorklogMutationInput{
		ProjectID:       projectID,
		Description:     "<script>alert(1)</script>investigate the failure",
		Date:            "2026-01-15",
		DurationMinutes: 30,
		Timezone:        "UTC",
	})
	if err != nil {
		t.Fatalf("create worklog: %v", err)
	}
	if len(result.Warnings) == 0 {
		t.Fatal("sanitized worklog returned no warnings")
	}
	if strings.Contains(result.Worklog.Description, "<script>") {
		t.Fatalf("stored description %q was not sanitized", result.Worklog.Description)
	}
}
