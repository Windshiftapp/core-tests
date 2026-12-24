//go:build test

package scheduler

import (
	"context"
	"strings"
	"sync"
	"testing"

	"windshift/internal/database"
	"windshift/internal/llm"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

// echoBriefingClient records every user prompt and echoes it back as the
// briefing body, so the stored content is a faithful copy of the prompt the
// scheduler built for that user.
type echoBriefingClient struct {
	mu      sync.Mutex
	prompts []string
}

func (c *echoBriefingClient) Complete(_ context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
	var userPrompt string
	for _, message := range req.Messages {
		if message.Role == "user" {
			userPrompt = message.Content
		}
	}
	c.mu.Lock()
	c.prompts = append(c.prompts, userPrompt)
	c.mu.Unlock()
	return &llm.CompletionResponse{
		Choices: []llm.Choice{{Message: llm.Message{Role: "assistant", Content: userPrompt}}},
	}, nil
}

func (c *echoBriefingClient) Health(context.Context) error { return nil }
func (c *echoBriefingClient) Available() bool              { return true }

func insertBriefingTestUser(t *testing.T, db database.Database, email, username, firstName string) int {
	t.Helper()
	return testutils.InsertID(t, db, `
		INSERT INTO users(email, username, first_name, last_name, is_active)
		VALUES (?, ?, ?, 'User', true)`, email, username, firstName)
}

func grantBriefingSystemAdmin(t *testing.T, db database.Database, userID int) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO user_global_permissions(user_id, permission_id)
		SELECT ?, id FROM permissions WHERE permission_key = 'system.admin'`, userID); err != nil {
		t.Fatalf("grant system admin to %d: %v", userID, err)
	}
}

func insertBriefingItem(t *testing.T, db database.Database, workspaceID, assigneeID int, title string) int {
	t.Helper()
	id, err := services.CreateItem(db, services.ItemCreationParams{
		WorkspaceID: workspaceID, AssigneeID: &assigneeID, Title: title,
	})
	if err != nil {
		t.Fatalf("create briefing item %q: %v", title, err)
	}
	return int(id)
}

func briefingContentFor(t *testing.T, db database.Database, userID int) string {
	t.Helper()
	var content string
	if err := db.QueryRow(`SELECT content FROM daily_briefings WHERE user_id = ?`, userID).Scan(&content); err != nil {
		t.Fatalf("load briefing for user %d: %v", userID, err)
	}
	return content
}

// TestBriefingSchedulerBuildsPerUserPrompts pins that two users with distinct
// work receive distinct briefings. Each user gets a personal workspace holding
// exactly one item, so the only way both stored briefings can be identical is a
// shared/incorrectly-scoped prompt or storage key.
func TestBriefingSchedulerBuildsPerUserPrompts(t *testing.T) {
	client := &echoBriefingClient{}
	scheduler, db := newBriefingSchedulerForTest(t, client)

	userA := insertBriefingTestUser(t, db, "alice@example.test", "alice", "Alice")
	userB := insertBriefingTestUser(t, db, "bob@example.test", "bob", "Bob")

	wsA := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, owner_id, active)
		VALUES ('Alice Personal', 'ALI', true, ?, true)`, userA)
	wsB := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, owner_id, active)
		VALUES ('Bob Personal', 'BOB', true, ?, true)`, userB)

	insertBriefingItem(t, db, wsA, userA, "Alice Only Item")
	insertBriefingItem(t, db, wsB, userB, "Bob Only Item")

	scheduler.generateAllBriefings(make(chan struct{}))

	contentA := briefingContentFor(t, db, userA)
	contentB := briefingContentFor(t, db, userB)

	if !strings.Contains(contentA, "Alice Only Item") {
		t.Fatalf("Alice's briefing does not contain her item:\n%s", contentA)
	}
	if strings.Contains(contentA, "Bob Only Item") {
		t.Fatalf("Alice's briefing leaked Bob's item:\n%s", contentA)
	}
	if !strings.Contains(contentB, "Bob Only Item") {
		t.Fatalf("Bob's briefing does not contain his item:\n%s", contentB)
	}
	if strings.Contains(contentB, "Alice Only Item") {
		t.Fatalf("Bob's briefing leaked Alice's item:\n%s", contentB)
	}
	if contentA == contentB {
		t.Fatalf("both users received identical briefings:\n%s", contentA)
	}
}

// TestBriefingSchedulerScopesRecentActivityToTheUser pins that a user with no
// assigned items does not receive a briefing built from another user's
// workspace activity. Three people in one workspace reporting "the same
// briefing" is exactly this shape: the per-user open-items block is empty and
// a workspace-wide recent-activity feed would be the only context.
func TestBriefingSchedulerScopesRecentActivityToTheUser(t *testing.T) {
	client := &echoBriefingClient{}
	scheduler, db := newBriefingSchedulerForTest(t, client)

	owner := insertBriefingTestUser(t, db, "owner@example.test", "owner", "Owner")
	bystander := insertBriefingTestUser(t, db, "bystander@example.test", "bystander", "Bystander")
	grantBriefingSystemAdmin(t, db, owner)
	grantBriefingSystemAdmin(t, db, bystander)

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, active)
		VALUES ('Shared Delivery', 'SHR', false, true)`)

	itemID := insertBriefingItem(t, db, workspaceID, owner, "Owner Only Item")

	// A recent change on the owner's item. The bystander has no involvement
	// with it, so a per-user briefing has nothing to recap for them.
	if _, err := db.Exec(`
		INSERT INTO item_history(item_id, user_id, changed_at, field_name, old_value, new_value)
		VALUES (?, ?, CURRENT_TIMESTAMP, 'title', 'Old Title', 'Owner Only Item')`, itemID, owner); err != nil {
		t.Fatalf("seed item history: %v", err)
	}

	scheduler.generateAllBriefings(make(chan struct{}))

	ownerContent := briefingContentFor(t, db, owner)
	if !strings.Contains(ownerContent, "Owner Only Item") {
		t.Fatalf("owner's briefing is missing the change on their own item:\n%s", ownerContent)
	}

	bystanderContent := briefingContentFor(t, db, bystander)
	if strings.Contains(bystanderContent, "Owner Only Item") {
		t.Fatalf("bystander's briefing recaps another user's workspace activity:\n%s", bystanderContent)
	}
}

