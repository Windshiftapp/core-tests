//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

func TestAttachmentThumbnailBackfillRejectsStaleWrites(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	svc := NewAttachmentService(db.Database)
	id, err := svc.CreateRecord(CreateAttachmentParams{
		EntityType: "item", ItemID: 42, Filename: "original.png", OriginalFilename: "original.png",
		FilePath: "original.png", MimeType: "image/png", HasThumbnail: true, ThumbnailPath: "first.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetThumbnail(int(id), "second.jpg"); err == nil {
		t.Error("backfill reported success after another worker saved a thumbnail")
	}
	if details, err := svc.GetAttachmentDetails(int(id)); err != nil || details.ThumbnailPath != "first.jpg" {
		t.Errorf("expected original thumbnail to remain linked: %+v, %v", details, err)
	}
	if _, err := svc.DeleteRecord(int(id)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetThumbnail(int(id), "late.jpg"); err == nil {
		t.Error("backfill reported success after the attachment was deleted")
	}
}
