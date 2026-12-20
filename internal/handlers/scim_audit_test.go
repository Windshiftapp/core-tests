package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"windshift/internal/contextkeys"
	"windshift/internal/database"
	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func newSCIMTestHandler(t *testing.T) (*SCIMHandler, database.Database) {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	// Permission service is only used for cache invalidation; a live instance
	// with warmup disabled is cheap and keeps the handler surface authentic.
	pcfg := services.DefaultPermissionCacheConfig()
	pcfg.WarmupOnStartup = false
	permService, err := services.NewPermissionService(db, pcfg)
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permService.Close() })

	// Real notification pipeline: the offboarding tests assert the baked-in
	// admin notification lands in the notifications table.
	notifManager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatalf("notification manager: %v", err)
	}
	t.Cleanup(notifManager.Stop)
	notifService := services.NewNotificationService(
		db, notifManager, permService, services.DefaultNotificationServiceConfig())
	t.Cleanup(func() { _ = notifService.Close() })

	h := NewSCIMHandler(
		repository.NewSCIMRepository(db),
		"http://test",
		permService,
		logger.NewAuditor(db),
		func(cascade services.AgentDeactivationResult, ownerID int) {
			// audit-path test: cache invalidation is a no-op here
		},
		func() ([]int, error) { return services.ActiveSystemAdminIDs(db) },
		notifService,
	)
	return h, db
}

// scimReq builds an HTTP request with a fake SCIM token in context so the
// handler's audit log can attribute events to a recognizable token prefix.
func scimReq(method, target string, body interface{}) *http.Request {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/scim+json")
	token := &models.SCIMToken{ID: 1, Name: "test", TokenPrefix: "scim_test_abc", IsActive: true}
	ctx := context.WithValue(req.Context(), contextkeys.SCIMToken, token)
	return req.WithContext(ctx)
}

// setPathValue attaches a path parameter to a request the way Go 1.22's
// http.ServeMux would. Needed because handlers call r.PathValue("id").
func setPathValue(req *http.Request, key, val string) *http.Request {
	req.SetPathValue(key, val)
	return req
}

// waitForAuditCount polls audit_logs for rows matching actionType until the
// expected count is reached or the deadline fires. Returns the final count so
// assertions produce a clear diff on mismatch.
func waitForAuditCount(t *testing.T, db database.Database, actionType string, want int) int {
	t.Helper()
	deadline := time.Now().Add(1500 * time.Millisecond)
	var got int
	for time.Now().Before(deadline) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action_type = ?`, actionType).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", actionType, err)
		}
		if got == want {
			return got
		}
		<-time.After(15 * time.Millisecond)
	}
	return got
}

// fetchAuditDetails returns the parsed details JSON for the most recent audit
// row of the given action type. Fails the test if no row is found.
func fetchAuditDetails(t *testing.T, db database.Database, actionType string) map[string]interface{} {
	t.Helper()
	var raw *string
	err := db.QueryRow(`
		SELECT details FROM audit_logs
		WHERE action_type = ?
		ORDER BY id DESC LIMIT 1
	`, actionType).Scan(&raw)
	if err != nil {
		t.Fatalf("fetch details for %s: %v", actionType, err)
	}
	if raw == nil {
		return nil
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(*raw), &out); err != nil {
		t.Fatalf("unmarshal details for %s: %v", actionType, err)
	}
	return out
}

// seedUser inserts a bare-minimum user row and returns its ID.
func seedUser(t *testing.T, db database.Database, username string) int {
	t.Helper()
	// SCIM write paths refuse non-SCIM-managed targets with 404, so every
	// helper-seeded user must carry scim_managed = true to stand in for an
	// IdP-provisioned identity.
	id := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name, scim_managed) VALUES (?, ?, 'SCIM', 'User', true)`,
		username+"@example.com", username)
	return int(id)
}

// seedGroup inserts a bare-minimum SCIM-managed group row and returns its ID.
func seedGroup(t *testing.T, db database.Database, name string) int {
	t.Helper()
	id := testutils.InsertID(t, db, `INSERT INTO groups (name, description, scim_managed) VALUES (?, '', true)`, name)
	return int(id)
}

