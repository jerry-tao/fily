package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestBucketBackupRoundTrip(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(source, "nested"), 0o700))
	name := filepath.Join("nested", "报告.txt")
	require.NoError(t, os.WriteFile(filepath.Join(source, name), []byte("sample"), 0o600))
	key, err := synced.GenerateKey()
	require.NoError(t, err)
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	require.NoError(t, settings.Register(settings.Setting{Group: "Sync", Items: []*settings.SettingItem{
		{Name: "Key", Key: "key", Type: settings.SettingTypeString, Value: key},
	}}))
	input := backupRequest{Destination: target, Encrypt: &synced.EncryptConfig{Key: key}}
	id, err := fs.BindBucketMarker(source, "")
	require.NoError(t, err)
	handler := NewAPIService(&mockImpl{buckets: []*db.Bucket{{ID: 3, Location: source, MarkerID: id}}})
	run := func(input backupRequest, expectedStatus int) []byte {
		t.Helper()
		data, err := json.Marshal(input)
		require.NoError(t, err)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/buckets/3/backup", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, req)
		require.Equal(t, expectedStatus, recorder.Code, recorder.Body.String())
		return recorder.Body.Bytes()
	}
	var snapshot backupResult
	require.NoError(t, json.Unmarshal(run(input, http.StatusCreated), &snapshot))
	parent, err := filepath.EvalSymlinks(target)
	require.NoError(t, err)
	require.Equal(t, parent, filepath.Dir(snapshot.Location))
	require.NoError(t, os.Remove(filepath.Join(source, name)))
	service, err := synced.NewService(&synced.Config{Encrypt: *input.Encrypt})
	require.NoError(t, err)
	restore := t.TempDir()
	_, err = service.Restore(snapshot.Location, restore)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(restore, name))
	require.NoError(t, err)
	require.Equal(t, "sample", string(content))

	input.Encrypt.Key = "invalid"
	run(input, http.StatusBadRequest)
	entries, err := os.ReadDir(target)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	input.Encrypt.Key = key
	input.Destination = filepath.Join(source, "nested")
	run(input, http.StatusBadRequest)
}
