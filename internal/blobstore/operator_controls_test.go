//go:build test

package blobstore

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"windshift/internal/operatorcontrols"
)

func TestOperatorBlobQuotaRejectsConcurrentOversubscription(t *testing.T) {
	store := NewLocal(t.TempDir())
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{BlobBytes: 4, AttachmentBytes: 4}})
	if err != nil {
		t.Fatal(err)
	}
	store.SetOperatorControls(controls)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, name := range []string{"a", "b"} {
		wg.Go(func() {
			results <- store.Put(context.Background(), store.Path(name), strings.NewReader("data"), 4, "text/plain")
		})
	}
	wg.Wait()
	close(results)
	var admitted, denied int
	for err := range results {
		if err == nil {
			admitted++
			continue
		}
		var limit *operatorcontrols.LimitError
		if !errors.As(err, &limit) || limit.Resource != "blob_bytes" {
			t.Fatalf("wrong quota error: %v", err)
		}
		denied++
	}
	if admitted != 1 || denied != 1 {
		t.Fatalf("admitted=%d denied=%d, want one each", admitted, denied)
	}
}

type failingQuotaReader struct{}

func (failingQuotaReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestOperatorBlobQuotaFailedWriteOverwriteAndDuplicateDeletion(t *testing.T) {
	store := NewLocal(t.TempDir())
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{BlobBytes: 4, AttachmentBytes: 4}})
	if err != nil {
		t.Fatal(err)
	}
	store.SetOperatorControls(controls)
	ctx := context.Background()
	path := store.Path("object")
	if err := store.Put(ctx, path, failingQuotaReader{}, 4, "text/plain"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("failure=%v", err)
	}
	for _, content := range []string{"data", "x"} {
		if err := store.Put(ctx, path, strings.NewReader(content), int64(len(content)), "text/plain"); err != nil {
			t.Fatal(err)
		}
	}
	usage, err := store.Usage(ctx)
	if err != nil || usage.Bytes != 1 {
		t.Fatalf("overwrite usage=%#v err=%v", usage, err)
	}
	for range 2 {
		if err := store.Remove(ctx, path); err != nil {
			t.Fatal(err)
		}
	}
	usage, err = store.Usage(ctx)
	if err != nil || usage.Bytes != 0 {
		t.Fatalf("delete usage=%#v err=%v", usage, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.Put(canceled, path, strings.NewReader("data"), 4, "text/plain"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled write=%v", err)
	}
}

func TestOperatorBlobQuotaRebuildsFromExistingObjects(t *testing.T) {
	root := t.TempDir()
	store := NewLocal(root)
	if err := store.Put(context.Background(), store.Path("existing"), strings.NewReader("data"), 4, "text/plain"); err != nil {
		t.Fatal(err)
	}
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{BlobBytes: 4}})
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewLocal(root)
	restarted.SetOperatorControls(controls)
	err = restarted.Put(context.Background(), restarted.Path("new"), strings.NewReader("x"), 1, "text/plain")
	var limit *operatorcontrols.LimitError
	if !errors.As(err, &limit) || limit.Resource != "blob_bytes" {
		t.Fatalf("existing bytes not charged: %v", err)
	}
	if err := restarted.Remove(context.Background(), restarted.Path("existing")); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Put(context.Background(), restarted.Path("new"), strings.NewReader("xxxx"), 4, "text/plain"); err != nil {
		t.Fatal(err)
	}
}
