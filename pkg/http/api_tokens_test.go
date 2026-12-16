package http

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestAPITokenManagementAndFileAPIWhitelist(t *testing.T) {
	root := t.TempDir()
	bucketDir := filepath.Join(root, "docs")
	require.NoError(t, os.MkdirAll(bucketDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bucketDir, "hello.txt"), []byte("hello fily"), 0o644))

	audit.Init(root)
	audit.Enable()
	t.Cleanup(audit.Close)

	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	bucket := &db.Bucket{
		Name:        "docs",
		Description: "Work Docs",
		Location:    bucketDir,
		Backups:     db.Backups{{Location: filepath.Join(root, "backup-docs")}},
	}
	impl := NewAPIImpl(database)
	require.NoError(t, impl.RegisterBucket(bucket, ""))
	fileFS := fs.NewFS(database)
	require.NoError(t, fileFS.Index())
	rootFile, err := database.GetFile(bucket.ID, "/hello.txt")
	require.NoError(t, err)

	auth := NewAuth(database.Accounts())
	api := NewAPIService(impl)
	server := New()
	server.Register("/api/auth/", auth.Routes())
	server.Register("/api/photos/", auth.Protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	server.RegisterAuditLogs(auth, root)
	server.Register("/api/", auth.ProtectAPI(api))
	server.Register("/file/", auth.ProtectFileAPI(MusicFiles(nil, NewFileService(fileFS))))
	server.RegisterHandler("/webdav/", auth.Protect(NewWebDAVServer("/webdav", fs.ToWebDAVFileSystem(fileFS))))

	doReq := func(method, path, body string, headers map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, path, strings.NewReader(body))
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		server.router.ServeHTTP(w, r)
		return w
	}

	// Setup first admin and get session cookie.
	setup := doReq("POST", "/api/auth/setup", `{"username":"owner","password":"password123"}`,
		map[string]string{"Content-Type": "application/json"}, nil)
	require.Equal(t, http.StatusOK, setup.Code)
	session := setup.Result().Cookies()[0]

	// Unauthenticated and Basic Auth cannot manage tokens.
	require.Equal(t, http.StatusUnauthorized, doReq("GET", "/api/auth/tokens", "", nil, nil).Code)
	basicReq := httptest.NewRequest("GET", "/api/auth/tokens", nil)
	basicReq.SetBasicAuth("owner", "password123")
	basicRec := httptest.NewRecorder()
	server.router.ServeHTTP(basicRec, basicReq)
	require.Equal(t, http.StatusUnauthorized, basicRec.Code)

	// Cross-site POST/DELETE to token management is blocked.
	require.Equal(t, http.StatusForbidden, doReq("POST", "/api/auth/tokens",
		`{"name":"x","permission":"read"}`,
		map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, session).Code)

	// Validation errors on token creation.
	require.Equal(t, http.StatusBadRequest, doReq("POST", "/api/auth/tokens",
		`{"name":"","permission":"read"}`, map[string]string{"Content-Type": "application/json"}, session).Code)
	require.Equal(t, http.StatusBadRequest, doReq("POST", "/api/auth/tokens",
		`{"name":"bad","permission":"admin"}`, map[string]string{"Content-Type": "application/json"}, session).Code)
	require.Equal(t, http.StatusBadRequest, doReq("POST", "/api/auth/tokens",
		`{"name":"bad","permission":"read","expiresInDays":-1}`, map[string]string{"Content-Type": "application/json"}, session).Code)

	// Create read-only and read-write tokens via session.
	readCreate := doReq("POST", "/api/auth/tokens",
		`{"name":"MCP Read","permission":"read","expiresInDays":30}`,
		map[string]string{"Content-Type": "application/json"}, session)
	require.Equal(t, http.StatusCreated, readCreate.Code)
	var readResp createTokenResponse
	require.NoError(t, json.Unmarshal(readCreate.Body.Bytes(), &readResp))
	require.True(t, strings.HasPrefix(readResp.Token, db.APITokenPrefix))
	require.Equal(t, "read", readResp.Item.Permission)
	require.NotNil(t, readResp.Item.ExpiresAt)

	writeCreate := doReq("POST", "/api/auth/tokens",
		`{"name":"Sync Script","permission":"write"}`,
		map[string]string{"Content-Type": "application/json"}, session)
	require.Equal(t, http.StatusCreated, writeCreate.Code)
	var writeResp createTokenResponse
	require.NoError(t, json.Unmarshal(writeCreate.Body.Bytes(), &writeResp))
	require.Equal(t, "write", writeResp.Item.Permission)
	require.Nil(t, writeResp.Item.ExpiresAt)

	// List tokens never returns plaintext tokens.
	listed := doReq("GET", "/api/auth/tokens", "", nil, session)
	require.Equal(t, http.StatusOK, listed.Code)
	require.NotContains(t, listed.Body.String(), readResp.Token)
	require.NotContains(t, listed.Body.String(), writeResp.Token)
	var items []db.APIToken
	require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &items))
	require.Len(t, items, 2)

	readAuth := map[string]string{"Authorization": "Bearer " + readResp.Token}
	writeAuth := map[string]string{"Authorization": "Bearer " + writeResp.Token}

	// API keys cannot access token management, non-file APIs, or WebDAV.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/auth/tokens", ""},
		{"POST", "/api/auth/tokens", `{"name":"esc","permission":"write"}`},
		{"DELETE", "/api/auth/tokens/" + strconv.Itoa(readResp.Item.ID), ""},
		{"POST", "/api/buckets", `{"name":"new","location":"/tmp"}`},
		{"PUT", "/api/buckets/" + strconv.Itoa(bucket.ID), `{"name":"docs"}`},
		{"DELETE", "/api/buckets/" + strconv.Itoa(bucket.ID), ""},
		{"GET", "/api/system/settings", ""},
		{"GET", "/api/system/sync-key/export", ""},
		{"GET", "/api/system/dirs?path=/", ""},
		{"GET", "/api/system/disks", ""},
		{"GET", "/api/system/audit-logs", ""},
		{"GET", "/api/photos/photos", ""},
		{"GET", "/api/nonexistent", ""},
		{"GET", "/file/docs/hello.txt?music=stream", ""},
		{"PROPFIND", "/webdav/", ""},
	} {
		hdrs := map[string]string{"Authorization": "Bearer " + writeResp.Token}
		if tc.body != "" {
			hdrs["Content-Type"] = "application/json"
		}
		res := doReq(tc.method, tc.path, tc.body, hdrs, nil)
		require.Equal(t, http.StatusForbidden, res.Code, "expected 403 for %s %s, got %d (%s)", tc.method, tc.path, res.Code, res.Body.String())
	}

	// Invalid Bearer token must NOT fall back to valid session cookie.
	badBearer := doReq("GET", "/api/buckets", "", map[string]string{"Authorization": "Bearer fily_invalid"}, session)
	require.Equal(t, http.StatusUnauthorized, badBearer.Code)

	// Web session still receives full bucket details including location and backups.
	webBuckets := doReq("GET", "/api/buckets", "", nil, session)
	require.Equal(t, http.StatusOK, webBuckets.Code)
	require.Contains(t, webBuckets.Body.String(), `"location"`)
	require.Contains(t, webBuckets.Body.String(), `"backups"`)

	// Read token can read file APIs, and bucket location/backups are redacted.
	apiBuckets := doReq("GET", "/api/buckets", "", readAuth, nil)
	require.Equal(t, http.StatusOK, apiBuckets.Code)
	require.NotContains(t, apiBuckets.Body.String(), `"location"`)
	require.NotContains(t, apiBuckets.Body.String(), `"backups"`)
	require.Contains(t, apiBuckets.Body.String(), `"docs"`)

	apiBucket := doReq("GET", "/api/buckets/"+strconv.Itoa(bucket.ID), "", readAuth, nil)
	require.Equal(t, http.StatusOK, apiBucket.Code)
	require.NotContains(t, apiBucket.Body.String(), `"location"`)

	require.Equal(t, http.StatusOK, doReq("GET", "/api/buckets/"+strconv.Itoa(bucket.ID)+"/file?file=/", "", readAuth, nil).Code)
	require.Equal(t, http.StatusOK, doReq("GET", "/api/files/"+strconv.Itoa(rootFile.ID), "", readAuth, nil).Code)
	require.Equal(t, http.StatusOK, doReq("GET", "/api/search?key=hello", "", readAuth, nil).Code)
	require.Equal(t, http.StatusOK, doReq("GET", "/api/search/files?q=hello", "", readAuth, nil).Code)

	download := doReq("GET", "/file/docs/hello.txt", "", readAuth, nil)
	require.Equal(t, http.StatusOK, download.Code)
	require.Equal(t, "hello fily", download.Body.String())
	require.Equal(t, http.StatusOK, doReq("HEAD", "/file/docs/hello.txt", "", readAuth, nil).Code)

	// Read token cannot mutate files.
	require.Equal(t, http.StatusForbidden, doReq("POST", "/file/?dir&file=/docs/sub", "", readAuth, nil).Code)
	require.Equal(t, http.StatusForbidden, doReq("DELETE", "/file/docs/hello.txt", "", readAuth, nil).Code)

	// Write token can create dirs, upload, and delete files (even with Sec-Fetch-Site: cross-site).
	writeCrossSite := map[string]string{
		"Authorization":  "Bearer " + writeResp.Token,
		"Sec-Fetch-Site": "cross-site",
	}
	require.Equal(t, http.StatusOK, doReq("POST", "/file/?dir&file=/docs/api-dir", "", writeCrossSite, nil).Code)

	var uploadBuf bytes.Buffer
	mw := multipart.NewWriter(&uploadBuf)
	part, err := mw.CreateFormFile("file", "note.txt")
	require.NoError(t, err)
	_, err = part.Write([]byte("written via api"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	uploadReq := httptest.NewRequest("POST", "/file/?file=/docs/api-dir/note.txt", &uploadBuf)
	uploadReq.Header.Set("Content-Type", mw.FormDataContentType())
	uploadReq.Header.Set("Authorization", "Bearer "+writeResp.Token)
	uploadRec := httptest.NewRecorder()
	server.router.ServeHTTP(uploadRec, uploadReq)
	require.Equal(t, http.StatusOK, uploadRec.Code)

	uploaded := doReq("GET", "/file/docs/api-dir/note.txt", "", readAuth, nil)
	require.Equal(t, http.StatusOK, uploaded.Code)
	require.Equal(t, "written via api", uploaded.Body.String())

	require.Equal(t, http.StatusOK, doReq("DELETE", "/file/docs/api-dir/note.txt", "", writeAuth, nil).Code)

	// Audit log recorded API actor with tokenId.
	auditBytes, err := os.ReadFile(filepath.Join(root, "logs", "audit.log"))
	require.NoError(t, err)
	auditLog := string(auditBytes)
	require.Contains(t, auditLog, `"source":"api"`)
	require.Contains(t, auditLog, `"tokenId":`+strconv.Itoa(writeResp.Item.ID))

	// Using tokens updates lastUsedAt in the listing.
	listedAfter := doReq("GET", "/api/auth/tokens", "", nil, session)
	require.Equal(t, http.StatusOK, listedAfter.Code)
	require.NoError(t, json.Unmarshal(listedAfter.Body.Bytes(), &items))
	for _, item := range items {
		require.NotNil(t, item.LastUsedAt, "expected lastUsedAt for token %s", item.Name)
	}

	// Revoking a token immediately invalidates it.
	require.Equal(t, http.StatusForbidden, doReq("DELETE", "/api/auth/tokens/"+strconv.Itoa(readResp.Item.ID), "",
		map[string]string{"Sec-Fetch-Site": "cross-site"}, session).Code)
	require.Equal(t, http.StatusNoContent, doReq("DELETE", "/api/auth/tokens/"+strconv.Itoa(readResp.Item.ID), "", nil, session).Code)
	require.Equal(t, http.StatusNotFound, doReq("DELETE", "/api/auth/tokens/"+strconv.Itoa(readResp.Item.ID), "", nil, session).Code)
	require.Equal(t, http.StatusUnauthorized, doReq("GET", "/api/buckets", "", readAuth, nil).Code)
}
