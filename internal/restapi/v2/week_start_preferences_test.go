//go:build test

package v2

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/models"
	"windshift/internal/services"
)

type weekStartPreferencesFixture struct{ last services.UserPreferencesPatch }

func (f *weekStartPreferencesFixture) GetSnapshot(int) (services.UserPreferencesSnapshot, error) {
	return services.UserPreferencesSnapshot{WeekStart: "saturday"}, nil
}

func (f *weekStartPreferencesFixture) UpdateSnapshot(_ int, patch services.UserPreferencesPatch) (services.UserPreferencesSnapshot, error) {
	f.last = patch
	if patch.WeekStartSet && patch.WeekStart == "invalid" {
		return services.UserPreferencesSnapshot{}, services.ErrInvalidWeekStart
	}
	return services.UserPreferencesSnapshot{WeekStart: patch.WeekStart}, nil
}

func TestWeekStartPreferencePatchContract(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		set              bool
		status           int
	}{
		{"omitted", `{}`, "", false, 0},
		{"reset", `{"week_start":null}`, "auto", true, 0},
		{"explicit", `{"week_start":"saturday"}`, "saturday", true, 0},
		{"invalid", `{"week_start":"invalid"}`, "invalid", true, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &weekStartPreferencesFixture{}
			var input preferencesPatchRequest
			if err := json.Unmarshal([]byte(tc.body), &input); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPatch, "/api/v2/users/me/preferences", nil)
			req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 7}))
			result, err := updatePreferences(fixture)(req, input)
			if tc.status == 0 {
				if err != nil || result.WeekStart != tc.want {
					t.Fatalf("response = %+v, err = %v", result, err)
				}
			} else {
				apiErr, ok := err.(*Error)
				if !ok || apiErr.Status != tc.status || apiErr.Code != "invalid_request" {
					t.Fatalf("err = %+v", err)
				}
			}
			if fixture.last.WeekStartSet != tc.set || fixture.last.WeekStart != tc.want {
				t.Fatalf("patch = %+v", fixture.last)
			}
		})
	}
}

func TestWeekStartPreferenceResponse(t *testing.T) {
	fixture := &weekStartPreferencesFixture{}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/users/me/preferences", nil)
	req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 7}))
	result, err := getPreferences(fixture)(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["week_start"] != "saturday" {
		t.Fatalf("response = %s", data)
	}
}

func TestWeekStartPreferenceRequiresAuthentication(t *testing.T) {
	fixture := &weekStartPreferencesFixture{}
	req := httptest.NewRequest(http.MethodPatch, "/api/v2/users/me/preferences", nil)
	_, err := updatePreferences(fixture)(req, preferencesPatchRequest{})
	apiErr, ok := err.(*Error)
	if !ok || apiErr.Status != http.StatusUnauthorized || apiErr.Code != "authentication_required" || fixture.last.WeekStartSet {
		t.Fatalf("denial = %+v, patch = %+v", err, fixture.last)
	}
}
