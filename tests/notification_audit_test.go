package tests

import (
	"fmt"
	"maps"
	"net/http"
	"testing"

	"windshift/internal/models"
)

func notificationAuditFixture(t *testing.T, rules ...models.NotificationEventRule) (*TestServer, int, int, string, string) {
	t.Helper()
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	workspaceID, key := CreateTestWorkspace(t, ts, "Notification audit", shortKey("AUD"))
	userID, username, password := CreateTestUserWithCredentials(t, ts, "notification_member", "notification_member@test.example")
	AssignWorkspaceRole(t, ts, userID, workspaceID, "Editor")
	session := CreateBearerTokenForUser(t, ts, username, password)
	configID := GetDefaultConfigurationSet(t, ts)

	scheme := models.NotificationSetting{Name: "Audit rules", IsActive: true, CreatedBy: 1, EventRules: rules}
	res := MakeAuthRequest(t, ts, http.MethodPost, "/notification-settings", scheme)
	defer res.Body.Close()
	AssertStatusCode(t, res, http.StatusCreated)
	DecodeJSON(t, res, &scheme)
	bind := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/configuration-sets/%d/notification-settings", configID),
		map[string]int{"notification_setting_id": scheme.ID})
	defer bind.Body.Close()
	AssertStatusCode(t, bind, http.StatusCreated)
	item := CreateTestItem(t, ts, workspaceID, "Audit item")
	watch := MakeAuthRequestWithToken(t, ts, session, http.MethodPut, fmt.Sprintf("/v2/items/%d/watch", item), map[string]string{})
	defer watch.Body.Close()
	AssertStatusCode(t, watch, http.StatusOK)
	return ts, workspaceID, item, key, session
}

func auditInbox(t *testing.T, ts *TestServer, session string) []models.Notification {
	t.Helper()
	waitForNotificationLane(t, ts)
	res := MakeAuthRequestWithToken(t, ts, session, http.MethodGet, "/notifications", nil)
	defer res.Body.Close()
	AssertStatusCode(t, res, http.StatusOK)
	var rows []models.Notification
	DecodeJSON(t, res, &rows)
	return rows
}

func TestNotificationAuditCommentMutations(t *testing.T) {
	ts, _, item, key, session := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventCommentCreated, IsEnabled: true, NotifyWatchers: true},
		models.NotificationEventRule{EventType: models.EventCommentUpdated, IsEnabled: true, NotifyWatchers: true,
			MessageTemplate: "{event.type}: {item.key} in {workspace.name} by {user.name}"},
		models.NotificationEventRule{EventType: models.EventCommentDeleted, IsEnabled: true, NotifyWatchers: true},
	)
	for _, private := range []bool{true, false} {
		insert := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/comments", item),
			map[string]any{"content": "A comment", "is_private": private})
		AssertStatusCode(t, insert, http.StatusCreated)
		var comment models.Comment
		DecodeJSON(t, insert, &comment)
		insert.Body.Close()
		path := fmt.Sprintf("/v2/comments/%d", comment.ID)
		for range 2 {
			patch := MakeAuthRequest(t, ts, http.MethodPatch, path, map[string]string{"content": "A changed comment"})
			AssertStatusCode(t, patch, http.StatusOK)
			patch.Body.Close()
		}
		remove := MakeAuthRequest(t, ts, http.MethodDelete, path, nil)
		AssertStatusCode(t, remove, http.StatusNoContent)
		remove.Body.Close()

		rows := auditInbox(t, ts, session)
		if private {
			if len(rows) != 0 {
				t.Fatalf("internal note was broadcast: %+v", rows)
			}
			continue
		}
		messages := make(map[string]int)
		for _, row := range rows {
			messages[row.Message]++
		}
		itemKey := key + "-1"
		expected := map[string]int{
			fmt.Sprintf("New comment added by admin on: %s", itemKey):                  1,
			fmt.Sprintf("comment.updated: %s in Notification audit by admin", itemKey): 1,
			fmt.Sprintf("Comment deleted by admin on: %s", itemKey):                    1,
		}
		if !maps.Equal(messages, expected) {
			t.Fatalf("comment notifications = %v, want %v", messages, expected)
		}
	}
}

