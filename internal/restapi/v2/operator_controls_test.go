//go:build test

package v2

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
	"windshift/internal/services"
)

func TestOperatorControlsDiscoveryRequiresAdminOnBothMounts(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{
		Deny:   []operatorcontrols.Capability{operatorcontrols.LDAP},
		Limits: operatorcontrols.Limits{ConcurrentRequests: 8, RequestsPerMinute: 100},
		AI: &operatorcontrols.AIPolicy{
			AllowedModels: []string{"private-model"}, DeniedFeatures: []string{"generation"}, MaxOutputTokens: 1000,
		},
		Imports: &operatorcontrols.ImportPolicy{AdmissionDirectory: "/private/imports", Slots: 1, WaitSeconds: 30},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{sessionPrefix, restPrefix} {
		for _, admin := range []bool{false, true} {
			t.Run(prefix+map[bool]string{false: "/denied", true: "/admin"}[admin], func(t *testing.T) {
				deps := Deps{OperatorControls: services.NewOperatorControlsService(database.WithOperatorControls(nil, controls)), SystemAdmins: deniedSystemAdmin{}, Tokens: fakeTokens{user: &models.User{ID: 42}, token: &models.APIToken{ID: 7}, allow: true}, Concurrency: fakeConcurrency{allow: true}, CORS: NewCORS(nil, false, true)}
				if admin {
					deps.SystemAdmins = fakeSystemAdmins{}
				}
				deps.SessionMiddleware = func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextkeys.User, &models.User{ID: 42})))
					})
				}
				builder := &routeBuilder{}
				registerOperatorControlsRoutes(builder, deps)
				mux := http.NewServeMux()
				registerMount(mux, prefix, builder.routes, deps, prefix == sessionPrefix)
				req := httptest.NewRequest(http.MethodGet, prefix+"/operator-controls", nil)
				if prefix == restPrefix {
					req.Header.Set("Authorization", "Bearer crw_valid")
				}
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, req)
				if !admin {
					var body errorBody
					if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
						t.Fatal(err)
					}
					if response.Code != 403 || body.Error.Code != "insufficient_permission" || body.Error.Message != "System administrator permission is required" {
						t.Fatalf("denial=%d %s", response.Code, response.Body)
					}
					return
				}
				var body struct {
					Data services.OperatorControlsStatus `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || !reflect.DeepEqual(body.Data.Policy, controls.Snapshot()) || len(body.Data.Usage) != 4 {
					t.Fatalf("response=%d %s", response.Code, response.Body)
				}
			})
		}
	}
}
