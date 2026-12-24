//go:build test

package tests

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/sla"
)

func TestSLANotificationAuditScheduledDeadlinesReachInbox(t *testing.T) {
	// Disable the background loop; run the real scheduler at the persisted due times.
	t.Setenv("WINDSHIFT_E2E_TEST_HOOKS", "1")
	ts, workspace, _, _, creator := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventSLAWarning, IsEnabled: true, NotifyAssignee: true, NotifyCreator: true},
		models.NotificationEventRule{EventType: models.EventSLABreached, IsEnabled: true, NotifyAssignee: true, NotifyCreator: true},
	)
	assigneeID, assignee := newApprovalInboxMember(t, ts, workspace, "sla_assignee")
	_, observer := newApprovalInboxMember(t, ts, workspace, "sla_observer")
	metricID := seedSLAMetricOnCreate(t, ts, workspace)
	res := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/workspaces/%d/sla/warning-thresholds", workspace), map[string]any{"percent": 50, "label": "Halfway"})
	AssertStatusCode(t, res, http.StatusCreated)
	res.Body.Close()
	res = MakeAuthRequestWithToken(t, ts, creator, http.MethodPost, "/v2/items", map[string]any{
		"workspace_id": workspace, "title": "SLA deadline inbox", "assignee_id": assigneeID,
	})
	AssertStatusCode(t, res, http.StatusCreated)
	var item models.Item
	DecodeJSON(t, res, &item)
	res.Body.Close()

	db := ts.DB()
	due := func(kind string) time.Time {
		t.Helper()
		var at time.Time
		if err := db.QueryRow(`SELECT j.due_at FROM sla_jobs j JOIN item_sla_cycles c ON c.id = j.cycle_id
			WHERE j.kind = ? AND c.item_id = ? AND c.metric_id = ? ORDER BY j.due_at LIMIT 1`, kind, item.ID, metricID).Scan(&at); err != nil {
			t.Fatalf("scheduled %s job: %v", kind, err)
		}
		return at
	}
	warningAt, breachAt := due(models.SLAJobWarning), due(models.SLAJobBreach)
	if !warningAt.Before(breachAt) {
		t.Fatalf("warning due %s must precede breach due %s", warningAt, breachAt)
	}
	clock := sla.NewTestClock(warningAt.Add(-time.Second))
	engine := sla.NewEngine(db)
	engine.SetClock(clock)
	engine.SetSideEffectEmitter(services.NewSLASideEffectEmitter())
	loop := sla.NewLoop(repository.NewSLARepository(db), engine, clock, nil, sla.LoopConfig{})
	engine.SetJobOwner(loop.Owner())
	check := func(want map[string]int) {
		t.Helper()
		for _, recipient := range []struct{ name, session string }{{"creator", creator}, {"assignee", assignee}, {"observer", observer}} {
			got := make(map[string]int)
			for _, row := range auditInbox(t, ts, recipient.session) {
				if row.ItemID != nil && *row.ItemID == item.ID && (row.SourceType == models.EventSLAWarning || row.SourceType == models.EventSLABreached) {
					got[row.SourceType]++
				}
			}
			expect := want
			if recipient.name == "observer" {
				expect = nil
			}
			if !maps.Equal(got, expect) {
				t.Errorf("%s inbox at %s = %v, want %v", recipient.name, clock.Now(), got, expect)
			}
		}
	}
	run := func(at time.Time) {
		t.Helper()
		clock.Set(at)
		if err := loop.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	run(clock.Now())
	check(nil)
	run(warningAt)
	check(map[string]int{models.EventSLAWarning: 1})
	run(breachAt)
	run(breachAt) // A repeated scheduler pass must not duplicate delivery.
	check(map[string]int{models.EventSLAWarning: 1, models.EventSLABreached: 1})
}

// TestSLATestClockAdvancesEvaluationInstant proves the server test-clock seam:
// with the due-work loop disabled, advancing the clock past the goal flips the
// derived breach state on a read, so browser display never depends on
// background work.
func TestSLATestClockAdvancesEvaluationInstant(t *testing.T) {
	t.Setenv("WINDSHIFT_E2E_TEST_HOOKS", "1")
	server, _ := StartIsolatedTestServer(t, GetDBType())
	_ = CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "SLA Clock Workspace", shortKey("SCW"))

	calResp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%d/sla/calendars", workspaceID), map[string]any{"name": "Clock hours", "timezone": "UTC"})
	AssertStatusCode(t, calResp, http.StatusCreated)
	var calendar models.WorkingCalendar
	DecodeJSON(t, calResp, &calendar)
	_ = calResp.Body.Close()

	metricPayload := map[string]any{
		"name":           "Clock response",
		"display_format": "time",
		"is_active":      true,
		"conditions": []map[string]any{{
			"phase": "start", "position": 0, "condition_type": "created",
			"config": map[string]any{},
		}},
		"goals": []map[string]any{{
			"position": 0, "ql_query": "1 = 1", "import_status": "native",
			"targets": []map[string]any{{
				"position": 0, "target_ms": 3_600_000, "calendar_id": calendar.ID,
			}},
		}},
	}
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%d/sla/metrics", workspaceID), metricPayload)
	AssertStatusCode(t, resp, http.StatusCreated)
	_ = resp.Body.Close()

	itemID := CreateTestItem(t, server, workspaceID, "Clock item")

	readState := func() models.DerivedSLACycle {
		t.Helper()
		stateResp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/items/%d/sla", itemID), nil)
		AssertStatusCode(t, stateResp, http.StatusOK)
		var states []models.ItemSLA
		DecodeJSON(t, stateResp, &states)
		_ = stateResp.Body.Close()
		if len(states) != 1 || states[0].Ongoing == nil {
			t.Fatalf("item SLA states = %#v", states)
		}
		return *states[0].Ongoing
	}

	if readState().Breached {
		t.Fatal("cycle reported breached before the clock advanced")
	}

	clockResp := MakeAuthRequest(t, server, http.MethodPost, "/test/sla/clock", map[string]any{"advance_ms": int64((2 * time.Hour) / time.Millisecond)})
	AssertStatusCode(t, clockResp, http.StatusOK)
	var clockState map[string]string
	DecodeJSON(t, clockResp, &clockState)
	_ = clockResp.Body.Close()
	if clockState["now"] == "" {
		t.Fatalf("clock response = %#v", clockState)
	}

	if !readState().Breached {
		t.Fatal("cycle not reported breached after advancing past the goal")
	}
}
