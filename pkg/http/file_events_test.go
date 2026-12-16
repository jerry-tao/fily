package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestFileEventsEndpointEndToEnd(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	account, err := database.Accounts().CreateFirstAdmin("admin", "Admin123456")
	require.NoError(t, err)
	_, readToken, err := database.Accounts().CreateAPIToken(account.ID, "reader", db.TokenPermRead, nil)
	require.NoError(t, err)
	_, writeToken, err := database.Accounts().CreateAPIToken(account.ID, "writer", db.TokenPermWrite, nil)
	require.NoError(t, err)

	bucketDir := t.TempDir()
	markerID, err := fs.BindBucketMarker(bucketDir, "")
	require.NoError(t, err)
	bucket := &db.Bucket{Name: "docs", Location: bucketDir, MarkerID: markerID}
	require.NoError(t, database.CreateBucket(bucket))
	files := fs.NewFS(database)
	require.NoError(t, files.IndexBucket(bucket.Name))

	auth := NewAuth(database.Accounts())
	server := New()
	server.RegisterFileAPIDocs()
	server.Register("/api/", auth.ProtectAPI(NewAPIService(NewAPIImpl(database))))
	server.Register("/file/", auth.ProtectFileAPI(NewFileService(files)))

	// Unauthenticated request rejected.
	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/events", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	getEvents := func(query, token string) (int, db.FileEventPage) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/events"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.router.ServeHTTP(w, req)
		var page db.FileEventPage
		if w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
		}
		return w.Code, page
	}

	// Read-only API key can establish initial cursor.
	code, page := getEvents("?after=latest", readToken)
	require.Equal(t, http.StatusOK, code)
	require.Empty(t, page.Events)
	cursor := page.NextCursor

	// Upload a file using write API key.
	upload := func(target string, content string, overwrite bool) {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("file", "note.txt")
		require.NoError(t, err)
		_, err = part.Write([]byte(content))
		require.NoError(t, err)
		require.NoError(t, mw.Close())

		u := "/file/?file=" + target
		if overwrite {
			u += "&overwrite=1"
		}
		req := httptest.NewRequest(http.MethodPost, u, &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+writeToken)
		w := httptest.NewRecorder()
		server.router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}

	upload("/docs/note.txt", "v1", false)
	upload("/docs/note.txt", "v2-updated", true)

	// Create directory and move file.
	mkdirReq := httptest.NewRequest(http.MethodPost, "/file/?dir=1&file=/docs/sub", nil)
	mkdirReq.Header.Set("Authorization", "Bearer "+writeToken)
	w := httptest.NewRecorder()
	server.router.ServeHTTP(w, mkdirReq)
	require.Equal(t, http.StatusOK, w.Code)

	moveReq := httptest.NewRequest(http.MethodPost, "/file/?move=1&source=/docs/note.txt&file=/docs/sub", nil)
	moveReq.Header.Set("Authorization", "Bearer "+writeToken)
	w = httptest.NewRecorder()
	server.router.ServeHTTP(w, moveReq)
	require.Equal(t, http.StatusOK, w.Code)

	// Delete moved file.
	delReq := httptest.NewRequest(http.MethodDelete, "/file/docs/sub/note.txt", nil)
	delReq.Header.Set("Authorization", "Bearer "+writeToken)
	w = httptest.NewRecorder()
	server.router.ServeHTTP(w, delReq)
	require.Equal(t, http.StatusOK, w.Code)

	// Poll all events with read API key.
	code, page = getEvents(fmt.Sprintf("?after=%d&bucketId=%d", cursor, bucket.ID), readToken)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, page.Events, 5)
	require.False(t, page.HasMore)
	require.False(t, page.Truncated)

	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceAPI, page.Events[0].Source)
	require.Equal(t, "/note.txt", page.Events[0].Path)

	require.Equal(t, db.FileEventModified, page.Events[1].Type)
	require.Equal(t, "/note.txt", page.Events[1].Path)
	require.Equal(t, int64(10), page.Events[1].Size)

	require.Equal(t, db.FileEventCreated, page.Events[2].Type)
	require.True(t, page.Events[2].IsDir)
	require.Equal(t, "/sub", page.Events[2].Path)

	require.Equal(t, db.FileEventMoved, page.Events[3].Type)
	require.Equal(t, "/note.txt", page.Events[3].FromPath)
	require.Equal(t, "/sub/note.txt", page.Events[3].Path)

	require.Equal(t, db.FileEventDeleted, page.Events[4].Type)
	require.Equal(t, "/sub/note.txt", page.Events[4].Path)

	// Filter by comma-separated type and directory.
	code, filtered := getEvents(fmt.Sprintf("?after=%d&bucketId=%d&dir=/sub&type=moved,deleted", cursor, bucket.ID), readToken)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, filtered.Events, 2)
	require.Equal(t, db.FileEventMoved, filtered.Events[0].Type)
	require.Equal(t, db.FileEventDeleted, filtered.Events[1].Type)

	// Invalid parameters return 400.
	for _, bad := range []string{
		"?after=-1",
		"?after=abc",
		"?bucketId=0",
		"?dir=/sub",
		"?type=unknown",
		"?source=unknown",
		"?limit=0",
		"?limit=501",
	} {
		code, _ = getEvents(bad, readToken)
		require.Equal(t, http.StatusBadRequest, code, "query %s should return 400", bad)
	}
}
