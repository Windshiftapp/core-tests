package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// Every portal capability is always enabled, so a stored portal_modules
// restriction from an older configuration must not gate request forms,
// asset reports, or their shared custom-field and asset-search dependencies.
func TestPortalModuleDataGatesIgnoreStoredRestrictions(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)

	workspace, _ := CreateTestWorkspace(t, server, "Module data gates", shortKey("MDG"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	_, customerCookie := CreatePortalCustomerWithSession(t, server, channelID, "Reader", "module-gates@example.test")

	if _, err := server.server.DB().Exec(
		`UPDATE channels SET config = ? WHERE id = ?`,
		fmt.Sprintf(`{"portal_slug":%q,"portal_workspace_ids":[%d],"portal_modules":["profile"]}`, slug, workspace),
		channelID,
	); err != nil {
		t.Fatalf("seed restricted portal config: %v", err)
	}

	for _, path := range []string{"custom-fields", "request-types", "assets/search?q=device", "asset-reports"} {
		response := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/portal/"+slug+"/"+path, customerCookie, nil, nil)
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			t.Fatalf("%s status = %d, want 200 with all capabilities enabled", path, response.StatusCode)
		}
		response.Body.Close()
	}
}
