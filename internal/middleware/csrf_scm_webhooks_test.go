//go:build test

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRFAllowsSCMWebhookDeliveries(t *testing.T) {
	validator := NewCSRFValidator([]string{"https://windshift.example.com"})
	for _, path := range []string{
		"/api/scm/webhooks/github/key",
		"/api/scm/webhooks/gitlab/key",
		"/api/scm/webhooks/gitea/key",
	} {
		req := httptest.NewRequest(http.MethodPost, path, http.NoBody)
		if !validator.Allows(req) {
			t.Fatalf("validator rejected webhook delivery %s", path)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/items", http.NoBody)
	if validator.Allows(req) {
		t.Fatal("validator accepted a normal API POST without browser origin headers")
	}
}