func TestNotificationAuditCommentMentionTakesPrecedenceForThatRecipient(t *testing.T) {
	ts, workspaceID, item, _, mentioned := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventCommentCreated, IsEnabled: true, NotifyWatchers: true},
		models.NotificationEventRule{EventType: models.EventCommentUpdated, IsEnabled: true, NotifyWatchers: true},
	)
	_, second := newApprovalInboxMember(t, ts, workspaceID, "second_mention_watcher")
	watch := MakeAuthRequestWithToken(t, ts, second, http.MethodPut, fmt.Sprintf("/v2/items/%d/watch", item), map[string]string{})
	AssertStatusCode(t, watch, http.StatusOK)
	watch.Body.Close()

	check := func(session string, want map[string]int) {
		t.Helper()
		got := make(map[string]int)
		for _, row := range auditInbox(t, ts, session) {
			got[row.Title]++
		}
		if !maps.Equal(got, want) {
			t.Errorf("inbox = %v, want %v", got, want)
		}
	}
	res := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/comments", item),
		map[string]string{"content": "For @notification_member: an update"})
	AssertStatusCode(t, res, http.StatusCreated)
	var comment models.Comment
	DecodeJSON(t, res, &comment)
	res.Body.Close()
	check(mentioned, map[string]int{"You were mentioned": 1})
	check(second, map[string]int{"New Comment Added": 1})

	res = MakeAuthRequest(t, ts, http.MethodPatch, fmt.Sprintf("/v2/comments/%d", comment.ID),
		map[string]string{"content": "For @notification_member and @second_mention_watcher: a follow-up"})
	AssertStatusCode(t, res, http.StatusOK)
	res.Body.Close()
	check(mentioned, map[string]int{"You were mentioned": 1, "Comment Updated": 1})
	check(second, map[string]int{"You were mentioned": 1, "New Comment Added": 1})
}

func TestNotificationAuditPortalCommentDoesNotSilenceMentionedWatcher(t *testing.T) {
	ts, workspace, _, _, mentioned := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventCommentCreated, IsEnabled: true, NotifyWatchers: true},
	)
	_, control := newApprovalInboxMember(t, ts, workspace, "portal_comment_control")
	slug, channel := SetupPortalChannel(t, ts, workspace)
	_, customer := CreatePortalCustomerWithSession(t, ts, channel, "External requester", "comment-requester@example.test")
	item := SubmitPortalRequest(t, ts, slug, customer, "Public reply with a mention")
	for _, session := range []string{mentioned, control} {
		res := MakeAuthRequestWithToken(t, ts, session, http.MethodPut, fmt.Sprintf("/v2/items/%d/watch", item), map[string]string{})
		AssertStatusCode(t, res, http.StatusOK)
		res.Body.Close()
	}
	res := MakePortalRequest(t, ts, customer, http.MethodPost, fmt.Sprintf("/portal/%s/requests/%d/comments", slug, item),
		map[string]string{"content": "Could @notification_member look at this?"})
	AssertStatusCode(t, res, http.StatusCreated)
	res.Body.Close()
	for _, watcher := range []struct{ name, session string }{{"mentioned", mentioned}, {"unmentioned", control}} {
		rows := auditInbox(t, ts, watcher.session)
		if len(rows) != 1 || rows[0].SourceType != models.EventCommentCreated {
			t.Errorf("%s watcher inbox = %+v, want exactly one comment notice", watcher.name, rows)
		}
	}
}

func TestNotificationAuditMentionSurvivesEditByMentionedUser(t *testing.T) {
	ts, _, item, _, member := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventCommentCreated, IsEnabled: true, NotifyWatchers: true},
	)
	edit := func(session, text string) {
		t.Helper()
		res := MakeAuthRequestWithToken(t, ts, session, http.MethodPatch, fmt.Sprintf("/v2/items/%d", item),
			map[string]string{"description": text})
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
	}
	check := func(want int) {
		t.Helper()
		rows := auditInbox(t, ts, member)
		if len(rows) != want {
			t.Fatalf("inbox has %d notices, want %d: %+v", len(rows), want, rows)
		}
		for _, row := range rows {
			if row.Type != "mention" {
				t.Errorf("unexpected notice type %q", row.Type)
			}
		}
	}
	edit(ts.SessionCookie, "For @notification_member: original text")
	check(1)
	edit(member, "For @notification_member: edited by the mentioned user")
	check(1)
	edit(ts.SessionCookie, "For @notification_member: a follow-up")
	check(1)

	edit(member, "The mention is gone")
	check(1)
	edit(ts.SessionCookie, "For @notification_member: a new mention")
	check(2)
}

