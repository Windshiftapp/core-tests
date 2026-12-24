//go:build test

package webhook

import (
	"encoding/json"
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestWebhookScopeMigration(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	const events = `"webhook_auto_trigger":true,"webhook_subscribed_events":["item.created"]`
	removed := insertWebhookChannel(t, db, `{`+events+`,"webhook_scope_type":"collections","webhook_collection_ids":[2],"webhook_workspace_ids":[7],"plugin_extra":{"key":"value"}}`)
	selected := insertWebhookChannel(t, db, `{`+events+`,"webhook_scope_type":"workspaces","webhook_workspace_ids":[7]}`)
	all := insertWebhookChannel(t, db, `{`+events+`,"webhook_scope_type":"all"}`)
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = '20261216_remove_webhook_collection_scope'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := db.QueryRow(`SELECT config FROM channels WHERE id = ?`, removed).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"webhook_scope_type": "workspaces", "webhook_workspace_ids": []any{},
		"webhook_auto_trigger": true, "webhook_subscribed_events": []any{"item.created"},
		"plugin_extra": map[string]any{"key": "value"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated webhook = %v, want %v", got, want)
	}

	insertWebhookChannel(t, db, `{`+events+`,"webhook_scope_type":"unknown","webhook_workspace_ids":[7]}`)
	sender := NewWebhookSender(db)
	defer shutdownWebhookSender(t, sender)
	for workspaceID, expected := range map[int]map[int]bool{
		7: {selected: true, all: true},
		8: {all: true},
	} {
		hooks, err := sender.GetMatchingWebhooks(t.Context(), "item.created", &models.Item{WorkspaceID: workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		ids := make(map[int]bool)
		for _, hook := range hooks {
			ids[hook.ChannelID] = true
		}
		if !reflect.DeepEqual(ids, expected) {
			t.Errorf("workspace %d: matching hooks = %v, want %v", workspaceID, ids, expected)
		}
	}
}
