//go:build test

package services

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
	"windshift/internal/utils"
)

type workspaceReceiver func(*http.Request) (*http.Response, error)

func (receiver workspaceReceiver) RoundTrip(r *http.Request) (*http.Response, error) {
	return receiver(r)
}

func TestWorkspaceHTTPClientRotationAndRevocation(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	creds := NewActionCredentialService(repository.NewActionCredentialRepository(db), testServerSecret)
	cred, err := creds.CreateForWorkspace(models.CreateActionCredentialRequest{
		Name: "Integration", Secret: "initial-secret", CredentialType: models.CredentialBearerToken,
	}, &data.UserID, data.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	runtime := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(runtime.Stop)
	runtime.SetCredentialService(creds)
	capability := &models.ActionCapability{
		Name: "HTTP", CapabilityType: models.CapabilityHTTPClient, IsEnabled: true, OwnerWorkspaceID: &data.WorkspaceID,
		Config: fmt.Sprintf(`{"allowed_url_patterns":["https://api.example.com/**","https://other.example.com/**"],"auth":{"credential_id":%d,"header_name":"Authorization"}}`, cred.ID),
	}
	id, err := runtime.repo.CreateCapabilityWithWorkspaces(capability, []int{data.WorkspaceID})
	if err != nil {
		t.Fatal(err)
	}
	want := "Bearer initial-secret"
	calls := 0
	runtime.workspaceHTTPTransport = workspaceReceiver(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "api.example.com" || req.Header.Get("Authorization") != want {
			t.Fatal("wrong HTTP destination or authorization")
		}
		resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("accepted")), Request: req}
		if req.URL.Path == "/redirect" {
			resp.StatusCode = 302
			resp.Header.Set("Location", "https://other.example.com/result")
		}
		return resp, nil
	})
	ctx := &models.ExecutionContext{Event: &models.ActionEvent{WorkspaceID: data.WorkspaceID}, Variables: map[string]any{}}
	node := &models.ActionNode{NodeType: models.ActionNodeHTTPRequest, NodeConfig: fmt.Sprintf(`{"method":"GET","url_template":"https://api.example.com/users","capability_id":%d,"output_field":"result"}`, id)}
	run := func() error { return runtime.executeHTTPRequest(node, ctx, &models.StepResult{}) }
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if ctx.Variables["result"] != `{"body":"accepted","status_code":200}` {
		t.Fatalf("result: %v", ctx.Variables["result"])
	}
	_, err = creds.RotateForScope(cred.ID, models.RotateActionCredentialRequest{Secret: "new-secret"}, data.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	want = "Bearer new-secret"
	if err := run(); err != nil {
		t.Fatal(err)
	}
	_, err = runtime.executeAgentHTTPRequest(t.Context(), data.WorkspaceID, id, `{"url":"https://api.example.com/redirect","method":"GET"}`, "")
	if err == nil || calls != 3 {
		t.Fatalf("cross-origin redirect: err=%v, calls=%d", err, calls)
	}
	disabled := false
	if _, err = creds.UpdateMetadata(cred.ID, models.UpdateActionCredentialRequest{IsEnabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err = run(); !errors.Is(err, ErrCredentialDisabled) || calls != 3 {
		t.Fatalf("disabled credential: err=%v, calls=%d", err, calls)
	}
}

func TestWorkspaceHTTPClientRefusesPrivateConnections(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443", "10.2.3.4:443", "169.254.169.254:443"} {
		conn, err := utils.PublicNetDialer(time.Second).DialContext(t.Context(), "tcp", addr)
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(err, utils.ErrBlockedSSRFAddr) {
			t.Errorf("dial %s: want blocked destination, got %v", addr, err)
		}
	}
}