func TestNotificationAuditPrivateMentionsStayWithinWorkspace(t *testing.T) {
	ts, workspaceID, item, key, session := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventCommentCreated, IsEnabled: true, NotifyWatchers: true},
		models.NotificationEventRule{EventType: models.EventCommentUpdated, IsEnabled: true, NotifyWatchers: true},
	)
	LockDownWorkspace(t, ts, workspaceID)
	otherWorkspace, _ := CreateTestWorkspace(t, ts, "Outside private notes", shortKey("NOP"))
	outsiderID, outsiderUsername, outsiderPassword := CreateTestUserWithCredentials(t, ts, "private_note_outsider", "private_note_outsider@test.example")
	AssignWorkspaceRole(t, ts, outsiderID, otherWorkspace, "Editor")
	outsider := CreateBearerTokenForUser(t, ts, outsiderUsername, outsiderPassword)
	res := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/items/%d/comments", item), map[string]any{
		"content": "Internal note for @" + outsiderUsername, "is_private": true,
	})
	AssertStatusCode(t, res, http.StatusCreated)
	var comment models.Comment
	DecodeJSON(t, res, &comment)
	res.Body.Close()
	res = MakeAuthRequest(t, ts, http.MethodPatch, fmt.Sprintf("/v2/comments/%d", comment.ID), map[string]string{
		"content": "Internal note for @" + outsiderUsername + " and @notification_member",
	})
	AssertStatusCode(t, res, http.StatusOK)
	res.Body.Close()

	rows := auditInbox(t, ts, session)
	want := fmt.Sprintf("Test Admin mentioned you in a comment on Audit item (%s-1)", key)
	if len(rows) != 1 || rows[0].Type != "mention" || rows[0].Message != want {
		t.Fatalf("eligible inbox = %+v, want one direct mention, %q", rows, want)
	}
	if rows := auditInbox(t, ts, outsider); len(rows) != 0 {
		t.Fatalf("ineligible user received an internal note notification: %+v", rows)
	}
	var emailRecipients int
	if err := ts.DB().QueryRow(`SELECT COUNT(*) FROM mention_email_outbox WHERE item_id = ? AND user_id = ?`, item, outsiderID).Scan(&emailRecipients); err != nil {
		t.Fatal(err)
	}
	if emailRecipients != 0 {
		t.Fatal("an email was queued for a user without access to the internal note")
	}
}

func TestNotificationAuditDeleteNotifiesWatchers(t *testing.T) {
	ts, workspaceID, item, key, session := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventItemDeleted, IsEnabled: true, NotifyWatchers: true},
	)
	child := MakeAuthRequest(t, ts, http.MethodPost, "/v2/items", map[string]any{
		"title": "Child to delete", "workspace_id": workspaceID, "parent_id": item,
	})
	AssertStatusCode(t, child, http.StatusCreated)
	var childItem models.Item
	DecodeJSON(t, child, &childItem)
	child.Body.Close()
	watch := MakeAuthRequestWithToken(t, ts, session, http.MethodPut, fmt.Sprintf("/v2/items/%d/watch", childItem.ID), map[string]string{})
	AssertStatusCode(t, watch, http.StatusOK)
	watch.Body.Close()

	res := MakeAuthRequest(t, ts, http.MethodDelete, fmt.Sprintf("/v2/items/%d?cascade=true", item), nil)
	defer res.Body.Close()
	AssertStatusCode(t, res, http.StatusNoContent)
	got := make(map[string]int)
	for _, row := range auditInbox(t, ts, session) {
		if row.Title != "Item Deleted" || row.ActionURL != "" {
			t.Fatalf("expected deletion notice without an item link, got %+v", row)
		}
		got[row.Message]++
	}
	want := map[string]int{"Work item deleted: " + key + "-1": 1, "Work item deleted: " + key + "-2": 1}
	if !maps.Equal(got, want) {
		t.Fatalf("inbox = %v, want one deletion notice for each watched item: %v", got, want)
	}
}

