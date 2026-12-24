//go:build test

package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestCustomerGitHubProviderOrganisationOptional(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
	r := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(`{"slug":"customers","name":"Customers","provider_type":"github","account_type":"customer","client_id":"client","client_secret":"secret","enabled":true,"auto_provision_users":true}`))
	w := httptest.NewRecorder()
	h.CreateProvider(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	p, err := h.providerStore.GetBySlug("customers")
	if err != nil {
		t.Fatal(err)
	}
	if p.AccountType != "customer" || p.CustomerOrganisationID != nil || !p.AutoProvisionUsers || !p.Enabled {
		t.Fatalf("stored provider = %+v", p)
	}
}

func TestCustomerGitHubProviderInvalidOrganisationDenied(t *testing.T) {
	for _, org := range []string{"0", "-1", "999999"} {
		t.Run(org, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { tdb.Close() })
			h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
			r := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(`{"slug":"customers","name":"Customers","provider_type":"github","account_type":"customer","client_id":"client","client_secret":"secret","customer_organisation_id":`+org+`}`))
			w := httptest.NewRecorder()
			h.CreateProvider(w, r)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusBadRequest || body["code"] != "VALIDATION_FAILED" || body["error"] != "Customer organisation does not exist" {
				t.Fatalf("status = %d, body = %v", w.Code, body)
			}
		})
	}
}

func TestUnscopedCustomerProviderOnlyAllowedOnPublicSurfaces(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	repo := repository.NewCustomerAccessRepository(tdb.Database)
	h := &CustomerAccessHandler{repo: repo}
	p := &sso.SSOProvider{Enabled: true, ProviderType: sso.ProviderTypeGitHub, AccountType: "customer"}
	surface := &models.CustomerSurface{Kind: "board", ID: 123}
	if !h.providerAllowed(context.Background(), p, surface) {
		t.Fatal("unscoped customer provider must be available on public surfaces")
	}
	if err := repo.SavePolicy(context.Background(), *surface, models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{}}); err != nil {
		t.Fatal(err)
	}
	if h.providerAllowed(context.Background(), p, surface) {
		t.Fatal("unscoped provider must not bypass organisation restrictions")
	}
}
