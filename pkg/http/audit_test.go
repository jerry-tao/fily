package http

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestAuditWebAndDAV(t *testing.T) {
	root := t.TempDir()
	store, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	b := &db.Bucket{Name: "docs", Location: t.TempDir()}
	b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(b))
	files := fs.NewFS(store)
	require.NoError(t, files.MkdirAll("/docs/sub", 0755))
	audit.Init(root)
	audit.Enable()
	t.Cleanup(audit.Close)

	web := NewFileService(files)
	dav := NewWebDAVServer("/webdav", fs.ToWebDAVFileSystem(files))
	send := func(handler http.Handler, r *http.Request, account, status int) {
		t.Helper()
		r.Header.Set("Authorization", "Bearer private-token")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountContextKey{}, account)))
		require.Equal(t, status, w.Code, w.Body.String())
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "file.txt")
	require.NoError(t, err)
	_, err = part.Write([]byte("private-data"))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	upload := httptest.NewRequest("POST", "/?file=/docs/sub/file.txt&overwrite=1&key=private-query", &body)
	upload.Header.Set("Content-Type", form.FormDataContentType())
	send(web, upload, 7, 200)
	send(dav, httptest.NewRequest("PUT", "/webdav/docs/sub/file.txt", strings.NewReader("new")), 9, 204)
	for _, method := range []string{"COPY", "MOVE"} {
		r := httptest.NewRequest(method, "/webdav/docs/sub/file.txt", nil)
		r.Header.Set("Destination", "/webdav/docs/sub/"+method)
		send(dav, r, 9, 201)
	}
	send(web, httptest.NewRequest("DELETE", "/docs/sub", nil), 7, 200)
	send(web, httptest.NewRequest("DELETE", "/docs/sub", nil), 7, 404)

	data, err := os.ReadFile(filepath.Join(root, "logs", "audit.log"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "private-")
	require.NotContains(t, string(data), b.Location)
	require.NotContains(t, string(data), ".tmp")
	var events []audit.Event
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var e audit.Event
		require.NoError(t, json.Unmarshal(line, &e))
		require.Equal(t, "docs", e.Bucket)
		events = append(events, e)
	}
	require.Len(t, events, 8)
	require.Equal(t, "upload", events[0].Action)
	require.Positive(t, events[0].After.FileID)
	require.Equal(t, events[0].After.FileID, events[1].After.FileID)
	require.Equal(t, audit.Actor{Source: "web", AccountID: 7}, events[0].Actor)
	require.Equal(t, "modify", events[1].Action)
	require.Equal(t, "/sub/file.txt", events[1].Path)
	require.Equal(t, audit.Actor{Source: "webdav", AccountID: 9}, events[1].Actor)
	require.Equal(t, events[0].After.Size, events[1].Before.Size)
	require.EqualValues(t, 3, events[1].After.Size)
	require.Equal(t, "copy", events[2].Action)
	require.Equal(t, "move", events[3].Action)
	require.Equal(t, events[1].After.FileID, events[3].After.FileID)
	require.Equal(t, "/docs/sub/file.txt", events[3].From)
	require.Equal(t, "/sub/MOVE", events[3].Path)
	require.ElementsMatch(t, []string{"/sub/COPY", "/sub/MOVE"}, []string{events[4].Path, events[5].Path})
	for _, e := range events[4:7] {
		require.Equal(t, "delete", e.Action)
		require.Equal(t, "success", e.Status)
		require.NotNil(t, e.Before)
	}
	require.Equal(t, "failed", events[7].Status)
}
