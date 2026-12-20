package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/time/rate"
)

func TestJiraAuthHeaderMatchesDeploymentContract(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		config  Config
		want    string
		wantErr error
	}{
		{
			name: "Cloud uses email and API token as Basic credentials",
			config: Config{
				Email:          "admin@example.com",
				APIToken:       "cloud-token",
				DeploymentType: DeploymentCloud,
			},
			want: "Basic " + base64.StdEncoding.EncodeToString([]byte("admin@example.com:cloud-token")),
		},
		{
			name: "Data Center uses PAT as Bearer without username",
			config: Config{
				APIToken:       "data-center-pat",
				DeploymentType: DeploymentDataCenter,
			},
			want: "Bearer data-center-pat",
		},
		{
			name: "Cloud still requires email",
			config: Config{
				APIToken:       "cloud-token",
				DeploymentType: DeploymentCloud,
			},
			wantErr: ErrInvalidCredentials,
		},
		{
			name: "Data Center requires PAT",
			config: Config{
				DeploymentType: DeploymentDataCenter,
			},
			wantErr: ErrInvalidCredentials,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := jiraAuthHeader(test.config)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("jiraAuthHeader() error = %v, want %v", err, test.wantErr)
			}
			if got != test.want {
				t.Fatalf("jiraAuthHeader() = %q, want %q", got, test.want)
			}
		})
	}
}

func newCloudTestClient(server *httptest.Server) *cloudClient {
	return &cloudClient{
		baseURL:    server.URL + "/rest/api/3",
		authHeader: "Basic test-token",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}
}

// TestJiraBaseURLValidationSkipsRequests covers malformed configured base URLs:
// they are reported as inconclusive instead of being requested.
func TestJiraBaseURLValidationSkipsRequests(t *testing.T) {
	t.Parallel()

	if got := cloudAuthProbe("ftp://example.invalid", "Basic test-token", nil); got != authProbeTransient {
		t.Fatalf("cloudAuthProbe(malformed) = %v, want transient", got)
	}
	if _, err := discoverAssetsWorkspaceID("not a url", "Basic test-token", nil); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("discoverAssetsWorkspaceID(malformed) error = %v, want ErrInvalidURL", err)
	}
}

// TestJiraCloudRoutingProbesTheAuthenticatingBase is the site-first routing
// regression: only a 200 from site /myself keeps the direct route for unscoped
// tokens. A 403 or scope mismatch can come from a site access policy that also
// denies API reads, so those outcomes confirm with the gateway, and a scoped
// token rejected by the site still routes through the gateway. Only credentials
// rejected by both bases fall back to the site URL; an inconclusive gateway
// probe keeps the gateway because it accepts both token families.
func TestJiraCloudRoutingProbesTheAuthenticatingBase(t *testing.T) {
	t.Parallel()

	const cloudID = "cloud-scope"
	tests := []struct {
		name           string
		siteStatus     int
		siteBody       string
		gatewayStatus  int
		gatewayBody    string
		wantViaGateway bool
	}{
		{
			name:           "unscoped token authenticates at the site",
			siteStatus:     http.StatusOK,
			gatewayStatus:  http.StatusOK,
			wantViaGateway: false,
		},
		{
			name:           "site 403 with an authenticating gateway uses gateway",
			siteStatus:     http.StatusForbidden,
			gatewayStatus:  http.StatusOK,
			wantViaGateway: true,
		},
		{
			name:           "site 403 with a rejecting gateway uses site",
			siteStatus:     http.StatusForbidden,
			gatewayStatus:  http.StatusUnauthorized,
			wantViaGateway: false,
		},
		{
			name:           "missing read:me scope keeps gateway",
			siteStatus:     http.StatusUnauthorized,
			gatewayStatus:  http.StatusForbidden,
			wantViaGateway: true,
		},
		{
			name:           "scope mismatch 401 authenticates at the gateway",
			siteStatus:     http.StatusUnauthorized,
			gatewayStatus:  http.StatusUnauthorized,
			gatewayBody:    `{"errorMessages":["Unauthorized; scope does not match"]}`,
			wantViaGateway: true,
		},
		{
			name:           "rejected credential uses site",
			siteStatus:     http.StatusUnauthorized,
			gatewayStatus:  http.StatusUnauthorized,
			wantViaGateway: false,
		},
		{
			name:           "transient gateway probe keeps gateway",
			siteStatus:     http.StatusInternalServerError,
			gatewayStatus:  http.StatusInternalServerError,
			wantViaGateway: true,
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var sitePaths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/_edge/tenant_info":
					_, _ = fmt.Fprintf(w, `{"cloudId":%q}`, cloudID)
				case "/rest/api/3/myself":
					w.WriteHeader(test.siteStatus)
					_, _ = w.Write([]byte(test.siteBody))
				case "/gateway/" + cloudID + "/rest/api/3/myself":
					w.WriteHeader(test.gatewayStatus)
					_, _ = w.Write([]byte(test.gatewayBody))
				case "/gateway/" + cloudID + "/rest/servicedeskapi/assets/workspace":
					w.WriteHeader(http.StatusNotFound)
				case "/rest/servicedeskapi/assets/workspace":
					sitePaths = append(sitePaths, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)

			routing := cloudRoutingProbeWithGateway(server.URL, "Basic test-token", server.Client(), server.URL+"/gateway/")
			if routing.viaGateway != test.wantViaGateway {
				t.Fatalf("viaGateway = %t, want %t", routing.viaGateway, test.wantViaGateway)
			}
			if test.wantViaGateway {
				wantPlatform := server.URL + "/gateway/" + cloudID + "/rest/api/3"
				if routing.platformBase != wantPlatform {
					t.Fatalf("platformBase = %q, want %q", routing.platformBase, wantPlatform)
				}
				if len(sitePaths) != 0 {
					t.Fatalf("gateway routing made site requests: %v", sitePaths)
				}
				return
			}
			wantPlatform := server.URL + "/rest/api/3"
			if routing.platformBase != wantPlatform {
				t.Fatalf("platformBase = %q, want %q", routing.platformBase, wantPlatform)
			}
		})
	}
}

