//go:build test

package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/logger"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestBoardGovernanceSecuritySettingsPreserveOmittedPauseAndUpdateCache(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	settings := repository.NewSystemSettingRepository(db)
	if err := settings.Upsert("public_boards_enabled", "false", "boolean", "Boards", "security"); err != nil {
		t.Fatal(err)
	}
	handler := NewSecuritySettingsHandler(settings, logger.NewAuditor(db), false)
	if handler.PublicBoardsEnabled() {
		t.Fatal("cached pause was not loaded")
	}
	for _, scenario := range []struct {
		name, input string
		want        bool
	}{
		{"older client omits flag", `{"api_key_creation_policy":"all_users"}`, false},
		{"administrator resumes publications", `{"api_key_creation_policy":"all_users","public_boards_enabled":true}`, true},
		{"administrator pauses publications", `{"api_key_creation_policy":"all_users","public_boards_enabled":false}`, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.UpdateSecuritySettings(response, httptest.NewRequest(http.MethodPut, "/api/admin/security-settings", bytes.NewBufferString(scenario.input)))
			if response.Code != http.StatusOK {
				t.Fatalf("settings update=%d %s", response.Code, response.Body.String())
			}
			var saved SecuritySettings
			if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil {
				t.Fatal(err)
			}
			if saved.PublicBoardsEnabled != scenario.want || handler.PublicBoardsEnabled() != scenario.want {
				t.Fatalf("settings/cached flag=%v/%v want %v", saved.PublicBoardsEnabled, handler.PublicBoardsEnabled(), scenario.want)
			}
			value, _, err := settings.GetValue("public_boards_enabled")
			if err != nil || value != boolToString(scenario.want) {
				t.Fatalf("persisted flag=%q, %v", value, err)
			}
		})
	}
}

type pausedBoardAvailability struct{}

func (pausedBoardAvailability) PublicBoardsEnabled() bool { return false }

func TestBoardGovernancePauseDeniesEveryPublicContentSurface(t *testing.T) {
	fixture := newPublicBoardContractFixture(t)
	fixture.handler.SetAvailability(pausedBoardAvailability{})
	for _, handler := range []func(http.ResponseWriter, *http.Request){fixture.handler.GetPublicBoard, fixture.handler.GetPublicBoardItem, fixture.handler.DownloadAttachment} {
		request := httptest.NewRequest(http.MethodGet, "/api/public/board/large-board", nil)
		request.SetPathValue("slug", "large-board")
		request.SetPathValue("key", "PBIG-501")
		request.SetPathValue("id", "1")
		response := httptest.NewRecorder()
		handler(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("paused surface=%d %s", response.Code, response.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["error"] != "board not found" || body["code"] != "NOT_FOUND" {
			t.Fatalf("masked denial=%v", body)
		}
	}
}
