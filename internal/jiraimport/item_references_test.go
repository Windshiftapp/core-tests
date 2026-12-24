//go:build test

package jiraimport

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/blobstore"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
	"windshift/internal/validation"
)

func TestRewriteIssueURLsKeepsOversizedCommentAndContinues(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	data := db.SeedTestData(t)
	imports := New(db.Database, blobstore.Disabled())
	if err := imports.CreateConnection(NewConnection{ID: "jira", InstanceURL: "https://jira", DeploymentType: "datacenter"}); err != nil {
		t.Fatal(err)
	}
	insertJob(t, db, "job", "jira", "running")
	const source = "https://jira/browse/A-1"
	stamp := time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC)
	itemID, err := factory.NewTestFactory(db.Database).CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID, StatusID: &data.StatusID, CreatorID: &data.UserID,
		Description: "See " + source, UpdatedAt: &stamp,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := imports.RecordMapping("job", "item", "100", "A-1", itemID, nil); err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf("[TEST-1](/workspaces/%d/items/%d)", data.WorkspaceID, itemID)
	comments := services.NewCommentService(db.Database)
	addComment := func(key, text string) int {
		t.Helper()
		result, err := comments.CreateImported(services.CreateCommentParams{
			ItemID: itemID, AuthorID: data.UserID, Content: text, CreatedAt: &stamp,
		})
		if err != nil {
			t.Fatal(err)
		}
		id := int(result.CommentID)
		if err := imports.RecordMapping("job", "comment", key, "A-1", id, nil); err != nil {
			t.Fatal(err)
		}
		return id
	}
	const ending = " — 終"
	tail := " " + strings.Repeat("x", validation.MarkdownMaxBytes-len(link)-len(ending)-1) + ending
	original := source + tail + "!"
	over := addComment("101", original)
	exact := addComment("102", source+tail)

	changed, err := imports.RewriteIssueURLs(t.Context(), "job")
	if err != nil {
		t.Fatal(err)
	}
	if changed != 2 {
		t.Errorf("changed %d texts, want the description and the exact-limit comment", changed)
	}
	for id, want := range map[int]string{over: original, exact: link + tail} {
		var got string
		var updated time.Time
		if err := db.QueryRow(`SELECT content, updated_at FROM comments WHERE id = ?`, id).Scan(&got, &updated); err != nil {
			t.Fatal(err)
		}
		if got != want || !updated.Equal(stamp) {
			t.Errorf("comment %d: got %d bytes updated at %v, want %d bytes with original timestamp and intact ending", id, len(got), updated, len(want))
		}
	}
	var description string
	if err := db.QueryRow(`SELECT description FROM items WHERE id = ?`, itemID).Scan(&description); err != nil {
		t.Fatal(err)
	}
	if description != "See "+link {
		t.Errorf("description = %q, want link to %s", description, link)
	}
	if changed, err := imports.RewriteIssueURLs(t.Context(), "job"); err != nil || changed != 0 {
		t.Errorf("repeat rewrite changed %d texts: %v", changed, err)
	}
}
