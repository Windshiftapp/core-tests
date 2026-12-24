package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// timeProjectCurrency is the subset of the v2 time-project shape these tests
// assert.
type timeProjectCurrency struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	HourlyRate float64 `json:"hourly_rate"`
	Currency   string  `json:"currency"`
}

func createCurrencyTestCustomer(t *testing.T, server *TestServer, name string) int {
	t.Helper()
	resp := MakeAuthRequest(t, server, http.MethodPost, "/customer-organisations", map[string]interface{}{"name": name})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("create customer: status %d", resp.StatusCode)
	}
	var out map[string]interface{}
	DecodeJSON(t, resp, &out)
	return ExtractIDFromResponse(t, out)
}

// TestTimeProjectCurrencyRoundTripsAndNormalizes covers storing a project's own
// ISO 4217 currency and normalizing its casing on write.
func TestTimeProjectCurrencyRoundTripsAndNormalizes(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	customerID := createCurrencyTestCustomer(t, server, "Currency Customer")

	resp := MakeAuthRequest(t, server, http.MethodPost, "/time/projects", map[string]interface{}{
		"name":        "Swiss project",
		"status":      "Active",
		"customer_id": customerID,
		"hourly_rate": 120.0,
		"currency":    "chf",
	})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var created timeProjectCurrency
	DecodeJSON(t, resp, &created)
	if created.Currency != "CHF" {
		t.Fatalf("created currency = %q, want normalized CHF", created.Currency)
	}

	get := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/time/projects/%d", created.ID), nil)
	defer get.Body.Close()
	AssertStatusCode(t, get, http.StatusOK)
	var fetched timeProjectCurrency
	DecodeJSON(t, get, &fetched)
	if fetched.Currency != "CHF" || fetched.HourlyRate != 120.0 {
		t.Fatalf("fetched project = %+v, want currency CHF and rate 120", fetched)
	}
}

// TestTimeProjectCurrencyDefaultsToInherit covers projects that never set a
// currency: the stored value stays empty so clients fall back to the instance
// setting.
func TestTimeProjectCurrencyDefaultsToInherit(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	customerID := createCurrencyTestCustomer(t, server, "Inherit Customer")

	resp := MakeAuthRequest(t, server, http.MethodPost, "/time/projects", map[string]interface{}{
		"name":        "Inheriting project",
		"status":      "Active",
		"customer_id": customerID,
	})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var created timeProjectCurrency
	DecodeJSON(t, resp, &created)
	if created.Currency != "" {
		t.Fatalf("created currency = %q, want empty (inherit)", created.Currency)
	}
}

// TestTimeProjectCurrencyRejectsInvalidCode covers the write-time denial and
// proves a rejected patch does not disturb the stored currency.
func TestTimeProjectCurrencyRejectsInvalidCode(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	customerID := createCurrencyTestCustomer(t, server, "Denial Customer")

	create := MakeAuthRequest(t, server, http.MethodPost, "/time/projects", map[string]interface{}{
		"name":        "Guarded project",
		"status":      "Active",
		"customer_id": customerID,
		"currency":    "CHF",
	})
	defer create.Body.Close()
	AssertStatusCode(t, create, http.StatusCreated)
	var created timeProjectCurrency
	DecodeJSON(t, create, &created)

	reject := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/time/projects/%d", created.ID), map[string]interface{}{
		"currency": "XYZ",
	})
	defer reject.Body.Close()
	AssertStatusCode(t, reject, http.StatusBadRequest)

	get := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/time/projects/%d", created.ID), nil)
	defer get.Body.Close()
	AssertStatusCode(t, get, http.StatusOK)
	var fetched timeProjectCurrency
	DecodeJSON(t, get, &fetched)
	if fetched.Currency != "CHF" {
		t.Fatalf("currency after rejected patch = %q, want CHF", fetched.Currency)
	}
}

// TestTimeProjectCurrencyCanBeCleared covers patching a currency back to the
// inherit sentinel.
func TestTimeProjectCurrencyCanBeCleared(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	customerID := createCurrencyTestCustomer(t, server, "Clear Customer")

	create := MakeAuthRequest(t, server, http.MethodPost, "/time/projects", map[string]interface{}{
		"name":        "Clearable project",
		"status":      "Active",
		"customer_id": customerID,
		"currency":    "EUR",
	})
	defer create.Body.Close()
	AssertStatusCode(t, create, http.StatusCreated)
	var created timeProjectCurrency
	DecodeJSON(t, create, &created)

	clear := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/time/projects/%d", created.ID), map[string]interface{}{
		"currency": "",
	})
	defer clear.Body.Close()
	AssertStatusCode(t, clear, http.StatusOK)
	var cleared timeProjectCurrency
	DecodeJSON(t, clear, &cleared)
	if cleared.Currency != "" {
		t.Fatalf("currency after clear = %q, want empty (inherit)", cleared.Currency)
	}
}
