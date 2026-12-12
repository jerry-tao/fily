package http

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestDecryptBackup(t *testing.T) {
	source, backup := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(source, "nested"), 0o700))
	require.NoError(t, os.Mkdir(filepath.Join(source, "empty"), 0o700))
	name := filepath.Join("nested", "报告.txt")
	require.NoError(t, os.WriteFile(filepath.Join(source, name), []byte("sample"), 0o600))
	key, err := synced.GenerateKey()
	require.NoError(t, err)
	service, err := synced.NewService(&synced.Config{
		Location: source, Encrypt: synced.EncryptConfig{Key: key},
		Target: []synced.Target{{Location: backup, Encrypted: true}},
	})
	require.NoError(t, err)
	require.NoError(t, service.Sync())
	index, err := service.ReadIndex(backup)
	require.NoError(t, err)
	item, ok := index.IndexPath(filepath.ToSlash(name))
	require.True(t, ok)
	blob := filepath.Join(backup, item.Target)
	require.NoError(t, os.Remove(filepath.Join(source, name)))

	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	require.NoError(t, settings.Register(settings.Setting{Group: "Sync", Items: []*settings.SettingItem{
		{Name: "Key", Key: "key", Type: settings.SettingTypeString, Value: ""},
	}}))
	api := NewAPIService(&mockImpl{})
	call := func(r *http.Request, account, status int) *httptest.ResponseRecorder {
		t.Helper()
		if account > 0 {
			r = r.WithContext(context.WithValue(r.Context(), accountContextKey{}, account))
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	decrypt := func(src string, override *string, status int) decryptResult {
		t.Helper()
		data, err := json.Marshal(decryptRequest{Source: src, Key: override})
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodPost, "/system/decrypt", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		w := call(r, 1, status)
		require.NotContains(t, w.Body.String(), key)
		require.NotContains(t, w.Body.String(), backup)
		var result decryptResult
		if status == http.StatusCreated {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
			require.Equal(t, 1, result.Files)
			require.NotEmpty(t, result.Token)
			require.Equal(t, 600, result.ExpiresIn)
		}
		return result
	}
	download := func(result decryptResult, account, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/system/decrypt?token="+result.Token, nil)
		w := call(r, account, status)
		if status == http.StatusOK {
			kind, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
			require.NoError(t, err)
			require.Equal(t, "attachment", kind)
			require.Equal(t, result.Name, params["filename"])
			require.EqualValues(t, result.Size, w.Body.Len())
		}
		return w
	}

	call(httptest.NewRequest(http.MethodPost, "/system/decrypt", nil), 0, http.StatusUnauthorized)
	decrypt(backup, nil, http.StatusConflict)
	file := decrypt(blob, &key, http.StatusCreated)
	require.Equal(t, filepath.Base(name), file.Name)
	download(file, 0, http.StatusUnauthorized)
	download(file, 2, http.StatusGone)
	value, ok := api.downloads.Load(decryptToken{1, file.Token})
	require.True(t, ok)
	w := download(file, 1, http.StatusOK)
	require.Equal(t, "sample", w.Body.String())
	_, err = value.(*temporaryDownload).file.Stat()
	require.ErrorIs(t, err, os.ErrClosed)
	download(file, 1, http.StatusGone)
	current, err := settings.SyncKey()
	require.NoError(t, err)
	require.Empty(t, current)

	require.NoError(t, settings.UpdateSyncKey(func(string) (string, error) { return key, nil }))
	restored := decrypt(backup, nil, http.StatusCreated)
	require.Equal(t, "fily-backup.zip", restored.Name)
	w = download(restored, 1, http.StatusOK)
	require.Equal(t, "application/zip", w.Header().Get("Content-Type"))
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), restored.Size)
	require.NoError(t, err)
	require.Len(t, archive.File, 3)
	entry, err := archive.Open(filepath.ToSlash(name))
	require.NoError(t, err)
	content, err := io.ReadAll(entry)
	require.NoError(t, err)
	require.NoError(t, entry.Close())
	require.Equal(t, "sample", string(content))
	emptyDir, err := archive.Open("empty")
	require.NoError(t, err)
	require.NoError(t, emptyDir.Close())

	expired := decrypt(blob, nil, http.StatusCreated)
	value, ok = api.downloads.Load(decryptToken{1, expired.Token})
	require.True(t, ok)
	value.(*temporaryDownload).expires = time.Now().Add(-time.Second)
	download(expired, 1, http.StatusGone)
	_, err = value.(*temporaryDownload).file.Stat()
	require.ErrorIs(t, err, os.ErrClosed)

	wrong, err := synced.GenerateKey()
	require.NoError(t, err)
	decrypt(backup, &wrong, http.StatusBadRequest)
	decrypt(blob, &wrong, http.StatusBadRequest)
	empty := ""
	decrypt(blob, &empty, http.StatusBadRequest)
	decrypt("relative", nil, http.StatusBadRequest)
	require.NoError(t, os.Truncate(blob, 16))
	decrypt(backup, nil, http.StatusBadRequest)
	decrypt(blob, nil, http.StatusBadRequest)
	api.downloads.Range(func(_, _ any) bool {
		t.Error("unexpected pending download")
		return false
	})
}

func TestUnusedDownloadExpires(t *testing.T) {
	file, err := newDownloadFile()
	require.NoError(t, err)
	api := NewAPIService(&mockImpl{})
	api.keepDownload(1, &temporaryDownload{
		decryptResult: decryptResult{Token: "unused"},
		file:          file,
		expires:       time.Now().Add(10 * time.Millisecond),
	})
	require.Eventually(t, func() bool {
		_, ok := api.downloads.Load(decryptToken{1, "unused"})
		_, err := file.Stat()
		return !ok && errors.Is(err, os.ErrClosed)
	}, time.Second, 5*time.Millisecond)
}

func TestDecryptSourcePicker(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "one.bin"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "key.txt"), nil, 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "folder.bin"), 0o700))
	api := NewAPIService(NewAPIImpl(nil))
	for _, query := range []string{"", "&include=bin"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/system/dirs?path="+url.QueryEscape(root)+query, nil)
		api.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), "folder.bin")
		require.NotContains(t, w.Body.String(), "key.txt")
		require.Equal(t, query != "", bytes.Contains(w.Body.Bytes(), []byte("one.bin")))
	}
}
