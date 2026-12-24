package tests

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"windshift/internal/operatorcontrols"
	"windshift/internal/server"
)

// setAttachmentMaxFileSize overrides the system-wide per-file attachment limit.
func setAttachmentMaxFileSize(t *testing.T, ts *TestServer, maxBytes int64) {
	t.Helper()
	if _, err := ts.DB().ExecWrite(
		`UPDATE attachment_settings SET max_file_size = ?, enabled = true`,
		maxBytes,
	); err != nil {
		t.Fatalf("set attachment max_file_size: %v", err)
	}
}

// makeSessionMultipartRequest posts a multipart form with the cookie-auth
// session used by the legacy /api/attachments/upload surface.
func makeSessionMultipartRequest(t *testing.T, ts *TestServer, path string, fields map[string]string, filename string, data []byte) *http.Response {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatalf("write multipart field: %v", err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart body: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, ts.APIBase+path, &body)
	if err != nil {
		t.Fatalf("create multipart request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Cookie", ts.SessionCookie)
	response, err := testHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("send multipart request: %v", err)
	}
	return response
}

func createAttachmentLimitPage(t *testing.T, server *TestServer, workspaceID int) int {
	t.Helper()
	createPage := MakeAuthRequest(t, server, http.MethodPost,
		fmt.Sprintf("/workspaces/%d/pages", workspaceID), map[string]any{"title": "Attachment limit page", "content": "body"})
	defer createPage.Body.Close()
	AssertStatusCode(t, createPage, http.StatusCreated)
	var page map[string]any
	DecodeJSON(t, createPage, &page)
	return ExtractIDFromResponse(t, page)
}

// WI-2364: single-file uploads must honor the effective attachment setting even
// when it is above the old hardcoded 32 MiB request cap. The v2 item route
// already did; the page, generic, and portal routes must too.
func TestAttachmentUploadLimitAboveLegacy32MiB(t *testing.T) {
	server, _ := StartTestServerWithConfig(t, GetDBType(), nil)
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Attachment upload limit", shortKey("AUL"))
	itemID := CreateTestItem(t, server, workspaceID, "Large attachment item")
	pageID := createAttachmentLimitPage(t, server, workspaceID)

	// 33 MiB sits above the removed 32 MiB cap and exactly at the effective
	// limit, so the same payload proves both acceptance paths.
	const limit = int64(33 << 20)
	setAttachmentMaxFileSize(t, server, limit)
	payload := make([]byte, limit)

	t.Run("v2 item accepts a file above the old 32 MiB cap", func(t *testing.T) {
		response := makeBearerMultipartRequest(t, server,
			fmt.Sprintf("/rest/api/v2/items/%d/attachments", itemID), nil, "large.bin", payload)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
	})

	t.Run("v2 page accepts a file above the old 32 MiB cap", func(t *testing.T) {
		response := makeBearerMultipartRequest(t, server,
			fmt.Sprintf("/rest/api/v2/workspaces/%d/pages/%d/attachments", workspaceID, pageID), nil, "large.bin", payload)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
	})

	t.Run("generic upload accepts a file above the old 32 MiB cap", func(t *testing.T) {
		response := makeSessionMultipartRequest(t, server, "/attachments/upload",
			map[string]string{"entity_type": "item", "entity_id": fmt.Sprintf("%d", itemID)}, "large.bin", payload)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusOK)
	})

	t.Run("v2 page rejects one byte over the effective limit without storing", func(t *testing.T) {
		var before int
		if err := server.DB().QueryRow(
			`SELECT COUNT(*) FROM attachments WHERE entity_type = 'page' AND item_id = ?`, pageID,
		).Scan(&before); err != nil {
			t.Fatalf("count page attachments: %v", err)
		}

		over := make([]byte, limit+1)
		response := makeBearerMultipartRequest(t, server,
			fmt.Sprintf("/rest/api/v2/workspaces/%d/pages/%d/attachments", workspaceID, pageID), nil, "too-big.bin", over)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusRequestEntityTooLarge)

		var after int
		if err := server.DB().QueryRow(
			`SELECT COUNT(*) FROM attachments WHERE entity_type = 'page' AND item_id = ?`, pageID,
		).Scan(&after); err != nil {
			t.Fatalf("count page attachments: %v", err)
		}
		if after != before {
			t.Fatalf("page attachments changed from %d to %d after an over-limit upload", before, after)
		}
	})
}

// WI-2364: the operator ceiling must clamp the effective per-file limit below
// the configured value, and the request body cap must follow it.
func TestAttachmentUploadHonorsOperatorCeiling(t *testing.T) {
	const ceiling = int64(1 << 20)
	server, _ := StartTestServerWithConfig(t, GetDBType(), func(cfg *server.Config) {
		cfg.OperatorPolicy = operatorcontrols.Policy{Limits: operatorcontrols.Limits{AttachmentBytes: ceiling}}
	})
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Attachment ceiling", shortKey("ACE"))
	pageID := createAttachmentLimitPage(t, server, workspaceID)

	// The stored setting is above the operator ceiling; the effective limit is
	// the ceiling.
	setAttachmentMaxFileSize(t, server, 50<<20)

	t.Run("file at the ceiling is accepted", func(t *testing.T) {
		response := makeBearerMultipartRequest(t, server,
			fmt.Sprintf("/rest/api/v2/workspaces/%d/pages/%d/attachments", workspaceID, pageID), nil,
			"at-ceiling.bin", make([]byte, ceiling))
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
	})

	t.Run("one byte over the ceiling is rejected", func(t *testing.T) {
		response := makeBearerMultipartRequest(t, server,
			fmt.Sprintf("/rest/api/v2/workspaces/%d/pages/%d/attachments", workspaceID, pageID), nil,
			"over-ceiling.bin", make([]byte, ceiling+1))
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusRequestEntityTooLarge)
	})
}

// WI-2364: the portal request attachment route previously capped the multipart
// body at 32 MiB and rejected a file the configured policy allows.
func TestPortalRequestAttachmentAboveLegacy32MiB(t *testing.T) {
	server, _ := StartTestServerWithConfig(t, GetDBType(), nil)
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Portal attachment limit", shortKey("PAL"))
	portalSlug, channelID := SetupPortalChannel(t, server, workspaceID)
	_, ownerCookie := CreatePortalCustomerWithSession(t, server, channelID, "Limit Owner",
		fmt.Sprintf("limit-owner-%d@example.com", time.Now().UnixNano()))
	itemID := SubmitPortalRequest(t, server, portalSlug, ownerCookie, "Large portal attachment")

	const limit = int64(33 << 20)
	setAttachmentMaxFileSize(t, server, limit)

	response := makePortalMultipartRequest(t, server, ownerCookie,
		fmt.Sprintf("/portal/%s/requests/%d/attachments", portalSlug, itemID), "large.bin", make([]byte, limit))
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusCreated)
}