func TestNotificationAuditLinksNotifyTheSourceOrOnlyItem(t *testing.T) {
	ts, workspaceID, watched, _, session := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventItemLinked, IsEnabled: true, NotifyWatchers: true},
		models.NotificationEventRule{EventType: models.EventItemUnlinked, IsEnabled: true, NotifyWatchers: true},
	)
	other := CreateTestItem(t, ts, workspaceID, "Other link endpoint")

	types := MakeAuthRequest(t, ts, http.MethodGet, "/link-types", nil)
	AssertStatusCode(t, types, http.StatusOK)
	var linkTypes []models.LinkType
	DecodeJSON(t, types, &linkTypes)
	types.Body.Close()
	var typeID int
	for _, linkType := range linkTypes {
		if linkType.Name == "Relates to" || len(linkType.AllowedEntityTypes) == 0 {
			typeID = linkType.ID
			break
		}
	}
	if typeID == 0 {
		t.Fatalf("no general link type in %+v", linkTypes)
	}
	linkAndUnlink := func(fromType string, from int, toType string, to int) {
		t.Helper()
		res := MakeAuthRequest(t, ts, http.MethodPost, "/v2/links", models.ItemLink{
			SourceType: fromType, SourceID: from, TargetType: toType, TargetID: to, LinkTypeID: typeID,
		})
		AssertStatusCode(t, res, http.StatusCreated)
		var link models.ItemLink
		DecodeJSON(t, res, &link)
		res.Body.Close()
		res = MakeAuthRequest(t, ts, http.MethodDelete, fmt.Sprintf("/v2/links/%d", link.ID), nil)
		AssertStatusCode(t, res, http.StatusNoContent)
		res.Body.Close()
	}
	linkAndUnlink("item", other, "item", watched)
	if rows := auditInbox(t, ts, session); len(rows) != 0 {
		t.Fatalf("target-only watcher received source-item notifications: %+v", rows)
	}

	linkAndUnlink("item", watched, "item", other)
	page := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/pages", workspaceID),
		map[string]any{"title": "Page link source", "content": "Link source"})
	AssertStatusCode(t, page, http.StatusCreated)
	var pageRecord models.Page
	DecodeJSON(t, page, &pageRecord)
	page.Body.Close()
	linkAndUnlink("page", pageRecord.ID, "item", watched)

	restricted := MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/pages", workspaceID),
		map[string]any{"title": "Restricted linked page", "content": "Not shared with the watcher"})
	AssertStatusCode(t, restricted, http.StatusCreated)
	var restrictedPage models.Page
	DecodeJSON(t, restricted, &restrictedPage)
	restricted.Body.Close()
	inheritance := fmt.Sprintf("/v2/workspaces/%d/pages/%d/inheritance", workspaceID, restrictedPage.ID)
	setInheritance := func(inherit bool) {
		t.Helper()
		res := MakeAuthRequest(t, ts, http.MethodPatch, inheritance, map[string]bool{"inherit_permissions": inherit})
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
	}
	setInheritance(false)
	linkAndUnlink("page", restrictedPage.ID, "item", watched)
	if rows := auditInbox(t, ts, session); len(rows) != 4 {
		t.Fatalf("restricted page was disclosed in link notifications: %+v", rows)
	}
	setInheritance(true)
	got := make(map[string]int)
	for _, row := range auditInbox(t, ts, session) {
		got[row.SourceType+":"+row.ReferencedEntityType]++
	}
	want := map[string]int{"item.linked:item": 1, "item.unlinked:item": 1, "item.linked:page": 1, "item.unlinked:page": 1}
	if !maps.Equal(got, want) {
		t.Fatalf("link notifications = %v, want %v", got, want)
	}
}

func TestNotificationAuditComprehensiveMigrationUsesNewRules(t *testing.T) {
	ts, workspaceID, item, _, session := notificationAuditFixture(t,
		models.NotificationEventRule{EventType: models.EventItemUpdated, IsEnabled: true, NotifyWatchers: true, MessageTemplate: "Original scheme"},
	)
	edit := func(title string) {
		t.Helper()
		res := MakeAuthRequest(t, ts, http.MethodPatch, fmt.Sprintf("/v2/items/%d", item), map[string]string{"title": title})
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
	}
	edit("Before migration")
	if rows := auditInbox(t, ts, session); len(rows) != 1 || rows[0].Message != "Original scheme" {
		t.Fatalf("inbox before migration = %+v, want one delivery from the original scheme", rows)
	}

	set := MakeAuthRequest(t, ts, http.MethodPost, "/v2/configuration-sets", map[string]string{"name": "Migration notification target"})
	defer set.Body.Close()
	AssertStatusCode(t, set, http.StatusCreated)
	var created struct {
		ConfigurationSet struct{ ID int } `json:"configuration_set"`
	}
	DecodeJSON(t, set, &created)
	scheme := models.NotificationSetting{Name: "Replacement scheme", IsActive: true, CreatedBy: 1, EventRules: []models.NotificationEventRule{
		{EventType: models.EventItemUpdated, IsEnabled: true, NotifyWatchers: true, MessageTemplate: "Replacement scheme"},
	}}
	res := MakeAuthRequest(t, ts, http.MethodPost, "/notification-settings", scheme)
	AssertStatusCode(t, res, http.StatusCreated)
	DecodeJSON(t, res, &scheme)
	res.Body.Close()
	res = MakeAuthRequest(t, ts, http.MethodPost, fmt.Sprintf("/configuration-sets/%d/notification-settings", created.ConfigurationSet.ID),
		map[string]int{"notification_setting_id": scheme.ID})
	AssertStatusCode(t, res, http.StatusCreated)
	res.Body.Close()

	res = MakeAuthRequest(t, ts, http.MethodPost, "/configuration-sets/execute-comprehensive-migration",
		models.ComprehensiveMigrationRequest{NewConfigurationSetID: created.ConfigurationSet.ID, WorkspaceIDs: []int{workspaceID}, AttachAfterMigration: true})
	AssertStatusCode(t, res, http.StatusOK)
	res.Body.Close()
	edit("After migration")
	got := make(map[string]int)
	for _, row := range auditInbox(t, ts, session) {
		got[row.Message]++
	}
	if want := (map[string]int{"Original scheme": 1, "Replacement scheme": 1}); !maps.Equal(got, want) {
		t.Fatalf("inbox after migration = %v, want %v", got, want)
	}
}

