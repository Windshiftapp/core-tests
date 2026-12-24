//go:build test

package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"windshift/internal/middleware"
	"windshift/internal/operatorcontrols"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestOperatorRequestAdmissionSharesCeilingAndKeepsHealthAvailable(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentRequests: 1}})
	if err != nil {
		t.Fatal(err)
	}
	entered, unblock, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(unblock) }) }
	t.Cleanup(release)
	handler := middleware.OperatorAdmission(controls)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/items" {
			close(entered)
			<-unblock
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/items", nil))
	}()
	<-entered
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v2/workspaces", nil))
	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "60" {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "operator_limit_exceeded" || body.Error.Message != "operator limit reached: requests" || body.RequestID == "" {
		t.Fatalf("wrong denial: %s", response.Body.String())
	}
	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusNoContent {
		t.Fatalf("health unavailable: %d", health.Code)
	}
	release()
	<-done
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v2/workspaces", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("permit leaked: %d", response.Code)
	}
}

func TestOperatorRequestRateAllowanceSurvivesNewRuntime(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	policy := operatorcontrols.Policy{Limits: operatorcontrols.Limits{RequestsPerMinute: 1}}
	for index := 0; index < 2; index++ {
		controls, err := operatorcontrols.NewWithClock(policy, repository.NewOperatorUsageRepository(db.Database), func() time.Time { return time.Unix(1800000000, 0) })
		if err != nil {
			t.Fatal(err)
		}
		handler := middleware.OperatorAdmission(controls)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v2/items", nil))
		want := http.StatusNoContent
		if index == 1 {
			want = http.StatusTooManyRequests
		}
		if response.Code != want {
			t.Fatalf("runtime %d: status=%d body=%s", index, response.Code, response.Body.String())
		}
	}
}
