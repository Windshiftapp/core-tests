//go:build test

package scm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/utils"
)

func providerBase(t *testing.T, provider Provider) *baseProvider {
	t.Helper()
	switch p := provider.(type) {
	case *GitHubProvider:
		return &p.baseProvider
	case *GitLabProvider:
		return &p.baseProvider
	case *GiteaProvider:
		return &p.baseProvider
	default:
		t.Fatalf("unexpected provider %T", provider)
		return nil
	}
}

func TestCredentialResolverReusesConnectionsAcrossProviders(t *testing.T) {
	var requests, connections, handshakes atomic.Int32
	headers := make(chan http.Header, 7)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		headers <- r.Header.Clone()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	resolver := NewCredentialResolver(nil, nil)
	trusted := server.Client().Transport.(*http.Transport).TLSClientConfig
	configured := map[*http.Transport]bool{}
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if !info.Reused {
				connections.Add(1)
			}
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, _ error) { handshakes.Add(1) },
	})
	for _, token := range []string{"first-user-token", "rotated-other-user-token"} {
		for _, kind := range []models.SCMProviderType{models.SCMProviderTypeGitHub, models.SCMProviderTypeGitLab, models.SCMProviderTypeGitea} {
			creds := &ProviderCredentials{ProviderType: kind, AuthMethod: models.SCMAuthMethodPAT, PersonalAccessToken: token, BaseURL: server.URL}
			provider, err := resolver.CreateProvider(creds)
			if err != nil {
				t.Fatal(err)
			}
			creds.PersonalAccessToken = "must-not-be-read-after-construction"
			base := providerBase(t, provider)
			transport := base.httpClient.Transport.(*http.Transport)
			if !configured[transport] {
				transport.TLSClientConfig = trusted.Clone()
				configured[transport] = true
				t.Cleanup(transport.CloseIdleConnections)
			}
			var result map[string]any
			if err := base.doJSON(ctx, http.MethodGet, server.URL, nil, http.StatusOK, &result); err != nil {
				t.Fatal(err)
			}
			header := <-headers
			wantAuth, wantPrivate := "Bearer "+token, ""
			if kind == models.SCMProviderTypeGitLab {
				wantAuth, wantPrivate = "", token
			} else if kind == models.SCMProviderTypeGitea {
				wantAuth = "token " + token
			}
			if header.Get("Authorization") != wantAuth || header.Get("PRIVATE-TOKEN") != wantPrivate {
				t.Fatalf("%s: unexpected credential headers: %v", kind, header)
			}
		}
	}
	t.Logf("requests=%d new_connections=%d TLS_handshakes=%d", requests.Load(), connections.Load(), handshakes.Load())
	if requests.Load() != 6 || connections.Load() != 1 || handshakes.Load() != 1 {
		t.Fatalf("want 6 requests over 1 connection/handshake; got %d/%d/%d", requests.Load(), connections.Load(), handshakes.Load())
	}
	resolver.httpClients.CloseIdleConnections()
	provider, err := resolver.CreateProvider(&ProviderCredentials{ProviderType: models.SCMProviderTypeGitHub})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := providerBase(t, provider).doJSON(ctx, http.MethodGet, server.URL, nil, http.StatusOK, &result); err != nil {
		t.Fatal(err)
	}
	if header := <-headers; header.Get("Authorization") != "" || header.Get("PRIVATE-TOKEN") != "" {
		t.Fatalf("credential-free provider inherited headers: %v", header)
	}
	if connections.Load() != 2 || handshakes.Load() != 2 {
		t.Fatalf("closing idle pool did not force a new connection/handshake: %d/%d", connections.Load(), handshakes.Load())
	}
	t.Logf("after idle cleanup: requests=%d new_connections=%d TLS_handshakes=%d", requests.Load(), connections.Load(), handshakes.Load())
}

