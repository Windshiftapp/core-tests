//go:build test

package handlers

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/jira"
	"windshift/internal/testutils"
)

type jiraImageClient struct {
	jira.Client
	data []byte
}

func (c *jiraImageClient) DownloadAttachment(context.Context, string, string) (io.ReadCloser, string, error) {
	return io.NopCloser(bytes.NewReader(c.data)), "image/png", nil
}

func jiraImageFixture(t *testing.T) (*testutils.TestDB, *JiraImportHandler, *jiraImageClient, string) {
	t.Helper()
	db := testutils.CreateTestDB(t, true)
	insertJiraImportConnection(t, db, "conn")
	insertJiraImportJob(t, db, "job", "conn", "running", []string{"APP"})
	root := t.TempDir()
	h := NewJiraImportHandler(db.Database, "jira-thumbnail-test-secret", "", blobstore.NewLocal(root)).WithImportConcurrency(2)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 400, 200))); err != nil {
		t.Fatal(err)
	}
	return db, h, &jiraImageClient{data: data.Bytes()}, root
}

func assertJiraImagePair(t *testing.T, db *testutils.TestDB, root string, original []byte) (int, string) {
	t.Helper()
	var id int
	var path, preview string
	if err := db.QueryRow(`SELECT id, file_path, thumbnail_path FROM attachments WHERE has_thumbnail = true`).Scan(&id, &path, &preview); err != nil {
		t.Fatalf("load attachment with thumbnail: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("missing or changed original: %v", err)
	}
	data, err := os.ReadFile(preview)
	if err != nil {
		t.Fatal(err)
	}
	if img, err := jpeg.Decode(bytes.NewReader(data)); err != nil || img.Bounds() != image.Rect(0, 0, 200, 100) {
		t.Fatalf("expected a 200x100 JPEG thumbnail: %v", err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 2 {
		t.Fatalf("expected only the recorded original and thumbnail, got %v: %v", files, err)
	}
	return id, preview
}

func TestJiraAttachmentInsertFailureRemovesOnlyUnrecordedFiles(t *testing.T) {
	t.Parallel()
	db, h, client, root := jiraImageFixture(t)
	issue := attachmentConcurrencyIssue(2)
	issue.Fields.Attachment[0].Author = &jira.JiraUser{AccountID: "deleted"}
	progress := &ImportProgress{}
	refs, err := h.importAttachments(t.Context(), "job", 42, &issue, map[string]int{"deleted": -1}, client, nil, progress, false)
	if err != nil || progress.FailedAttachments != 1 || progress.ImportedAttachments != 1 {
		t.Fatalf("expected one rejected uploader and one successful import: %+v, %v", progress, err)
	}
	id, _ := assertJiraImagePair(t, db, root, client.data)
	if len(refs) != 1 || refs["attachment-1"].ID != id {
		t.Fatalf("unexpected media references: %v", refs)
	}
}

func TestJiraAttachmentMappingFailureCleansPendingDownloads(t *testing.T) {
	t.Parallel()
	db, h, client, root := jiraImageFixture(t)
	installJiraMappingInsertFailure(t, db)
	issue := attachmentConcurrencyIssue(3)
	_, err := h.importAttachments(t.Context(), "job", 42, &issue, nil, client, nil, &ImportProgress{}, false)
	if err == nil || !strings.Contains(err.Error(), "injected Jira mapping failure") {
		t.Fatalf("expected mapping failure, got %v", err)
	}
	assertJiraImagePair(t, db, root, client.data)
}

func TestJiraAttachmentReimportBackfillsMissingThumbnail(t *testing.T) {
	t.Parallel()
	db, h, client, root := jiraImageFixture(t)
	issue := attachmentConcurrencyIssue(1)
	if _, err := h.importAttachments(t.Context(), "job", 42, &issue, nil, client, nil, &ImportProgress{}, false); err != nil {
		t.Fatal(err)
	}
	id, preview := assertJiraImagePair(t, db, root, client.data)
	// Simulate an attachment imported before Jira previews were persisted.
	if _, err := db.ExecWrite(`UPDATE attachments SET has_thumbnail = false, thumbnail_path = NULL WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(preview); err != nil {
		t.Fatal(err)
	}
	insertJiraImportJob(t, db, "repeat", "conn", "running", []string{"APP"})
	offline := &failingAttachmentClient{err: io.ErrUnexpectedEOF}
	refs, err := h.importAttachments(t.Context(), "repeat", 42, &issue, nil, offline, nil, &ImportProgress{}, false)
	if err != nil || refs["attachment-0"].ID != id {
		t.Fatalf("expected reuse of attachment %d, got %v: %v", id, refs, err)
	}
	assertJiraImagePair(t, db, root, client.data)
}

func TestJiraAttachmentInvalidImageKeepsOriginal(t *testing.T) {
	t.Parallel()
	db, h, client, root := jiraImageFixture(t)
	client.data = client.data[:8]
	issue := attachmentConcurrencyIssue(1)
	refs, err := h.importAttachments(t.Context(), "job", 42, &issue, nil, client, nil, &ImportProgress{}, false)
	if err != nil || refs["attachment-0"].MimeType != "image/png" {
		t.Fatalf("expected an imported PNG, got %v: %v", refs, err)
	}
	var path string
	if err := db.QueryRow(`SELECT file_path FROM attachments WHERE has_thumbnail = false AND COALESCE(thumbnail_path, '') = ''`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, client.data) {
		t.Fatalf("missing or changed original: %v", err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 {
		t.Fatalf("expected only the original, got %v: %v", files, err)
	}
}