func TestNotificationAuditRejectsInvalidRules(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	for _, events := range [][]string{{""}, {"not.a.real.event"}, {"mention.created"}, {"item.updated", "item.updated"}} {
		t.Run(fmt.Sprint(events), func(t *testing.T) {
			scheme := models.NotificationSetting{Name: "Invalid rules", IsActive: true, CreatedBy: 1}
			for _, event := range events {
				scheme.EventRules = append(scheme.EventRules, models.NotificationEventRule{EventType: event, IsEnabled: true})
			}
			res := MakeAuthRequest(t, ts, http.MethodPost, "/notification-settings", scheme)
			defer res.Body.Close()
			AssertStatusCode(t, res, http.StatusBadRequest)
		})
	}
	available := MakeAuthRequest(t, ts, http.MethodGet, "/notification-settings/available-events", nil)
	defer available.Body.Close()
	AssertStatusCode(t, available, http.StatusOK)
	var events []models.NotificationEvent
	DecodeJSON(t, available, &events)
	for _, event := range events {
		if event.Type == models.EventMention {
			t.Fatalf("direct mentions are advertised as a configurable rule: %+v", event)
		}
	}
}

func TestNotificationAuditInitialDescriptionMention(t *testing.T) {
	ts, _ := StartIsolatedTestServer(t, GetDBType())
	CreateBearerToken(t, ts)
	ws, key := CreateTestWorkspace(t, ts, "Initial mentions", shortKey("NTM"))
	id, username, password := CreateTestUserWithCredentials(t, ts, "initial_mention", "initial_mention@test.example")
	AssignWorkspaceRole(t, ts, id, ws, "Editor")
	session := CreateBearerTokenForUser(t, ts, username, password)
	taskType := GetItemTypes(t, ts, GetDefaultConfigurationSet(t, ts))["Task"]
	res := MakeAuthRequest(t, ts, http.MethodPost, "/v2/items", map[string]any{
		"title": "Initial mention", "description": "Hello @" + username, "workspace_id": ws, "item_type_id": taskType,
	})
	defer res.Body.Close()
	AssertStatusCode(t, res, http.StatusCreated)
	var item models.Item
	DecodeJSON(t, res, &item)
	assertInbox := func() {
		t.Helper()
		res := MakeAuthRequestWithToken(t, ts, session, http.MethodGet, "/notifications", nil)
		defer res.Body.Close()
		AssertStatusCode(t, res, http.StatusOK)
		var rows []models.Notification
		DecodeJSON(t, res, &rows)
		want := fmt.Sprintf("Test Admin mentioned you in the description on Initial mention (%s-%d)", key, item.WorkspaceItemNumber)
		if len(rows) != 1 || rows[0].Type != "mention" || rows[0].Message != want {
			t.Fatalf("inbox = %+v, want one direct mention with message %q", rows, want)
		}
	}
	waitForNotificationLane(t, ts)
	assertInbox()
	edit := MakeAuthRequest(t, ts, http.MethodPatch, fmt.Sprintf("/v2/items/%d", item.ID), map[string]any{"title": "Renamed"})
	defer edit.Body.Close()
	AssertStatusCode(t, edit, http.StatusOK)
	waitForNotificationLane(t, ts)
	assertInbox()
}