func TestSCMHTTPClientPoolConcurrentCredentialIsolation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.URL.Path, "/")
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("token %s: got Authorization %q", token, got)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	pool := NewHTTPClientPool()
	defer pool.CloseIdleConnections()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			token := fmt.Sprintf("principal-%d", i)
			resolver := NewCredentialResolver(nil, nil, pool)
			provider, err := resolver.CreateProvider(&ProviderCredentials{
				ProviderType: models.SCMProviderTypeGitHub, AuthMethod: models.SCMAuthMethodOAuth, OAuthAccessToken: token,
			})
			if err != nil {
				t.Error(err)
				return
			}
			var result map[string]any
			if err := providerBase(t, provider).doJSON(context.Background(), http.MethodGet, server.URL+"/"+token, nil, http.StatusOK, &result); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestSCMHTTPClientPoolOAuthRefreshKeepsSecretsRequestScoped(t *testing.T) {
	forms := make(chan url.Values, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		forms <- r.PostForm
		if r.Header.Get("Authorization") != "" || r.Header.Get("PRIVATE-TOKEN") != "" {
			t.Errorf("refresh inherited API credentials: %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer"}`))
	}))
	defer server.Close()
	pool := NewHTTPClientPool()
	defer pool.CloseIdleConnections()
	var connections atomic.Int32
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if !info.Reused {
			connections.Add(1)
		}
	}})
	for _, secret := range []string{"client-one-secret", "client-two-secret"} {
		for _, kind := range []models.SCMProviderType{models.SCMProviderTypeGitLab, models.SCMProviderTypeGitea} {
			resolver := NewCredentialResolver(nil, nil, pool)
			provider, err := resolver.CreateProvider(&ProviderCredentials{
				ProviderType: kind, AuthMethod: models.SCMAuthMethodOAuth, BaseURL: server.URL,
				OAuthClientID: "client-" + secret, OAuthClientSecret: secret, OAuthAccessToken: "api-token",
			})
			if err != nil {
				t.Fatal(err)
			}
			oauth, ok := provider.(interface {
				RefreshToken(context.Context, string) (*OAuthTokens, error)
			})
			if !ok {
				t.Fatalf("provider %T does not support token refresh", provider)
			}
			tokens, err := oauth.RefreshToken(ctx, "refresh-"+secret)
			if err != nil {
				t.Fatal(err)
			}
			if tokens.AccessToken != "fresh-access" || tokens.RefreshToken != "fresh-refresh" {
				t.Fatalf("unexpected refresh result: %#v", tokens)
			}
			form := <-forms
			if form.Get("client_id") != "client-"+secret || form.Get("client_secret") != secret || form.Get("refresh_token") != "refresh-"+secret || form.Get("grant_type") != "refresh_token" {
				t.Fatalf("unexpected refresh credentials: %v", form)
			}
		}
	}
	if connections.Load() != 1 {
		t.Fatalf("four refreshes should reuse one connection, got %d", connections.Load())
	}
}

type scmRedirectTransport struct {
	base   http.RoundTripper
	target string
	hops   int
}

func (r *scmRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "public.example" {
		r.hops++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {r.target}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}
	return r.base.RoundTrip(req)
}

func TestSCMHTTPClientPoolDeniedDestinationsAndRedirects(t *testing.T) {
	previous := utils.AllowLocalConnections()
	utils.SetAllowLocalConnections(false)
	t.Cleanup(func() { utils.SetAllowLocalConnections(previous) })
	for _, address := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1"} {
		for _, redirect := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/redirect=%t", address, redirect), func(t *testing.T) {
				pool := NewHTTPClientPool()
				defer pool.CloseIdleConnections()
				target := "http://" + address + "/secret"
				requestURL := target
				var redirectTransport *scmRedirectTransport
				if redirect {
					redirectTransport = &scmRedirectTransport{base: pool.client.Transport, target: target}
					pool.client.Transport = redirectTransport
					requestURL = "http://public.example/start"
				}
				provider, err := NewGitHubProvider(ProviderConfig{HTTPClientPool: pool, AuthMethod: models.SCMAuthMethodPAT, PersonalAccessToken: "secret"})
				if err != nil {
					t.Fatal(err)
				}
				err = provider.doJSON(context.Background(), http.MethodGet, requestURL, nil, http.StatusOK, nil)
				var urlErr *url.Error
				var dialErr *net.OpError
				if !errors.Is(err, utils.ErrBlockedSSRFAddr) || !errors.As(err, &urlErr) || !errors.As(err, &dialErr) {
					t.Fatalf("expected URL/dial error wrapping exact SSRF sentinel, got %v", err)
				}
				wantDenial := "dial host resolves to a blocked IP range: " + address + " (tcp4)"
				if urlErr.Op != "Get" || urlErr.URL != target || dialErr.Op != "dial" || dialErr.Err.Error() != wantDenial {
					t.Fatalf("unexpected denial contract: %#v / %#v", urlErr, dialErr)
				}
				if redirect && redirectTransport.hops != 1 {
					t.Fatalf("want one redirect before denial, got %d", redirectTransport.hops)
				}
			})
		}
	}
}

func TestSCMHTTPClientPoolPreservesRedirectLimitAndCredentials(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer request-token" {
			t.Errorf("same-origin redirect lost credential: %v", r.Header)
		}
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer server.Close()
	pool := NewHTTPClientPool()
	defer pool.CloseIdleConnections()
	provider, err := NewGitHubProvider(ProviderConfig{HTTPClientPool: pool, AuthMethod: models.SCMAuthMethodOAuth, OAuthAccessToken: "request-token"})
	if err != nil {
		t.Fatal(err)
	}
	err = provider.doJSON(context.Background(), http.MethodGet, server.URL, nil, http.StatusOK, nil)
	var urlErr *url.Error
	if !errors.As(err, &urlErr) || urlErr.Err.Error() != "stopped after 10 redirects" || urlErr.URL != "/again" || requests.Load() != 10 {
		t.Fatalf("redirect contract: error=%v requests=%d", err, requests.Load())
	}
}

func TestSCMHTTPClientPoolPreservesTLSAndTimeoutPolicy(t *testing.T) {
	previous := utils.SkipTLSVerify()
	utils.SetSkipTLSVerify(false)
	t.Cleanup(func() { utils.SetSkipTLSVerify(previous) })
	pool := NewHTTPClientPool()
	defer pool.CloseIdleConnections()
	transport := pool.client.Transport.(*http.Transport)
	baseline := utils.NewSSRFSafeTransport(30 * time.Second)
	defer baseline.CloseIdleConnections()
	if pool.client.Timeout != 30*time.Second || pool.client.CheckRedirect != nil || pool.client.Jar != nil {
		t.Fatalf("changed client timeout, redirect or cookie policy: %#v", pool.client)
	}
	if transport.TLSHandshakeTimeout != baseline.TLSHandshakeTimeout || transport.IdleConnTimeout != baseline.IdleConnTimeout || transport.TLSClientConfig.MinVersion != baseline.TLSClientConfig.MinVersion || transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("changed TLS/transport policy: %#v", transport)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer server.Close()
	resp, err := pool.client.Get(server.URL)
	if resp != nil {
		_ = resp.Body.Close()
	}
	var certErr x509.UnknownAuthorityError
	if !errors.As(err, &certErr) {
		t.Fatalf("untrusted certificate accepted or wrong denial: %v", err)
	}
	utils.SetSkipTLSVerify(true)
	optedIn := NewHTTPClientPool()
	defer optedIn.CloseIdleConnections()
	resp, err = optedIn.client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("TLS opt-in response = %d", resp.StatusCode)
	}
}

func TestSCMHTTPClientPoolBoundsHostConnections(t *testing.T) {
	pool := NewHTTPClientPool()
	defer pool.CloseIdleConnections()
	transport := pool.client.Transport.(*http.Transport)
	if transport.MaxConnsPerHost != 16 || transport.MaxIdleConnsPerHost != 8 || transport.MaxIdleConns != 100 {
		t.Fatalf("unexpected pool bounds: active=%d idle_host=%d idle_total=%d", transport.MaxConnsPerHost, transport.MaxIdleConnsPerHost, transport.MaxIdleConns)
	}
	entered := make(chan struct{}, 16)
	release := make(chan struct{})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer close(release)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			resp, err := pool.client.Get(server.URL)
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
		})
	}
	for range 16 {
		<-entered
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) { cancel() }})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := pool.client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, context.Canceled) || requests.Load() != 16 {
		t.Fatalf("queued cancellation: err=%v requests=%d", err, requests.Load())
	}
	// Release the occupied connections before waiting for callers to drain.
	for range 16 {
		release <- struct{}{}
	}
	wg.Wait()
	t.Logf("per-host occupancy=16, canceled excess request sent no HTTP request")
}
