package http

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func testStaticFS(t *testing.T) fs.FS {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"index.html":                "root",
		"files/index.html":          "files-page",
		"files/index.txt":           "files-rsc",
		"files/__next._tree.txt":    "files-tree",
		"media/index.html":          "media-page",
		"media/index.txt":           "media-rsc",
		"media/__next._tree.txt":    "media-tree",
		"_next/static/app.js":       "console.log(1)",
		"settings/audit/index.html": "audit",
	}
	for name, data := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return os.DirFS(root)
}

func requestStatic(handler http.Handler, target, accept string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if accept != "" {
		request.Header.Set("Accept", accept)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestStaticSiteServesDeepPagePaths(t *testing.T) {
	handler := StaticSiteFS(testStaticFS(t))
	root := requestStatic(handler, "/", "")
	if root.Code != http.StatusOK || root.Body.String() != "root" {
		t.Fatalf("expected root index without Accept header, got %d %q", root.Code, root.Body.String())
	}
	recorder := requestStatic(handler, "/files/42/notes/sub", "text/html")
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if recorder.Body.String() != "files-page" {
		t.Fatalf("expected files route shell, got %q", recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "text/html; charset=utf-8" {
		t.Fatalf("unexpected content type %q", contentType)
	}
}

func TestStaticSiteServesDynamicRSCPayloads(t *testing.T) {
	handler := StaticSiteFS(testStaticFS(t))
	for _, target := range []string{"/media/detail/abc/index.txt", "/media/detail/abc.txt"} {
		recorder := requestStatic(handler, target, "*/*")
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", target, recorder.Code)
		}
		if recorder.Body.String() != "media-rsc" {
			t.Fatalf("%s: expected media RSC payload, got %q", target, recorder.Body.String())
		}
	}
	recorder := requestStatic(handler, "/media/detail/abc/__next._tree.txt", "*/*")
	if recorder.Code != http.StatusOK || recorder.Body.String() != "media-tree" {
		t.Fatalf("expected media tree payload, got %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestStaticSiteServesAssetsAndMissingFiles(t *testing.T) {
	handler := StaticSiteFS(testStaticFS(t))
	asset := requestStatic(handler, "/_next/static/app.js", "*/*")
	if asset.Code != http.StatusOK || asset.Body.String() != "console.log(1)" {
		t.Fatalf("expected asset, got %d %q", asset.Code, asset.Body.String())
	}
	missing := requestStatic(handler, "/_next/static/missing.js", "*/*")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", missing.Code)
	}
	api := requestStatic(handler, "/api/missing", "text/html")
	if api.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing API route, got %d", api.Code)
	}
}
