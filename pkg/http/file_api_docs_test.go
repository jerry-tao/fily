package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestFileAPIDocsParityAndEndpoints(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	auth := NewAuth(database.Accounts())
	api := NewAPIService(NewAPIImpl(database))
	server := New()
	server.RegisterFileAPIDocs()
	server.Register("/api/", auth.ProtectAPI(api))

	// 1. Public OpenAPI 3.1 JSON works without authentication and uses live request origin.
	req := httptest.NewRequest(http.MethodGet, "http://files.example.com/api/openapi.json", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")

	var doc struct {
		OpenAPI string `json:"openapi"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))
	require.Equal(t, "3.1.0", doc.OpenAPI)
	require.Len(t, doc.Servers, 1)
	require.Equal(t, "https://files.example.com", doc.Servers[0].URL)

	// 2. Parity check: every whitelisted APIService route must match OpenAPI paths 1-to-1.
	whitelisted := make(map[string]bool)
	require.NoError(t, api.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if route.GetName() != fileAPIReadRoute {
			return nil
		}
		tmpl, err := route.GetPathTemplate()
		require.NoError(t, err)
		methods, err := route.GetMethods()
		require.NoError(t, err)
		for _, m := range methods {
			key := m + " /api" + tmpl
			whitelisted[key] = true
			pathItem, ok := doc.Paths["/api"+tmpl]
			require.True(t, ok, "missing OpenAPI path for %s", key)
			_, ok = pathItem[strings.ToLower(m)]
			require.True(t, ok, "missing OpenAPI method for %s", key)
		}
		return nil
	}))
	require.NotEmpty(t, whitelisted)

	// Every /api/* entry in OpenAPI must correspond to a whitelisted route.
	for path, methods := range doc.Paths {
		if !strings.HasPrefix(path, "/api/") {
			continue
		}
		for m := range methods {
			key := strings.ToUpper(m) + " " + path
			require.True(t, whitelisted[key], "OpenAPI advertises non-whitelisted route %s", key)
		}
	}
	// Non-file APIs must never be advertised.
	require.NotContains(t, doc.Paths, "/api/system/settings")
	require.NotContains(t, doc.Paths, "/api/system/sync-key/export")
	require.NotContains(t, doc.Paths, "/api/auth/tokens")

	// 3. Reflected schemas accurately reflect Go structs (including redaction and recursive db.File).
	bucketSchema := doc.Components.Schemas["Bucket"]
	require.Contains(t, bucketSchema.Properties, "id")
	require.Contains(t, bucketSchema.Properties, "name")
	require.NotContains(t, bucketSchema.Properties, "location")
	require.NotContains(t, bucketSchema.Properties, "backups")

	fileSchema := doc.Components.Schemas["File"]
	require.Contains(t, fileSchema.Properties, "files")
	require.Contains(t, fileSchema.Properties, "modTime")
	require.Contains(t, fileSchema.Properties, "checksum")
	require.NotContains(t, fileSchema.Properties, "HasImageFingerprint")
	require.Contains(t, doc.Components.Schemas, "FileSearchPage")
	require.Contains(t, doc.Components.Schemas, "FileEventPage")
	require.Contains(t, doc.Components.Schemas, "FileEvent")
	require.Contains(t, doc.Components.Schemas, "Error")

	// 4. HTML docs endpoint works without authentication.
	htmlReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000/api/docs", nil)
	htmlRec := httptest.NewRecorder()
	server.router.ServeHTTP(htmlRec, htmlReq)
	require.Equal(t, http.StatusOK, htmlRec.Code)
	require.Contains(t, htmlRec.Header().Get("Content-Type"), "text/html")
	require.Contains(t, htmlRec.Body.String(), "Fily File API")
	require.Contains(t, htmlRec.Body.String(), "/api/openapi.json")
	require.Contains(t, htmlRec.Body.String(), "/api/docs.md")

	// 5. Markdown works via /api/docs.md, Accept: text/markdown, and ?format=md.
	for _, tc := range []struct {
		url    string
		accept string
	}{
		{"http://127.0.0.1:8000/api/docs.md", ""},
		{"http://127.0.0.1:8000/api/docs", "text/markdown"},
		{"http://127.0.0.1:8000/api/docs?format=md", "text/html"},
	} {
		mdReq := httptest.NewRequest(http.MethodGet, tc.url, nil)
		if tc.accept != "" {
			mdReq.Header.Set("Accept", tc.accept)
		}
		mdRec := httptest.NewRecorder()
		server.router.ServeHTTP(mdRec, mdReq)
		require.Equal(t, http.StatusOK, mdRec.Code, tc.url)
		require.Contains(t, mdRec.Header().Get("Content-Type"), "text/markdown", tc.url)
		require.Contains(t, mdRec.Body.String(), "# Fily File API")
		require.Contains(t, mdRec.Body.String(), "GET /api/search/files")
		require.Contains(t, mdRec.Body.String(), "POST /file/")
	}

	// 6. Protected file APIs still require authentication.
	unauth := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000/api/buckets", nil)
	unauthRec := httptest.NewRecorder()
	server.router.ServeHTTP(unauthRec, unauth)
	require.Equal(t, http.StatusUnauthorized, unauthRec.Code)
}