// TestSiteForbiddenRoutesProjectReadsThroughTheAuthenticatingGateway covers a
// site access policy that answers 403 for an otherwise valid token: the site's
// 403 must not pin project reads to the denied host when the gateway accepts.
func TestSiteForbiddenRoutesProjectReadsThroughTheAuthenticatingGateway(t *testing.T) {
	t.Parallel()

	const cloudID = "cloud-policy"
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/_edge/tenant_info":
			_, _ = fmt.Fprintf(w, `{"cloudId":%q}`, cloudID)
		case "/rest/api/3/myself", "/rest/api/3/project/APP":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errorMessages":["site access policy"]}`))
		case "/gateway/" + cloudID + "/rest/api/3/myself":
			_, _ = w.Write([]byte(`{"displayName":"Gateway User"}`))
		case "/gateway/" + cloudID + "/rest/api/3/project/APP":
			_, _ = w.Write([]byte(`{"key":"APP","name":"App"}`))
		case "/gateway/" + cloudID + "/rest/servicedeskapi/assets/workspace":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	routing := cloudRoutingProbeWithGateway(server.URL, "Basic test-token", server.Client(), server.URL+"/gateway/")
	if !routing.viaGateway {
		t.Fatalf("viaGateway = false, want gateway routing for a 403 site")
	}

	client := &cloudClient{
		baseURL:    routing.platformBase,
		authHeader: "Basic test-token",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}
	project, err := client.GetProject(context.Background(), "APP")
	if err != nil {
		t.Fatalf("GetProject: %v (paths=%v)", err, paths)
	}
	if project == nil || project.Key != "APP" {
		t.Fatalf("project = %#v, want APP", project)
	}
}