// seedGroupMember adds a SCIM-managed row to group_members.
func seedGroupMember(t *testing.T, db database.Database, groupID, userID int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO group_members (group_id, user_id, scim_managed) VALUES (?, ?, true)`, groupID, userID)
	if err != nil {
		t.Fatalf("seed group_member: %v", err)
	}
}

// ---- Group membership: per-member audit events ----

func TestCreateGroup_EmitsPerMemberAddAudit(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	u1 := seedUser(t, db, "alice")
	u2 := seedUser(t, db, "bob")

	body := models.SCIMGroup{
		DisplayName: "engineering",
		Members: []models.SCIMGroupMember{
			{Value: strconv.Itoa(u1)},
			{Value: strconv.Itoa(u2)},
		},
	}
	rec := httptest.NewRecorder()
	h.CreateGroup(rec, scimReq(http.MethodPost, "/scim/v2/Groups", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	if got := waitForAuditCount(t, db, "scim.group.create", 1); got != 1 {
		t.Errorf("group.create rows: got %d want 1", got)
	}
	if got := waitForAuditCount(t, db, "scim.group.add_member", 2); got != 2 {
		t.Errorf("add_member rows: got %d want 2", got)
	}

	// A random add_member row should carry the member's user_id.
	details := fetchAuditDetails(t, db, "scim.group.add_member")
	if details["user_id"] == nil {
		t.Errorf("add_member details missing user_id: %v", details)
	}
}

// TestSCIMAuditRecordsSourceAndNormalizedIP pins the SCIM audit row's source
// and the bare-IP shape (WI-1896, WI-1897).
func TestSCIMAuditRecordsSourceAndNormalizedIP(t *testing.T) {
	h, db := newSCIMTestHandler(t)

	body := models.SCIMGroup{DisplayName: "ip-check"}
	rec := httptest.NewRecorder()
	h.CreateGroup(rec, scimReq(http.MethodPost, "/scim/v2/Groups", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var source, ipAddress string
	if err := db.QueryRow(`SELECT source, ip_address FROM audit_logs WHERE action_type = 'scim.group.create'`).Scan(&source, &ipAddress); err != nil {
		t.Fatalf("query scim audit row: %v", err)
	}
	if source != "SCIM" {
		t.Errorf("source = %q, want SCIM", source)
	}
	if ipAddress != "192.0.2.1" {
		t.Errorf("ip_address = %q, want bare host 192.0.2.1", ipAddress)
	}
}

func TestReplaceGroup_EmitsRemoveAndAddAudit(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	u1 := seedUser(t, db, "alice")
	u2 := seedUser(t, db, "bob")
	u3 := seedUser(t, db, "carol")
	gid := seedGroup(t, db, "team")
	seedGroupMember(t, db, gid, u1)
	seedGroupMember(t, db, gid, u2)

	// Full replace: remove alice+bob, add carol.
	body := models.SCIMGroup{
		DisplayName: "team",
		Members:     []models.SCIMGroupMember{{Value: strconv.Itoa(u3)}},
	}
	req := setPathValue(scimReq(http.MethodPut, "/scim/v2/Groups/"+strconv.Itoa(gid), body), "id", strconv.Itoa(gid))
	rec := httptest.NewRecorder()
	h.ReplaceGroup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	if got := waitForAuditCount(t, db, "scim.group.remove_member", 2); got != 2 {
		t.Errorf("remove_member rows: got %d want 2", got)
	}
	if got := waitForAuditCount(t, db, "scim.group.add_member", 1); got != 1 {
		t.Errorf("add_member rows: got %d want 1", got)
	}
	if got := waitForAuditCount(t, db, "scim.group.update", 1); got != 1 {
		t.Errorf("group.update rows: got %d want 1", got)
	}
}

func TestPatchGroup_MemberOps_EmitsPerMemberAudit(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	u1 := seedUser(t, db, "alice")
	u2 := seedUser(t, db, "bob")
	u3 := seedUser(t, db, "carol")
	gid := seedGroup(t, db, "team")
	seedGroupMember(t, db, gid, u1)

	body := models.SCIMPatchRequest{
		Schemas: []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		Operations: []models.SCIMPatchOp{
			{
				Op:   "add",
				Path: "members",
				Value: []interface{}{
					map[string]interface{}{"value": strconv.Itoa(u2)},
					map[string]interface{}{"value": strconv.Itoa(u3)},
				},
			},
			{
				Op:   "remove",
				Path: "members",
				Value: []interface{}{
					map[string]interface{}{"value": strconv.Itoa(u1)},
				},
			},
		},
	}
	req := setPathValue(scimReq(http.MethodPatch, "/scim/v2/Groups/"+strconv.Itoa(gid), body), "id", strconv.Itoa(gid))
	rec := httptest.NewRecorder()
	h.PatchGroup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	if got := waitForAuditCount(t, db, "scim.group.add_member", 2); got != 2 {
		t.Errorf("add_member rows: got %d want 2", got)
	}
	if got := waitForAuditCount(t, db, "scim.group.remove_member", 1); got != 1 {
		t.Errorf("remove_member rows: got %d want 1", got)
	}
}

func TestPatchGroup_AttributeChange_RecordsChanges(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	gid := seedGroup(t, db, "old-name")

	body := models.SCIMPatchRequest{
		Schemas: []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		Operations: []models.SCIMPatchOp{
			{Op: "replace", Path: "displayName", Value: "new-name"},
		},
	}
	req := setPathValue(scimReq(http.MethodPatch, "/scim/v2/Groups/"+strconv.Itoa(gid), body), "id", strconv.Itoa(gid))
	rec := httptest.NewRecorder()
	h.PatchGroup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	_ = waitForAuditCount(t, db, "scim.group.update", 1)
	details := fetchAuditDetails(t, db, "scim.group.update")
	changes, ok := details["changes"].([]interface{})
	if !ok || len(changes) != 1 {
		t.Fatalf("expected 1 change, got %v", details["changes"])
	}
	c := changes[0].(map[string]interface{})
	if c["path"] != "displayName" || c["old_value"] != "old-name" || c["new_value"] != "new-name" {
		t.Errorf("unexpected change entry: %v", c)
	}
}

func TestPatchUser_AttributeChange_RecordsChanges(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	uid := seedUser(t, db, "dave")

	body := models.SCIMPatchRequest{
		Schemas: []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		Operations: []models.SCIMPatchOp{
			{Op: "replace", Path: "active", Value: false},
		},
	}
	req := setPathValue(scimReq(http.MethodPatch, "/scim/v2/Users/"+strconv.Itoa(uid), body), "id", strconv.Itoa(uid))
	rec := httptest.NewRecorder()
	h.PatchUser(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	_ = waitForAuditCount(t, db, "scim.user.update", 1)
	details := fetchAuditDetails(t, db, "scim.user.update")
	changes, ok := details["changes"].([]interface{})
	if !ok || len(changes) != 1 {
		t.Fatalf("expected 1 change, got %v", details["changes"])
	}
	c := changes[0].(map[string]interface{})
	if c["path"] != "active" || c["old_value"] != true || c["new_value"] != false {
		t.Errorf("unexpected change entry: %v", c)
	}
}

// TestPatchUser_UnknownPath_AuditsNoop verifies that an IdP pushing an
// attribute we don't handle (e.g. "phoneNumbers.work") succeeds as an audited
// no-op — not a silent drop. The aggregate PATCH audit row must carry an
// "<unsupported>" breadcrumb so operators can grep for IdP misconfiguration.
func TestPatchUser_UnknownPath_AuditsNoop(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	uid := seedUser(t, db, "erin")

	body := models.SCIMPatchRequest{
		Schemas: []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		Operations: []models.SCIMPatchOp{
			{Op: "replace", Path: "phoneNumbers.work", Value: "+1-555-0100"},
		},
	}
	req := setPathValue(scimReq(http.MethodPatch, "/scim/v2/Users/"+strconv.Itoa(uid), body), "id", strconv.Itoa(uid))
	rec := httptest.NewRecorder()
	h.PatchUser(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	_ = waitForAuditCount(t, db, "scim.user.update", 1)
	details := fetchAuditDetails(t, db, "scim.user.update")
	changes, ok := details["changes"].([]interface{})
	if !ok || len(changes) != 1 {
		t.Fatalf("expected 1 breadcrumb change, got %v", details["changes"])
	}
	c := changes[0].(map[string]interface{})
	if c["new_value"] != "<unsupported>" {
		t.Errorf("expected breadcrumb new_value=<unsupported>, got %v", c["new_value"])
	}
	if c["path"] != "phoneNumbers.work" {
		t.Errorf("expected breadcrumb path to preserve original op.Path, got %v", c["path"])
	}
}

// ---- Member insert failure: success flag reflects DB error ----

func TestCreateGroup_MemberInsertFailure_AuditsSuccessFalse(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	body := models.SCIMGroup{
		DisplayName: "ghosts",
		Members:     []models.SCIMGroupMember{{Value: "99999"}}, // no such user
	}
	rec := httptest.NewRecorder()
	h.CreateGroup(rec, scimReq(http.MethodPost, "/scim/v2/Groups", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	// One add_member row was emitted, and its success flag should be false.
	_ = waitForAuditCount(t, db, "scim.group.add_member", 1)
	var success bool
	var errMsg *string
	err := db.QueryRow(`
		SELECT success, error_message FROM audit_logs
		WHERE action_type = 'scim.group.add_member' ORDER BY id DESC LIMIT 1
	`).Scan(&success, &errMsg)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	if success {
		t.Errorf("expected success=false for failed FK insert")
	}
	if errMsg == nil || *errMsg == "" {
		t.Errorf("expected non-empty error_message, got %v", errMsg)
	}
}

// ---- Agent-impact alerting ----

// seedAgent inserts an agent user owned by ownerID and returns its ID.
func seedAgent(t *testing.T, db database.Database, ownerID int, username string) int {
	t.Helper()
	id := testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, is_agent, agent_owner_user_id)
		VALUES (?, ?, 'SCIM', 'Agent', true, ?)
	`, username+"@agents.local", username, ownerID)
	return int(id)
}

