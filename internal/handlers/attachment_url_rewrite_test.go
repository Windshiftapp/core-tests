//go:build test

package handlers

import "testing"

// Attachment URL rewriting is shared by the standalone board, the embedded
// portal board and any other surface that maps stored attachment URLs to a
// download route (WI-2343). Content may carry a bare root-relative path or a
// deployment-context-prefixed path; both must map to the target prefix exactly
// once.
func TestRewriteAttachmentURLsHandlesBareAndContextPrefixedForms(t *testing.T) {
	content := "![a](/api/attachments/1/download) and ![b](/windshift/api/attachments/2/download)"
	got := rewriteAttachmentURLs(content, "/windshift", "/api/public/board/support/attachments/")
	want := "![a](/api/public/board/support/attachments/1/download) and ![b](/api/public/board/support/attachments/2/download)"
	if got != want {
		t.Fatalf("rewriteAttachmentURLs = %q, want %q", got, want)
	}
}

func TestRewriteAttachmentURLsWithoutContextPrefix(t *testing.T) {
	got := rewriteAttachmentURLs("x /api/attachments/9/download", "", "/api/public/board/s/attachments/")
	want := "x /api/public/board/s/attachments/9/download"
	if got != want {
		t.Fatalf("rewriteAttachmentURLs = %q, want %q", got, want)
	}
}
