//go:build test

package v2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/models"
)

// TestDBRequestTimeoutAppliesToOrdinaryRoutes proves the configured
// DB_REQUEST_TIMEOUT bounds a non-search route through the real dispatch: the
// handler receives a deadline, its overrunning database work is cancelled, and
// the client gets the stable 504 database_deadline_exceeded contract.
func TestDBRequestTimeoutAppliesToOrdinaryRoutes(t *testing.T) {
	routes := []route{{
		Route: Route{Method: http.MethodGet, Path: "/items", Auth: AuthAuthenticated, Scopes: []string{"items:read"}, ResponseMediaType: "application/json"},
		handler: func(_ http.ResponseWriter, r *http.Request) error {
			if _, ok := r.Context().Deadline(); !ok {
				return errors.New("ordinary route has no DB deadline")
			}
			<-r.Context().Done()
			return r.Context().Err()
		},
	}}
	mux := http.NewServeMux()
	registerMount(mux, restPrefix, routes, Deps{
		Tokens:           fakeTokens{user: &models.User{ID: 1}, token: &models.APIToken{ID: 1}, allow: true, wantScopes: []string{"items:read"}},
		Concurrency:      fakeConcurrency{allow: true},
		CORS:             NewCORS(nil, false, true),
		DBRequestTimeout: 20 * time.Millisecond,
	}, false)

	request := httptest.NewRequest(http.MethodGet, "/rest/api/v2/items", http.NoBody)
	request.Header.Set("Authorization", "Bearer crw_valid")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504: %s", response.Code, response.Body)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "database_deadline_exceeded" {
		t.Fatalf("error code = %q, want database_deadline_exceeded", body.Error.Code)
	}
}

// TestDBRequestTimeoutDeferredRouteStartsOwnBudget proves a multipart route
// receives no deadline at dispatch, that the handler can start the configured
// budget itself after the body is parsed, and that an expired budget still maps
// to the stable 504 contract.
func TestDBRequestTimeoutDeferredRouteStartsOwnBudget(t *testing.T) {
	routes := []route{{
		Route: Route{
			Method:            http.MethodPost,
			Path:              "/items/{item_id}/attachments",
			Auth:              AuthAuthenticated,
			Scopes:            []string{"items:write"},
			RequestMediaType:  "multipart/form-data",
			ResponseMediaType: "application/json",
		},
		handler: func(_ http.ResponseWriter, r *http.Request) error {
			if _, ok := r.Context().Deadline(); ok {
				return errors.New("deferred route started with a database deadline")
			}
			ctx, cancel := startDBBudget(r.Context())
			defer cancel()
			<-ctx.Done()
			return ctx.Err()
		},
	}}
	mux := http.NewServeMux()
	registerMount(mux, restPrefix, routes, Deps{
		Tokens:           fakeTokens{user: &models.User{ID: 1}, token: &models.APIToken{ID: 1}, allow: true, wantScopes: []string{"items:write"}},
		Concurrency:      fakeConcurrency{allow: true},
		CORS:             NewCORS(nil, false, true),
		DBRequestTimeout: 20 * time.Millisecond,
	}, false)

	request := httptest.NewRequest(http.MethodPost, "/rest/api/v2/items/1/attachments", http.NoBody)
	request.Header.Set("Authorization", "Bearer crw_valid")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504: %s", response.Code, response.Body)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "database_deadline_exceeded" {
		t.Fatalf("error code = %q, want database_deadline_exceeded", body.Error.Code)
	}
}

// TestDBRequestTimeoutSkipsExemptRoute proves a streaming/binary route is not
// bounded by the ordinary DB timeout.
func TestDBRequestTimeoutSkipsExemptRoute(t *testing.T) {
	routes := []route{{
		Route: Route{Method: http.MethodGet, Path: "/attachments/{attachment_id}/content", Auth: AuthAuthenticated, ResponseMediaType: "application/octet-stream"},
		handler: func(w http.ResponseWriter, r *http.Request) error {
			if _, ok := r.Context().Deadline(); ok {
				return errors.New("exempt route received a DB deadline")
			}
			w.WriteHeader(http.StatusOK)
			return nil
		},
	}}
	mux := http.NewServeMux()
	registerMount(mux, restPrefix, routes, Deps{
		Tokens:           fakeTokens{user: &models.User{ID: 1}, token: &models.APIToken{ID: 1}, allow: true},
		Concurrency:      fakeConcurrency{allow: true},
		CORS:             NewCORS(nil, false, true),
		DBRequestTimeout: 10 * time.Millisecond,
	}, false)

	request := httptest.NewRequest(http.MethodGet, "/rest/api/v2/attachments/1/content", http.NoBody)
	request.Header.Set("Authorization", "Bearer crw_valid")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (exempt route must not be bounded): %s", response.Code, response.Body)
	}
}