// seedAdmin creates an active user with the 'system.admin' permission so the
// cascade notification has a recipient to land on.
func seedAdmin(t *testing.T, db database.Database, username string) int {
	t.Helper()
	id := seedUser(t, db, username)
	if _, err := db.Exec(`
		INSERT INTO user_global_permissions (user_id, permission_id)
		SELECT ?, id FROM permissions WHERE permission_key = 'system.admin'
	`, id); err != nil {
		t.Fatalf("grant admin to %s: %v", username, err)
	}
	return id
}

func TestDeleteUser_AgentOwner_CascadesAndNotifies(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	adminID := seedAdmin(t, db, "rootadmin")
	ownerID := seedUser(t, db, "owner")
	bot1 := seedAgent(t, db, ownerID, "bot1")
	bot2 := seedAgent(t, db, ownerID, "bot2")
	// One api_token on the owner, one on an agent — both should be revoked.
	if _, err := db.Exec(`
		INSERT INTO api_tokens (user_id, name, token_hash, token_prefix)
		VALUES (?, 'ci', ?, 'pre-a'), (?, 'bot-tok', ?, 'pre-b')
	`, ownerID, "hash-a", bot1, "hash-b"); err != nil {
		t.Fatalf("seed api_tokens: %v", err)
	}

	req := setPathValue(scimReq(http.MethodDelete, "/scim/v2/Users/"+strconv.Itoa(ownerID), nil), "id", strconv.Itoa(ownerID))
	rec := httptest.NewRecorder()
	h.DeleteUser(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	// Agents must be flipped inactive by the cascade (this is the "immediate
	// offboarding" invariant that prevents orphaned agent credentials).
	var bot1Active, bot2Active bool
	_ = db.QueryRow(`SELECT is_active FROM users WHERE id = ?`, bot1).Scan(&bot1Active)
	_ = db.QueryRow(`SELECT is_active FROM users WHERE id = ?`, bot2).Scan(&bot2Active)
	if bot1Active || bot2Active {
		t.Errorf("agents should be inactive after cascade: bot1=%v bot2=%v", bot1Active, bot2Active)
	}
	// api_tokens should be hard-deleted (no is_active column to flip).
	var tokenCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE user_id IN (?, ?, ?)`, ownerID, bot1, bot2).Scan(&tokenCount)
	if tokenCount != 0 {
		t.Errorf("api_tokens should be revoked, got %d remaining", tokenCount)
	}

	// Aggregate audit row summarizes the cascade.
	if got := waitForAuditCount(t, db, "scim.user.agent_impact", 1); got != 1 {
		t.Fatalf("agent_impact rows: got %d want 1", got)
	}
	details := fetchAuditDetails(t, db, "scim.user.agent_impact")
	if details["trigger"] != "scim_delete" {
		t.Errorf("trigger: got %v want scim_delete", details["trigger"])
	}
	agents, _ := details["deactivated_agent_ids"].([]interface{})
	if len(agents) != 2 {
		t.Errorf("deactivated_agent_ids: got %v want len 2", agents)
	}
	if n, _ := details["revoked_api_tokens"].(float64); int(n) != 2 {
		t.Errorf("revoked_api_tokens: got %v want 2", details["revoked_api_tokens"])
	}

	// Per-agent and per-token audit rows so security can reconstruct.
	if got := waitForAuditCount(t, db, "agent.deactivate", 2); got != 2 {
		t.Errorf("agent.deactivate rows: got %d want 2", got)
	}
	if got := waitForAuditCount(t, db, "api_token.auto_revoke", 2); got != 2 {
		t.Errorf("api_token.auto_revoke rows: got %d want 2", got)
	}

	// Baked-in admin notification landed on the admin row we seeded.
	var notifTitle, notifType string
	var notifMeta *string
	err := db.QueryRow(`
		SELECT title, type, metadata FROM notifications
		WHERE user_id = ? ORDER BY id DESC LIMIT 1
	`, adminID).Scan(&notifTitle, &notifType, &notifMeta)
	if err != nil {
		t.Fatalf("fetch admin notification: %v", err)
	}
	if notifType != "warning" {
		t.Errorf("notification type: got %q want warning", notifType)
	}
	if !strings.Contains(notifTitle, "SCIM offboarding") {
		t.Errorf("notification title: got %q", notifTitle)
	}
	if notifMeta == nil {
		t.Errorf("notification metadata missing")
	}
}

func TestDeleteUser_NoAgents_NoCascadeOrNotification(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	_ = seedAdmin(t, db, "rootadmin")
	uid := seedUser(t, db, "loneoak")

	req := setPathValue(scimReq(http.MethodDelete, "/scim/v2/Users/"+strconv.Itoa(uid), nil), "id", strconv.Itoa(uid))
	rec := httptest.NewRecorder()
	h.DeleteUser(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusNoContent)
	}

	// Nothing owned by this user — no aggregate audit row, no admin notification.
	<-time.After(100 * time.Millisecond)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action_type = 'scim.user.agent_impact'`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("unexpected agent_impact rows: %d", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM notifications`).Scan(&n); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	if n != 0 {
		t.Errorf("unexpected notifications: %d", n)
	}
}

func TestPatchUser_ActiveFalse_WithAgents_CascadesAndNotifies(t *testing.T) {
	h, db := newSCIMTestHandler(t)
	adminID := seedAdmin(t, db, "rootadmin")
	ownerID := seedUser(t, db, "owner2")
	botID := seedAgent(t, db, ownerID, "bot3")

	body := models.SCIMPatchRequest{
		Schemas: []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		Operations: []models.SCIMPatchOp{
			{Op: "replace", Path: "active", Value: false},
		},
	}
	req := setPathValue(scimReq(http.MethodPatch, "/scim/v2/Users/"+strconv.Itoa(ownerID), body), "id", strconv.Itoa(ownerID))
	rec := httptest.NewRecorder()
	h.PatchUser(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d — body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	// Agent cascaded inactive.
	var botActive bool
	_ = db.QueryRow(`SELECT is_active FROM users WHERE id = ?`, botID).Scan(&botActive)
	if botActive {
		t.Errorf("agent should be inactive after PATCH active=false cascade")
	}

	if got := waitForAuditCount(t, db, "scim.user.agent_impact", 1); got != 1 {
		t.Errorf("agent_impact rows: got %d want 1", got)
	}
	details := fetchAuditDetails(t, db, "scim.user.agent_impact")
	if details["trigger"] != "scim_patch" {
		t.Errorf("trigger: got %v want scim_patch", details["trigger"])
	}

	var notifCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ?`, adminID).Scan(&notifCount)
	if notifCount != 1 {
		t.Errorf("admin notifications: got %d want 1", notifCount)
	}
}
