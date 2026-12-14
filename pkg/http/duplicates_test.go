package http

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestDuplicateNotificationCleanup(t *testing.T) {
	root := t.TempDir()
	store, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	old := &db.Bucket{Name: "first", Location: t.TempDir()}
	later := &db.Bucket{Name: "later", Location: t.TempDir()}
	for _, b := range []*db.Bucket{old, later} {
		b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
		require.NoError(t, err)
		require.NoError(t, store.CreateBucket(b))
	}
	index := fs.NewFS(store)
	write := func(bucket *db.Bucket, name, data string) string {
		t.Helper()
		path := filepath.Join(bucket.Location, name)
		require.NoError(t, os.WriteFile(path, []byte(data), 0600))
		return path
	}
	keep := write(old, "z.txt", "same")
	require.NoError(t, index.IndexBucket(old.Name))
	a := write(later, "a.txt", "same")
	b := write(later, "b.txt", "same")
	// Older modification time and earlier lexical order do not change which copy is kept.
	require.NoError(t, os.Chtimes(a, time.Unix(1000, 0), time.Unix(1000, 0)))
	require.NoError(t, index.IndexBucket(later.Name))
	for i, sum := range [][]byte{nil, nil, {}, {}} {
		name := fmt.Sprintf("unknown%d", i)
		require.NoError(t, store.CreateFile(&db.File{Name: name, Path: "/" + name, Directory: "/", BucketID: old.ID, Checksum: sum}))
	}
	api := NewAPIService(NewAPIImpl(store))
	api.RegisterDuplicates(store, func() error { return fs.ScanDuplicates(store) })
	call := func(method, path string, code int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	call("POST", "/system/duplicates/scan", 204)
	items, err := store.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "pending", items[0].DuplicateState)
	require.NotNil(t, items[0].CreatedAt)
	id := items[0].ID
	url := fmt.Sprintf("/system/duplicates/%d", id)
	read := func(method string) db.DuplicateReport {
		t.Helper()
		var r db.DuplicateReport
		require.NoError(t, json.Unmarshal(call(method, url, 200), &r))
		require.Len(t, r.Groups, 1)
		require.Len(t, r.Groups[0].Files, 3)
		return r
	}
	r := read("GET")
	require.Equal(t, "/z.txt", r.Groups[0].Files[0].Path)
	require.Equal(t, "later", r.Groups[0].Files[1].Bucket)
	require.FileExists(t, a)
	require.FileExists(t, b)
	// Reports survive restart and never act on a later addition.
	require.NoError(t, store.Close())
	store, err = db.Initialize(root)
	require.NoError(t, err)
	api = NewAPIService(NewAPIImpl(store))
	api.RegisterDuplicates(store, func() error { return fs.ScanDuplicates(store) })
	newer := write(later, "after-report", "same")
	require.NoError(t, fs.NewFS(store).IndexBucket(later.Name))
	marker := filepath.Join(old.Location, fs.BucketMarkerName)
	require.NoError(t, os.Rename(marker, marker+".offline"))
	require.Equal(t, "partial", read("POST").State)
	require.FileExists(t, a)
	require.FileExists(t, b)
	require.NoError(t, os.Rename(marker+".offline", marker))
	write(old, "z.txt", "edit")
	require.Equal(t, "partial", read("POST").State)
	require.FileExists(t, a)
	write(old, "z.txt", "same")
	write(later, "b.txt", "edit")
	r = read("POST")
	require.Equal(t, "partial", r.State)
	require.Equal(t, "已删除", r.Groups[0].Files[1].Result)
	require.NoFileExists(t, a)
	_, err = store.GetFile(later.ID, "/a.txt")
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.FileExists(t, b)
	require.FileExists(t, keep)
	require.FileExists(t, newer)
	write(later, "b.txt", "same")
	require.Equal(t, "done", read("POST").State)
	require.NoFileExists(t, b)
	require.FileExists(t, keep)
	require.FileExists(t, newer)
	write(later, "a.txt", "same")
	require.Equal(t, "done", read("POST").State)
	require.FileExists(t, a)
	for range 199 {
		store.Notify("任务", "完成")
	}
	require.Equal(t, "done", read("GET").State)
	store.Notify("任务", "完成")
	call("POST", url, 404)
}
