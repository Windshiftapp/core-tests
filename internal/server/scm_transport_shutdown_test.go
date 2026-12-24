//go:build test

package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/scm"
	"windshift/internal/utils"
)

func TestServerClosesSCMIdleConnections(t *testing.T) {
	previous := utils.AllowLocalConnections()
	utils.SetAllowLocalConnections(true)
	t.Cleanup(func() { utils.SetAllowLocalConnections(previous) })
	for _, shutdown := range []bool{true, false} {
		name := "partial_startup_cleanup"
		if shutdown {
			name = "shutdown"
		}
		t.Run(name, func(t *testing.T) {
			closed := make(chan struct{}, 1)
			upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer fresh-token" {
					t.Errorf("unexpected SCM request: %s %v", r.URL.Path, r.Header)
				}
				_, _ = w.Write([]byte(`{"id":1,"login":"alice"}`))
			}))
			upstream.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					closed <- struct{}{}
				}
			}
			upstream.Start()
			defer upstream.Close()
			pool := scm.NewHTTPClientPool()
			defer pool.CloseIdleConnections()
			provider, err := scm.NewGitHubProvider(scm.ProviderConfig{
				HTTPClientPool: pool, BaseURL: upstream.URL, AuthMethod: models.SCMAuthMethodPAT, PersonalAccessToken: "fresh-token",
			})
			if err != nil {
				t.Fatal(err)
			}
			user, err := provider.GetCurrentUser(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if user.ID != "1" || user.Username != "alice" {
				t.Fatalf("unexpected upstream user: %#v", user)
			}
			s := &Server{scmHTTPClients: pool}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if shutdown {
				if err := s.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				s.cleanup()
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("server cleanup left SCM connection open")
			}
		})
	}
}
