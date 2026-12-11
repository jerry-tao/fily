package http

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestLegacyBucketNeedsExplicitDirectoryConfirmation(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	b := &db.Bucket{Name: "docs", Location: t.TempDir()}
	require.NoError(t, database.CreateBucket(b))
	impl := NewAPIImpl(database)
	api := NewAPIService(impl)
	files := fs.NewFS(database)
	status := func(want string) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/buckets/1", nil))
		var got db.Bucket
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Equal(t, want, got.MarkerStatus)
	}
	bind := func(path string, want int) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"location": path})
		require.NoError(t, err)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", "/buckets/1/marker", bytes.NewReader(body)))
		require.Equal(t, want, w.Code, w.Body.String())
	}
	status("missing")
	require.ErrorIs(t, files.IndexBucket(b.Name), fs.ErrBucketOffline)
	require.NoError(t, impl.UpdateBucket(b))
	bind(t.TempDir(), 409)
	require.NoFileExists(t, filepath.Join(b.Location, fs.BucketMarkerName))
	bind(b.Location, 200)
	bind(b.Location, 200)
	status("ready")
	require.NoError(t, os.WriteFile(filepath.Join(b.Location, "doc"), []byte("original"), 0600))
	require.NoError(t, files.IndexBucket(b.Name))
	_, err = files.Create("/docs/" + fs.BucketMarkerName)
	require.ErrorIs(t, err, os.ErrPermission)
	original := b.Location
	b.Location = t.TempDir()
	require.NoError(t, impl.UpdateBucket(b))
	status("missing")
	require.ErrorIs(t, files.IndexBucket(b.Name), fs.ErrBucketOffline)
	_, err = database.GetFile(b.ID, "/doc")
	require.NoError(t, err)
	_, err = files.Create("/docs/upload")
	require.ErrorIs(t, err, fs.ErrBucketOffline)
	foreignID, err := fs.BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	status("mismatch")
	bind(b.Location, 409)
	require.NoError(t, fs.CheckBucketMarker(b.Location, foreignID))
	b.Location = original
	require.NoError(t, impl.UpdateBucket(b))
	status("ready")
	require.NoError(t, files.IndexBucket(b.Name))
}
