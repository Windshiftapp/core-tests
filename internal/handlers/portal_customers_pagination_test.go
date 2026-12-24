package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

// WI-2122: the customer directory list supports bounded, searchable,
// organisation-scoped pagination plus page-independent navigation counts.
func TestGetPortalCustomersPaginatesSearchesAndCounts(t *testing.T) {
	db := newNegativeTestDB(t)
	seedNegativeTestUser(t, db, 1)

	orgA := testutils.InsertID(t, db, `INSERT INTO customer_organisations (name) VALUES ('Org A')`)
	orgB := testutils.InsertID(t, db, `INSERT INTO customer_organisations (name) VALUES ('Org B')`)
	seed := func(name, email string, orgID *int) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO portal_customers (name, email, customer_organisation_id) VALUES (?, ?, ?)`, name, email, orgID); err != nil {
			t.Fatalf("seed customer %s: %v", name, err)
		}
	}
	seed("Alice A", "alice@a.test", &orgA)
	seed("Aaron A", "aaron@a.test", &orgA)
	seed("Ava A", "ava@a.test", &orgA)
	seed("Bob B", "bob@b.test", &orgB)
	seed("Una One", "una@u.test", nil)
	seed("Uma Two", "uma@u.test", nil)

	perm := newNegativeTestPermissionService(t, db)
	handler := NewPortalCustomersHandler(db, perm, services.NewCustomerOrganisationPermissionService(db, perm, services.NewTimePermissionService(db, perm)))

	type response struct {
		Customers []models.PortalCustomer `json:"customers"`
		Total     int                     `json:"total"`
		Counts    struct {
			Organisations map[string]int64 `json:"organisations"`
			Unassigned    int64            `json:"unassigned"`
		} `json:"counts"`
	}
	decode := func(target string) response {
		t.Helper()
		rr := httptest.NewRecorder()
		handler.GetPortalCustomers(rr, authedRequest(http.MethodGet, target, 1, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		var resp response
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return resp
	}

	page := decode(fmt.Sprintf("/api/portal-customers?limit=2&offset=0&organisation_id=%d", orgA))
	if len(page.Customers) != 2 || page.Total != 3 {
		t.Fatalf("page = %d customers total %d, want 2/3", len(page.Customers), page.Total)
	}
	if page.Counts.Organisations[fmt.Sprintf("%d", orgA)] != 3 ||
		page.Counts.Organisations[fmt.Sprintf("%d", orgB)] != 1 ||
		page.Counts.Unassigned != 2 {
		t.Fatalf("counts = %+v", page.Counts)
	}

	// Search narrows the page and total but not the navigation counts.
	searched := decode(fmt.Sprintf("/api/portal-customers?limit=10&search=alice&organisation_id=%d", orgA))
	if len(searched.Customers) != 1 || searched.Total != 1 || searched.Customers[0].Name != "Alice A" {
		t.Fatalf("searched = %+v", searched)
	}
	if searched.Counts.Organisations[fmt.Sprintf("%d", orgA)] != 3 {
		t.Fatalf("counts changed under search: %+v", searched.Counts)
	}

	unassigned := decode("/api/portal-customers?limit=10&unassigned=true")
	if unassigned.Total != 2 || len(unassigned.Customers) != 2 {
		t.Fatalf("unassigned = %+v", unassigned)
	}

	// Without a limit the legacy plain-array contract is preserved.
	rr := httptest.NewRecorder()
	handler.GetPortalCustomers(rr, authedRequest(http.MethodGet, "/api/portal-customers", 1, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("legacy status = %d: %s", rr.Code, rr.Body.String())
	}
	var legacy []models.PortalCustomer
	if err := json.Unmarshal(rr.Body.Bytes(), &legacy); err != nil {
		t.Fatalf("legacy decode: %v", err)
	}
	if len(legacy) != 6 {
		t.Fatalf("legacy array = %d customers, want 6", len(legacy))
	}
}
