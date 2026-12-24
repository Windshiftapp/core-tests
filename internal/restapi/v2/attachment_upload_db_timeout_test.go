//go:build test

package v2

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/services"
)

type observedUploadBody struct {
	io.Reader
	check func()
}

func (b *observedUploadBody) Read(p []byte) (int, error) {
	b.check()
	return b.Reader.Read(p)
}

func (*observedUploadBody) Close() error { return nil }

type budgetCheckedAttachments struct {
	fakeAttachments
	upload func(context.Context, services.ItemAttachmentUploadInput) (models.AttachmentUploadResponse, error)
}

func (a budgetCheckedAttachments) UploadItemAttachment(ctx context.Context, input services.ItemAttachmentUploadInput) (models.AttachmentUploadResponse, error) {
	return a.upload(ctx, input)
}

// Observe the actual parser and upload-service boundary through dispatch rather
// than delaying a live transfer to outlast a wall-clock budget (WI-2101).
func TestAttachmentUploadStartsDBBudgetAfterReceivingBody(t *testing.T) {
	var payload bytes.Buffer
	writer := multipart.NewWriter(&payload)
	file, err := writer.CreateFormFile("file", "upload.png")
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("complete file contents")
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	const budget = time.Minute
	bodyReads, uploads := 0, 0
	app := budgetCheckedAttachments{upload: func(ctx context.Context, input services.ItemAttachmentUploadInput) (models.AttachmentUploadResponse, error) {
		uploads++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > budget {
			t.Fatal("upload service did not receive the configured database budget")
		}
		if bodyReads == 0 {
			t.Fatal("upload started before body reception")
		}
		if input.ItemID != 42 || input.UploaderID != 1 || input.OriginalFilename != "upload.png" || !bytes.Equal(input.FileData, data) || input.FileSize != int64(len(data)) {
			t.Fatalf("upload input = %+v", input)
		}
		return models.AttachmentUploadResponse{Success: true, Attachment: models.Attachment{ID: 7, OriginalFilename: "upload.png"}}, nil
	}}
	body := &observedUploadBody{Reader: bytes.NewReader(payload.Bytes())}
	actual := uploadItemAttachment(app)
	routes := []route{{Route: Route{
		Method: http.MethodPost, Path: "/items/{item_id}/attachments", Auth: AuthAuthenticated,
		Scopes: []string{"items:write"}, RequestMediaType: "multipart/form-data", ResponseMediaType: "application/json",
	}, handler: func(w http.ResponseWriter, r *http.Request) error {
		body.check = func() {
			bodyReads++
			if _, bounded := r.Context().Deadline(); bounded {
				t.Fatal("body reception consumed the database budget")
			}
		}
		return actual(w, r)
	}}}
	mux := http.NewServeMux()
	registerMount(mux, restPrefix, routes, Deps{
		Tokens:      fakeTokens{user: &models.User{ID: 1}, token: &models.APIToken{ID: 1}, allow: true, wantScopes: []string{"items:write"}},
		Concurrency: fakeConcurrency{allow: true}, CORS: NewCORS(nil, false, true), DBRequestTimeout: budget,
	}, false)
	req := httptest.NewRequest(http.MethodPost, restPrefix+"/items/42/attachments", nil)
	req.Body = body
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer crw_valid")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	if response.Code != http.StatusCreated || uploads != 1 {
		t.Fatalf("upload status/calls = %d/%d: %s", response.Code, uploads, response.Body.String())
	}
	var result struct {
		Data models.Attachment `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.ID != 7 || result.Data.OriginalFilename != "upload.png" {
		t.Fatalf("upload response = %+v", result)
	}
}
