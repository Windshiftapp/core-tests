//go:build test

package jira

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/time/rate"
)

// TestDataCenterListObjectSchemasReportsUnavailableWhenEndpointMissing keeps the
// WI-2078 fail-closed behaviour for a Jira without Assets: a missing legacy
// Insight endpoint reports the capability unavailable rather than a generic
// failure, so the importer records an explicit finding instead of an empty set.
func TestDataCenterListObjectSchemasReportsUnavailableWhenEndpointMissing(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client := &dataCenterClient{
		baseURL:    server.URL + "/rest/api/2",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}

	schemas, err := client.ListObjectSchemas(context.Background())
	if !errors.Is(err, ErrAssetsNotAvailable) {
		t.Fatalf("ListObjectSchemas() error = %v, want ErrAssetsNotAvailable", err)
	}
	if len(schemas) != 0 {
		t.Fatalf("schemas = %#v, want none", schemas)
	}
}
