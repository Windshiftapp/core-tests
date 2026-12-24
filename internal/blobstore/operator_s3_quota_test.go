//go:build test

package blobstore

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"windshift/internal/operatorcontrols"
)

func TestOperatorS3QuotaInventoryAndDeleteRecovery(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{"customer/existing": []byte("data"), "another-customer/object": []byte("unrelated")}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimPrefix(r.URL.Path, "/bucket/")
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			type entry struct {
				Key  string `xml:"Key"`
				Size int    `xml:"Size"`
			}
			result := struct {
				XMLName   xml.Name `xml:"ListBucketResult"`
				Truncated bool     `xml:"IsTruncated"`
				Contents  []entry  `xml:"Contents"`
			}{Contents: []entry{}}
			for key, data := range objects {
				if strings.HasPrefix(key, r.URL.Query().Get("prefix")) {
					result.Contents = append(result.Contents, entry{Key: key, Size: len(data)})
				}
			}
			w.Header().Set("Content-Type", "application/xml")
			if err := xml.NewEncoder(w).Encode(result); err != nil {
				t.Error(err)
			}
		case r.Method == http.MethodHead:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		case r.Method == http.MethodPut:
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			objects[key] = data
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected storage request: %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(server.Close)
	client := s3.New(s3.Options{BaseEndpoint: aws.String(server.URL), Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, HTTPClient: server.Client(), UsePathStyle: true})
	store := &Store{backend: &s3Backend{client: client, bucket: "bucket", prefix: "customer"}, enabled: true}
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{BlobBytes: 4}})
	if err != nil {
		t.Fatal(err)
	}
	store.SetOperatorControls(controls)
	ctx := context.Background()
	err = store.Put(ctx, "new", strings.NewReader("x"), 1, "text/plain")
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "blob_bytes" {
		t.Fatalf("existing inventory bypassed: %v", err)
	}
	if err := store.Remove(ctx, "existing"); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "new", strings.NewReader("next"), 4, "text/plain"); err != nil {
		t.Fatal(err)
	}
	usage, err := store.Usage(ctx)
	if err != nil || usage.Bytes != 4 {
		t.Fatalf("usage=%#v err=%v", usage, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if string(objects["customer/new"]) != "next" || string(objects["another-customer/object"]) != "unrelated" {
		t.Fatalf("objects=%#v", objects)
	}
}
