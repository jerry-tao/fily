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
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestGlobalSyncKeyForManualBackups(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, settings.Initialize(root))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	oldKey, err := synced.GenerateKey()
	require.NoError(t, err)
	require.NoError(t, settings.Register(settings.Setting{Group: "Sync", Items: []*settings.SettingItem{
		{Name: "Key", Key: "key", Type: settings.SettingTypeString, Value: oldKey},
		{Name: "Other", Key: "other", Type: settings.SettingTypeString, Value: "keep"},
	}}))
	first, second := t.TempDir(), t.TempDir()
	target := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(first, "doc"), []byte("first"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(second, "doc"), []byte("second"), 0600))
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	plain := &db.Backup{Location: t.TempDir()}
	encrypted := &db.Backup{Location: t.TempDir(), Encrypted: true}
	require.NoError(t, NewAPIImpl(database).CreateBucket(&db.Bucket{Name: "first", Location: first, Backups: db.Backups{plain, encrypted}}))
	require.NoError(t, NewAPIImpl(database).CreateBucket(&db.Bucket{Name: "second", Location: second}))
	api := NewAPIService(NewAPIImpl(database))
	call := func(method, path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		api.ServeHTTP(rr, req)
		require.Equal(t, status, rr.Code)
		return rr
	}
	snapshot := func(path string) string {
		t.Helper()
		rr := call(http.MethodPost, path, map[string]string{"destination": target}, 201)
		var snapshot backupResult
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &snapshot))
		return snapshot.Location
	}
	restore := func(location, key, want string) {
		t.Helper()
		reader, err := synced.NewService(&synced.Config{Encrypt: synced.EncryptConfig{Key: key}})
		require.NoError(t, err)
		dir := t.TempDir()
		_, err = reader.Restore(location, dir)
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(dir, "doc"))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	const endpoint = "/system/sync-key"
	info := call(http.MethodGet, endpoint, nil, 200)
	require.JSONEq(t, `{"fingerprint":"`+keyFingerprint(oldKey)+`","encryptedBuckets":[{"id":1,"name":"first"}],"activeBackups":0}`, info.Body.String())
	export := call(http.MethodGet, endpoint+"/export", nil, 200)
	require.Equal(t, "no-store", export.Header().Get("Cache-Control"))
	require.True(t, export.Body.String() == oldKey)
	oldSnapshot := snapshot("/buckets/1/backup")
	secondSnapshot := snapshot("/buckets/2/backup")
	setKey := func(key string, expected int) {
		t.Helper()
		call(http.MethodPut, endpoint, map[string]string{"key": key}, expected)
	}
	clearKey := func(key, confirmation string, expected int) {
		t.Helper()
		call(http.MethodDelete, endpoint, map[string]string{"fingerprint": keyFingerprint(key), "confirmation": confirmation}, expected)
	}
	newKey, err := synced.GenerateKey()
	require.NoError(t, err)
	setKey(newKey, 409)
	clearKey(oldKey, "确认删除", 409) // a configured encrypted target, even when idle
	call(http.MethodPost, "/system/settings", &settings.Setting{Group: "Sync", Items: []*settings.SettingItem{{Key: "key", Value: ""}}}, 409)
	call(http.MethodDelete, "/buckets/1/encryption", nil, 200)
	bucket, err := database.GetBucket(1)
	require.NoError(t, err)
	require.Equal(t, db.Backups{plain}, bucket.Backups)
	clearKey(oldKey, "", 400)
	clearKey(oldKey, "确认删除 ", 400)
	clearKey(oldKey, "DELETE ", 400)
	clearKey(oldKey, "delete", 400)
	clearKey(newKey, "DELETE", 409)
	clearKey(newKey, "确认删除", 409)
	_, err = api.beginManualBackup(nil)
	require.NoError(t, err)
	clearKey(oldKey, "确认删除", 409)
	api.manualBackups.Add(-1)
	api.ActiveEncryptedSyncs = func() int64 { return 1 }
	clearKey(oldKey, "DELETE", 409) // worker finishing after unbinding
	api.ActiveEncryptedSyncs = nil
	clearKey(oldKey, "确认删除", 204)
	call(http.MethodGet, endpoint+"/export", nil, 409)
	call(http.MethodPost, "/buckets/1/backup", map[string]string{"destination": target}, 409)
	call(http.MethodPost, "/buckets/1/backup", backupRequest{Destination: target, Encrypt: &synced.EncryptConfig{Key: oldKey}}, 409)
	bucket.Backups = db.Backups{encrypted}
	call(http.MethodPut, "/buckets/1", bucket, 409)
	require.NoError(t, settings.DeInit())
	require.NoError(t, settings.Initialize(root))
	info = call(http.MethodGet, endpoint, nil, 200)
	require.JSONEq(t, `{"fingerprint":"","encryptedBuckets":[],"activeBackups":0}`, info.Body.String())
	setKey("invalid", 400)
	setKey(newKey, 204)
	setKey(oldKey, 409)
	clearKey(oldKey, "确认删除", 409)
	require.NoError(t, settings.DeInit())
	require.NoError(t, settings.Initialize(root))
	set, err := settings.Get("Sync")
	require.NoError(t, err)
	require.Equal(t, "keep", set.String("other"))
	require.True(t, newKey == call(http.MethodGet, endpoint+"/export", nil, 200).Body.String())
	newSnapshot := snapshot("/buckets/1/backup")
	restore(oldSnapshot, oldKey, "first")
	restore(secondSnapshot, oldKey, "second")
	restore(newSnapshot, newKey, "first")
	wrong, err := synced.NewService(&synced.Config{Encrypt: synced.EncryptConfig{Key: newKey}})
	require.NoError(t, err)
	_, err = wrong.ReadIndex(oldSnapshot)
	require.Error(t, err)
	clearKey(newKey, "DELETE", 204)
}
