//go:build test

package tests

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

type cliApproval struct {
	Code           string `json:"code"`
	State          string `json:"state"`
	ReplacedTokens int    `json:"replaced_tokens"`
}

// approveCLIOnboarding performs the browser-consent half of `ws init` the way
// the consent page does, using the caller's session.
func approveCLIOnboarding(t *testing.T, ts *TestServer, sessionCookie, agentName, hostname string, replaceExisting bool) cliApproval {
	t.Helper()

	resp := makeRequest(t, http.MethodPost, ts.APIBase+"/cli/auth/approve", "", map[string]any{
		"callback_url":     "http://127.0.0.1:4711/callback",
		"state":            shortKey("state"),
		"hostname":         hostname,
		"agent_name":       agentName,
		"scopes":           []string{"users:read"},
		"replace_existing": replaceExisting,
	}, map[string]string{"Cookie": sessionCookie})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("CLI approve failed: %d - %s", resp.StatusCode, body)
	}

	var approval cliApproval
	if err := json.NewDecoder(resp.Body).Decode(&approval); err != nil {
		t.Fatalf("decode approve response: %v", err)
	}
	if approval.Code == "" || approval.State == "" {
		t.Fatalf("approve response missing code/state: %+v", approval)
	}
	return approval
}

// exchangeCLIOnboarding redeems the one-time code for the plaintext token, as
// the CLI does after the browser redirect.
func exchangeCLIOnboarding(t *testing.T, ts *TestServer, approval cliApproval) string {
	t.Helper()

	resp := makeRequest(t, http.MethodPost, ts.APIBase+"/cli/auth/exchange", "", map[string]string{
		"code":  approval.Code,
		"state": approval.State,
	}, nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("CLI exchange failed: %d - %s", resp.StatusCode, body)
	}

	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode exchange response: %v", err)
	}
	if out.Token == "" {
		t.Fatal("exchange returned an empty token")
	}
	return out.Token
}

func tokenStatus(t *testing.T, ts *TestServer, token string) int {
	t.Helper()

	resp := MakeBearerRequestWithToken(t, ts, token, http.MethodGet, "/rest/api/v2/users/me", nil)
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// A `ws init --refresh` approval must rotate this machine's CLI token: the
// predecessor stops working, the new one works, and tokens for other machines
// (different token names) or of other agents are left alone.
func TestCLIAuthRefreshRevokesReplacedMachineToken(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	_ = CreateBearerToken(t, server)
	session := server.SessionCookie

	agentName := "ws-cli-" + shortKey("agent")
	hostname := "host-" + shortKey("host")
	otherHostname := "other-" + shortKey("host")

	firstToken := exchangeCLIOnboarding(t, server, approveCLIOnboarding(t, server, session, agentName, hostname, false))
	otherMachineToken := exchangeCLIOnboarding(t, server, approveCLIOnboarding(t, server, session, agentName, otherHostname, false))

	refresh := approveCLIOnboarding(t, server, session, agentName, hostname, true)
	if refresh.ReplacedTokens != 1 {
		t.Fatalf("refresh replaced %d tokens, want 1", refresh.ReplacedTokens)
	}
	refreshedToken := exchangeCLIOnboarding(t, server, refresh)

	if status := tokenStatus(t, server, firstToken); status != http.StatusUnauthorized {
		t.Errorf("replaced token status = %d, want 401", status)
	}
	if status := tokenStatus(t, server, refreshedToken); status != http.StatusOK {
		t.Errorf("refreshed token status = %d, want 200", status)
	}
	if status := tokenStatus(t, server, otherMachineToken); status != http.StatusOK {
		t.Errorf("token for another machine status = %d, want 200", status)
	}
}

// Without the replace flag a second approval is an additional credential, not
// a rotation — the previous token keeps working and nothing is revoked.
func TestCLIAuthApproveWithoutReplaceKeepsPreviousToken(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	_ = CreateBearerToken(t, server)
	session := server.SessionCookie

	agentName := "ws-cli-" + shortKey("agent")
	hostname := "host-" + shortKey("host")

	firstToken := exchangeCLIOnboarding(t, server, approveCLIOnboarding(t, server, session, agentName, hostname, false))

	second := approveCLIOnboarding(t, server, session, agentName, hostname, false)
	if second.ReplacedTokens != 0 {
		t.Fatalf("plain approval replaced %d tokens, want 0", second.ReplacedTokens)
	}
	secondToken := exchangeCLIOnboarding(t, server, second)

	if status := tokenStatus(t, server, firstToken); status != http.StatusOK {
		t.Errorf("first token status = %d, want 200", status)
	}
	if status := tokenStatus(t, server, secondToken); status != http.StatusOK {
		t.Errorf("second token status = %d, want 200", status)
	}
}