// TestBriefingSchedulerDoesNotLeakSharedWorkspaceItems is the case a
// personal-workspace-only test cannot see: two users with item.view on the same
// workspace, each with their own assigned item. A per-user prompt must show
// each user only their own item even though the workspace (and therefore the
// recent-activity context) is shared.
func TestBriefingSchedulerDoesNotLeakSharedWorkspaceItems(t *testing.T) {
	client := &echoBriefingClient{}
	scheduler, db := newBriefingSchedulerForTest(t, client)

	userA := insertBriefingTestUser(t, db, "carol@example.test", "carol", "Carol")
	userB := insertBriefingTestUser(t, db, "dave@example.test", "dave", "Dave")
	grantBriefingSystemAdmin(t, db, userA)
	grantBriefingSystemAdmin(t, db, userB)

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces(name, key, is_personal, active)
		VALUES ('Shared Delivery', 'SHR', false, true)`)

	insertBriefingItem(t, db, workspaceID, userA, "Carol Assigned Item")
	insertBriefingItem(t, db, workspaceID, userB, "Dave Assigned Item")

	scheduler.generateAllBriefings(make(chan struct{}))

	contentA := briefingContentFor(t, db, userA)
	contentB := briefingContentFor(t, db, userB)

	if !strings.Contains(contentA, "Carol Assigned Item") {
		t.Fatalf("Carol's briefing does not contain her item:\n%s", contentA)
	}
	if strings.Contains(contentA, "Dave Assigned Item") {
		t.Fatalf("Carol's briefing leaked Dave's item:\n%s", contentA)
	}
	if !strings.Contains(contentB, "Dave Assigned Item") {
		t.Fatalf("Dave's briefing does not contain his item:\n%s", contentB)
	}
	if strings.Contains(contentB, "Carol Assigned Item") {
		t.Fatalf("Dave's briefing leaked Carol's item:\n%s", contentB)
	}
}