// TestCloudTestConnectionRequiresAuthenticatedEvidence is the WI-2064/WI-1153
// regression: anonymous /serverInfo must not validate credentials. Only a 401
// from /myself (authenticated endpoint) rejects the token; a 403 means the
// token authenticated but lacks read:me and must still connect.
func TestCloudTestConnectionRequiresAuthenticatedEvidence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		myselfStatus    int
		myselfBody      string
		serverInfoBody  string
		wantErr         error
		wantDisplayName string
		wantURL         string
	}{
		{
			name:           "anonymous serverInfo cannot validate a rejected token",
			myselfStatus:   http.StatusUnauthorized,
			myselfBody:     `{"errorMessages":["Client must be authenticated"]}`,
			serverInfoBody: `{"baseUrl":"https://example.atlassian.net","serverTitle":"Example"}`,
			wantErr:        ErrInvalidCredentials,
		},
		{
			name:            "scope mismatch 401 on /myself still connects",
			myselfStatus:    http.StatusUnauthorized,
			myselfBody:      `{"errorMessages":["Unauthorized; scope does not match"]}`,
			serverInfoBody:  `{"baseUrl":"https://example.atlassian.net","serverTitle":"Example"}`,
			wantDisplayName: "Example",
			wantURL:         "https://example.atlassian.net",
		},
		{
			name:            "scoped token without read:me still connects",
			myselfStatus:    http.StatusForbidden,
			myselfBody:      `{"errorMessages":["scope does not match"]}`,
			serverInfoBody:  `{"baseUrl":"https://example.atlassian.net","serverTitle":"Example"}`,
			wantDisplayName: "Example",
			wantURL:         "https://example.atlassian.net",
		},
		{
			name:            "authenticated identity enriches the display name",
			myselfStatus:    http.StatusOK,
			myselfBody:      `{"displayName":"Jane Operator"}`,
			serverInfoBody:  `{"baseUrl":"https://example.atlassian.net","serverTitle":"Example"}`,
			wantDisplayName: "Jane Operator",
			wantURL:         "https://example.atlassian.net",
		},
		{
			name:            "fallback URL strips the REST prefix",
			myselfStatus:    http.StatusOK,
			myselfBody:      `{"displayName":"Jane Operator"}`,
			serverInfoBody:  `{"serverTitle":"Example"}`,
			wantDisplayName: "Jane Operator",
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/rest/api/3/myself":
					w.WriteHeader(test.myselfStatus)
					_, _ = w.Write([]byte(test.myselfBody))
				case "/rest/api/3/serverInfo":
					_, _ = w.Write([]byte(test.serverInfoBody))
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)

			client := newCloudTestClient(server)
			info, err := client.TestConnection(context.Background())
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("TestConnection() error = %v, want %v", err, test.wantErr)
				}
				if info != nil {
					t.Fatalf("TestConnection() info = %#v, want nil", info)
				}
				if len(paths) != 1 || paths[0] != "/rest/api/3/myself" {
					t.Fatalf("request paths = %v, want only /rest/api/3/myself", paths)
				}
				return
			}
			if err != nil {
				t.Fatalf("TestConnection() error = %v", err)
			}
			if info.DisplayName != test.wantDisplayName {
				t.Fatalf("DisplayName = %q, want %q", info.DisplayName, test.wantDisplayName)
			}
			if test.wantURL != "" && info.URL != test.wantURL {
				t.Fatalf("URL = %q, want %q", info.URL, test.wantURL)
			}
			if test.wantURL == "" && info.URL != server.URL {
				t.Fatalf("URL = %q, want stripped fallback %q", info.URL, server.URL)
			}
		})
	}
}

func TestDataCenterClientUsesPATBearerAuthenticationWithoutUsername(t *testing.T) {
	t.Parallel()

	var paths []string
	var authHeaders []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/2/serverInfo":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"baseUrl":     server.URL,
				"serverTitle": "Example Jira",
			})
		case "/rest/api/2/myself":
			_ = json.NewEncoder(w).Encode(map[string]string{"displayName": "PAT User"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Config{
		InstanceURL:    "https://jira.example.invalid",
		APIToken:       "data-center-pat",
		DeploymentType: DeploymentDataCenter,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	dcClient, ok := client.(*dataCenterClient)
	if !ok {
		t.Fatalf("NewClient() type = %T, want *dataCenterClient", client)
	}
	dcClient.baseURL = server.URL + "/rest/api/2"
	dcClient.httpClient = server.Client()
	dcClient.limiter = rate.NewLimiter(rate.Inf, 1)

	info, err := dcClient.TestConnection(context.Background())
	if err != nil {
		t.Fatalf("TestConnection() error = %v", err)
	}
	if info.DisplayName != "PAT User" {
		t.Fatalf("DisplayName = %q, want PAT User", info.DisplayName)
	}
	if len(paths) != 2 || paths[0] != "/rest/api/2/myself" || paths[1] != "/rest/api/2/serverInfo" {
		t.Fatalf("request paths = %v, want myself then serverInfo", paths)
	}
	for index, authHeader := range authHeaders {
		if authHeader != "Bearer data-center-pat" {
			t.Fatalf("request %d Authorization = %q, want Bearer data-center-pat", index+1, authHeader)
		}
	}
}

func TestDataCenterConnectionRejectsInvalidPATWhenServerInfoIsPublic(t *testing.T) {
	t.Parallel()

	var paths []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/2/myself":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"errorMessages": "invalid personal access token"})
		case "/rest/api/2/serverInfo":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"baseUrl":     server.URL,
				"serverTitle": "Example Jira",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Config{
		InstanceURL:    "https://jira.example.invalid",
		APIToken:       "invalid-data-center-pat",
		DeploymentType: DeploymentDataCenter,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	dcClient, ok := client.(*dataCenterClient)
	if !ok {
		t.Fatalf("NewClient() type = %T, want *dataCenterClient", client)
	}
	dcClient.baseURL = server.URL + "/rest/api/2"
	dcClient.httpClient = server.Client()
	dcClient.limiter = rate.NewLimiter(rate.Inf, 1)

	info, err := dcClient.TestConnection(context.Background())
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("TestConnection() error = %v, want ErrInvalidCredentials", err)
	}
	if info != nil {
		t.Fatalf("TestConnection() info = %#v, want nil", info)
	}
	if len(paths) != 1 || paths[0] != "/rest/api/2/myself" {
		t.Fatalf("request paths = %v, want only myself", paths)
	}
}
