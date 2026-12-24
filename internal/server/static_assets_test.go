package server_test

import (
	"testing"
	"testing/fstest"

	"windshift/internal/server"
)

const (
	immutable = "public, max-age=31536000, immutable"
	noStore   = "no-store"
)

func TestHashedAssetCacheControl_ServedChunkIsImmutable(t *testing.T) {
	dist := fstest.MapFS{
		"_app/index-B2i45HSq.js":     &fstest.MapFile{Data: []byte("console.log(1)")},
		"_app/MainApp-DCj0I5Rh.js":   &fstest.MapFile{Data: []byte("export {}")},
		"index.html":                 &fstest.MapFile{Data: []byte("<!doctype html>")},
		"_app/nested/editor-abc.css": &fstest.MapFile{Data: []byte("body{}")},
	}

	for _, path := range []string{
		"/_app/index-B2i45HSq.js",
		"/_app/MainApp-DCj0I5Rh.js",
		"/_app/nested/editor-abc.css",
	} {
		if got := server.HashedAssetCacheControl(dist, path); got != immutable {
			t.Errorf("HashedAssetCacheControl(%q) = %q, want %q", path, got, immutable)
		}
	}
}

func TestHashedAssetCacheControl_RemovedChunkIsNotCached(t *testing.T) {
	// An open tab keeps requesting the previous build's filenames after a
	// redeploy. Caching that miss as immutable would replay the 404 for a year
	// and leave the tab unable to recover by retrying or reloading.
	dist := fstest.MapFS{
		"_app/index-NewBuild0000.js": &fstest.MapFile{Data: []byte("console.log(2)")},
	}

	if got := server.HashedAssetCacheControl(dist, "/_app/index-OldBuild1111.js"); got != noStore {
		t.Fatalf("cache control for a removed chunk = %q, want %q", got, noStore)
	}
}

func TestHashedAssetCacheControl_RejectsPathsOutsideTheBuild(t *testing.T) {
	dist := fstest.MapFS{
		"_app/index-B2i45HSq.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}

	for _, path := range []string{
		"/_app/../../secrets.env",
		"/_app/../index.html",
		"/_app/",
		"/_app//double.js",
		"windshift-3.svg",
	} {
		if got := server.HashedAssetCacheControl(dist, path); got != noStore {
			t.Errorf("HashedAssetCacheControl(%q) = %q, want %q", path, got, noStore)
		}
	}
}
