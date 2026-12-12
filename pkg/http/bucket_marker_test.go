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

func TestCreateBucketWithExistingMarker(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	api := NewAPIService(NewAPIImpl(database))
	create := func(name, location, confirmation string, status int) Error {
		t.Helper()
		body, err := json.Marshal(map[string]string{
			"name": name, "location": location, "markerConfirmation": confirmation,
		})
		require.NoError(t, err)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", "/buckets", bytes.NewReader(body)))
		require.Equal(t, status, w.Code, w.Body.String())
		var response Error
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		return response
	}

	original, moved := filepath.Join(root, "A"), filepath.Join(root, "B")
	create("原桶", original, "", 200)
	b, err := database.GetBucketByName("原桶")
	require.NoError(t, err)
	require.NoError(t, os.Rename(original, moved))
	conflict := create("新桶", moved, "", 409)
	require.Contains(t, conflict.Err, b.Name)
	require.Contains(t, conflict.Err, original)
	require.Empty(t, conflict.MarkerConfirmation)

	require.NoError(t, database.DeleteBucket(b.ID))
	warning := create("新桶", moved, "", 409)
	require.Contains(t, warning.Err, "其他 Fily 系统")
	require.NotEmpty(t, warning.MarkerConfirmation)
	require.NoError(t, fs.CheckBucketMarker(moved, b.MarkerID))
	buckets, err := database.ListBucket()
	require.NoError(t, err)
	require.Empty(t, buckets)

	// Even a copy with an identical marker needs confirmation for its own path.
	copied := t.TempDir()
	_, err = fs.BindBucketMarker(copied, b.MarkerID)
	require.NoError(t, err)
	other := create("副本", copied, warning.MarkerConfirmation, 409)
	require.NotEmpty(t, other.MarkerConfirmation)
	require.NotEqual(t, warning.MarkerConfirmation, other.MarkerConfirmation)

	create("新桶", moved, warning.MarkerConfirmation, 200)
	adopted, err := database.GetBucketByName("新桶")
	require.NoError(t, err)
	require.Equal(t, b.MarkerID, adopted.MarkerID)
	require.NoError(t, fs.CheckBucketMarker(moved, b.MarkerID))
	// A local registration made after the prompt takes precedence over confirmation.
	conflict = create("副本", copied, other.MarkerConfirmation, 409)
	require.Contains(t, conflict.Err, adopted.Name)
	require.Contains(t, conflict.Err, moved)
	require.Empty(t, conflict.MarkerConfirmation)

	require.NoError(t, os.Remove(filepath.Join(copied, fs.BucketMarkerName)))
	create("副本", copied, other.MarkerConfirmation, 409)
	require.NoFileExists(t, filepath.Join(copied, fs.BucketMarkerName))
	_, err = fs.BindBucketMarker(copied, "")
	require.NoError(t, err)
	changed := create("副本", copied, other.MarkerConfirmation, 409)
	require.NotEmpty(t, changed.MarkerConfirmation)
	require.NotEqual(t, other.MarkerConfirmation, changed.MarkerConfirmation)
	buckets, err = database.ListBucket()
	require.NoError(t, err)
	require.Len(t, buckets, 1)
}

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