// TestMapDBDeadlineMapsWrappedClientErrors proves the stable 504 contract holds
// when a handler's error mapper wraps the deadline in a client error, which is
// what the ticket-import fallback does.
func TestMapDBDeadlineMapsWrappedClientErrors(t *testing.T) {
	handler := mapDBDeadline(func(http.ResponseWriter, *http.Request) error {
		return ticketImportError(context.DeadlineExceeded)
	})
	err := handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if apiErr.Status != http.StatusGatewayTimeout || apiErr.Code != "database_deadline_exceeded" {
		t.Fatalf("error = %d/%s, want 504 database_deadline_exceeded", apiErr.Status, apiErr.Code)
	}
}

// TestStartDBBudget pins the default/override contract of the deferred budget.
func TestStartDBBudget(t *testing.T) {
	const configured = time.Hour

	t.Run("configured default", func(t *testing.T) {
		ctx, cancel := startDBBudget(withDBBudgetDefault(context.Background(), configured))
		defer cancel()
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("no deadline for a configured budget")
		}
		if remaining := time.Until(deadline); remaining < configured-time.Minute {
			t.Fatalf("remaining = %v, want about %v", remaining, configured)
		}
	})

	t.Run("positive override replaces the default", func(t *testing.T) {
		ctx, cancel := startDBBudgetFor(withDBBudgetDefault(context.Background(), configured), 20*time.Millisecond)
		defer cancel()
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("no deadline for an overridden budget")
		}
		if remaining := time.Until(deadline); remaining > time.Minute {
			t.Fatalf("remaining = %v, want the override instead of the default", remaining)
		}
	})

	t.Run("no configured budget is a no-op", func(t *testing.T) {
		ctx, cancel := startDBBudget(context.Background())
		defer cancel()
		if _, ok := ctx.Deadline(); ok {
			t.Fatal("unexpected deadline without a configured budget")
		}
	})

	t.Run("override applies without a configured budget", func(t *testing.T) {
		ctx, cancel := startDBBudgetFor(context.Background(), 20*time.Millisecond)
		defer cancel()
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("override did not install a deadline")
		}
	})
}

// TestDBTimeoutDeferred pins which routes receive the body before doing
// database work and therefore start their own budget.
func TestDBTimeoutDeferred(t *testing.T) {
	tests := []struct {
		name     string
		route    *route
		deferred bool
	}{
		{name: "multipart upload is deferred", route: &route{Route: Route{Path: "/items/{item_id}/attachments", RequestMediaType: "multipart/form-data", ResponseMediaType: "application/json"}}, deferred: true},
		{name: "json route is not deferred", route: &route{Route: Route{Path: "/items", RequestMediaType: "application/json", ResponseMediaType: "application/json"}}},
		{name: "gherkin route is not deferred", route: &route{Route: Route{Path: "/test-cases/validate-feature", RequestMediaType: "text/x-gherkin", ResponseMediaType: "application/json"}}},
		{name: "bodyless route is not deferred", route: &route{Route: Route{Path: "/items", ResponseMediaType: "application/json"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dbTimeoutDeferred(tt.route); got != tt.deferred {
				t.Fatalf("dbTimeoutDeferred() = %v, want %v", got, tt.deferred)
			}
		})
	}
}

// TestDBTimeoutExempt pins which routes manage their own deadline: ordinary
// JSON and command routes are bounded, binary/streaming responses and the
// listed long-running reports are exempt. Multipart requests are deferred, not
// exempt, so they start their own budget after receiving the body.
func TestDBTimeoutExempt(t *testing.T) {
	tests := []struct {
		name   string
		route  *route
		exempt bool
	}{
		{name: "ordinary json route is bounded", route: &route{Route: Route{Path: "/items", ResponseMediaType: "application/json"}}},
		{name: "command route is bounded", route: &route{Route: Route{Path: "/items/{item_id}", ResponseMediaType: ""}}},
		{name: "binary attachment is exempt", route: &route{Route: Route{Path: "/attachments/{attachment_id}/content", ResponseMediaType: "application/octet-stream"}}, exempt: true},
		{name: "multipart request is not exempt (it is deferred)", route: &route{Route: Route{Path: "/items/{item_id}/attachments", RequestMediaType: "multipart/form-data", ResponseMediaType: "application/json"}}},
		{name: "configuration set export is exempt", route: &route{Route: Route{Path: "/configuration-sets/{configuration_set_id}/export", ResponseMediaType: "application/json"}}, exempt: true},
		{name: "support metrics aggregate is exempt", route: &route{Route: Route{Path: "/support/metrics/aggregate", ResponseMediaType: "application/json"}}, exempt: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dbTimeoutExempt(tt.route); got != tt.exempt {
				t.Fatalf("dbTimeoutExempt() = %v, want %v", got, tt.exempt)
			}
		})
	}
}
