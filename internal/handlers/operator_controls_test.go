//go:build test

package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
	"windshift/internal/restapi"
)

func TestOperatorControlsDenyLifecycleWithoutSignalingShutdown(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.Lifecycle}})
	if err != nil {
		t.Fatal(err)
	}
	signals := make(chan os.Signal, 1)
	handler := NewSystemHandler(signals, controls)
	response := httptest.NewRecorder()
	handler.Shutdown(response, httptest.NewRequest(http.MethodPost, "/api/shutdown", nil))
	assertOperatorDenial(t, response, "instance_lifecycle")
	select {
	case <-signals:
		t.Fatal("denied shutdown signaled process")
	default:
	}
}

func TestOperatorControlsDenyLDAPBeforeDependencies(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.LDAP}})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewLDAPHandler(database.WithOperatorControls(nil, controls), nil, nil)
	for name, operation := range map[string]func(http.ResponseWriter, *http.Request){
		"create": handler.CreateConfig, "update": handler.UpdateConfig, "test": handler.TestConnection, "sync": handler.TriggerSync,
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			operation(response, httptest.NewRequest(http.MethodPost, "/api/admin/ldap/configs", nil))
			assertOperatorDenial(t, response, "ldap")
		})
	}
}

func TestOperatorControlsFeatureDiscoveryPreservesSSOAndSCIM(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.LDAP}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := NewFeaturesHandler(nil, false, controls).Snapshot()
	if snapshot.LDAPAvailable || !snapshot.SAMLAvailable || !snapshot.SCIMAvailable || snapshot.SSHAvailable {
		t.Fatalf("wrong features: %#v", snapshot)
	}
	if got := snapshot.OperatorControls.Deny; len(got) != 1 || got[0] != operatorcontrols.LDAP {
		t.Fatalf("wrong operator projection: %#v", got)
	}
	if !NewFeaturesHandler(nil, false).Snapshot().LDAPAvailable {
		t.Fatal("self-managed LDAP disabled")
	}
}

func TestOperatorControlsPublicFeaturesOnlyExposeCapabilityRestrictions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy *operatorcontrols.Policy
		want   string
	}{
		{name: "omitted policy", want: `{"deny":[]}`},
		{name: "empty policy", policy: &operatorcontrols.Policy{}, want: `{"deny":[]}`},
		{
			name: "configured policy",
			policy: &operatorcontrols.Policy{
				Deny: []operatorcontrols.Capability{operatorcontrols.LDAP, operatorcontrols.Scripts},
				Limits: operatorcontrols.Limits{
					AttachmentBytes: 1024, BlobBytes: 4096, ConcurrentRequests: 8,
					ConcurrentStreams: 2, RequestsPerMinute: 100, ScriptTimeoutMS: 50,
					ConcurrentScripts: 1, AutomationStepsPerDay: 1000,
					MailRecipientsPerDay: 100, AITokensPerDay: 50000, ConcurrentAI: 2,
				},
				AI: &operatorcontrols.AIPolicy{
					AllowedModels: []string{"private-model"}, DeniedFeatures: []string{"generation"},
					MaxOutputTokens: 1000, CallTokenReservation: 20000,
				},
				Mail: &operatorcontrols.MailPolicy{
					Mode: "managed", Suspended: true, Host: "private-relay.example.com",
					Port: 465, Encryption: "tls", Username: "private-user", Password: "private-password",
					FromAddress: "sender@example.com", RelayAbuseControls: true,
				},
				Imports: &operatorcontrols.ImportPolicy{AdmissionDirectory: "/private/imports", Slots: 1, WaitSeconds: 30},
			},
			want: `{"deny":["ldap","server_scripts","mail_transport_management","mail"],"mail_mode":"managed","mail_suspended":true}`,
		},
		{
			name:   "disabled mail",
			policy: &operatorcontrols.Policy{Mail: &operatorcontrols.MailPolicy{Mode: "disabled"}},
			want:   `{"deny":["mail"],"mail_mode":"disabled"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var controls *operatorcontrols.Controls
			if tc.policy != nil {
				var err error
				controls, err = operatorcontrols.New(*tc.policy)
				if err != nil {
					t.Fatal(err)
				}
			}
			response := httptest.NewRecorder()
			NewFeaturesHandler(nil, false, controls).GetFeatures(response, httptest.NewRequest(http.MethodGet, "/api/features", nil))
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			var got, want map[string]any
			if err := json.Unmarshal(body["operator_controls"], &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("public operator controls=%s, want %s", body["operator_controls"], tc.want)
			}
		})
	}
}

func assertOperatorDenial(t *testing.T, response *httptest.ResponseRecorder, capability string) {
	t.Helper()
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var body restapi.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "operator_restricted" || body.Error != capability+" is disabled by operator policy" {
		t.Fatalf("wrong denial: %s", response.Body.String())
	}
}
