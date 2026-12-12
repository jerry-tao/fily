package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestCatalogPages(t *testing.T) {
	index := &synced.Index{Items: []synced.IndexItem{{Path: "photos", IsDir: true}}}
	for i := 0; i <= catalogPageSize; i++ {
		index.Items = append(index.Items, synced.IndexItem{Path: fmt.Sprintf("photos/照片%d.JPG", i)})
	}
	catalog := backupCatalog{index: index}
	root := catalog.page(catalogRequest{})
	require.Equal(t, 1, root.Total)
	require.True(t, root.Entries[0].IsDir)
	first := catalog.page(catalogRequest{Folder: "photos"})
	require.Len(t, first.Entries, catalogPageSize)
	require.Equal(t, catalogPageSize+1, first.Total)
	last := catalog.page(catalogRequest{Query: " .jpg ", Offset: catalogPageSize})
	require.Len(t, last.Entries, 1)
	require.Equal(t, "photos/照片50.JPG", last.Entries[0].Path)
	require.Empty(t, catalog.page(catalogRequest{Folder: "photo"}).Entries)
}

func TestExpiredBackupCatalog(t *testing.T) {
	api := NewAPIService(&mockImpl{})
	id := decryptToken{1, "expired"}
	api.indexes.Store(id, &backupCatalog{expires: time.Now().Add(-time.Second)})
	_, err := api.getCatalog(id)
	require.Error(t, err)
}

func TestDecryptFromCatalogAndUpload(t *testing.T) {
	key, err := synced.GenerateKey()
	require.NoError(t, err)
	source, backup := t.TempDir(), t.TempDir()
	for _, folder := range []string{"a", "b"} {
		require.NoError(t, os.Mkdir(filepath.Join(source, folder), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(source, folder, "报告.txt"), []byte(folder), 0600))
	}
	service, err := synced.NewService(&synced.Config{
		Location: source, Encrypt: synced.EncryptConfig{Key: key},
		Target: []synced.Target{{Location: backup, Encrypted: true}},
	})
	require.NoError(t, err)
	require.NoError(t, service.Sync())
	index, err := service.ReadIndex(backup)
	require.NoError(t, err)
	a, ok := index.IndexPath("a/报告.txt")
	require.True(t, ok)
	b, ok := index.IndexPath("b/报告.txt")
	require.True(t, ok)
	objectA := filepath.Join(backup, a.Target)
	encrypted, err := os.ReadFile(objectA)
	require.NoError(t, err)
	// A missing unrelated object must not prevent browsing or restoring A.
	require.NoError(t, os.Remove(filepath.Join(backup, b.Target)))

	api := NewAPIService(&mockImpl{})
	call := func(r *http.Request, account int, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountContextKey{}, account)))
		require.Equal(t, status, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, w.Body.String(), key)
		require.NotContains(t, w.Body.String(), a.Target)
		return w.Body.Bytes()
	}
	post := func(endpoint string, input any, account, status int) []byte {
		t.Helper()
		raw, err := json.Marshal(input)
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		return call(r, account, status)
	}
	checkFile := func(data []byte) {
		t.Helper()
		var result decryptResult
		require.NoError(t, json.Unmarshal(data, &result))
		require.Equal(t, "报告.txt", result.Name)
		req := httptest.NewRequest(http.MethodGet, "/system/decrypt?token="+result.Token, nil)
		require.Equal(t, "a", string(call(req, 1, http.StatusOK)))
	}
	const endpoint = "/system/decrypt/index"
	wrong, err := synced.GenerateKey()
	require.NoError(t, err)
	post(endpoint, catalogRequest{Source: backup, Key: &wrong}, 1, 400)
	var page catalogPage
	require.NoError(t, json.Unmarshal(post(endpoint, catalogRequest{Source: backup, Key: &key}, 1, 200), &page))
	require.Len(t, page.Entries, 2)
	require.NotEmpty(t, page.Token)
	search := catalogRequest{Token: page.Token, Query: "报告.TXT"}
	post(endpoint, search, 2, 410)
	require.NoError(t, json.Unmarshal(post(endpoint, search, 1, 200), &page))
	require.Len(t, page.Entries, 2)
	for _, path := range []string{"../escape", "a", b.Path} {
		post("/system/decrypt", decryptRequest{IndexToken: page.Token, Key: &key, Path: path}, 1, 400)
	}
	selected := decryptRequest{IndexToken: page.Token, Key: &key, Path: a.Path}
	post("/system/decrypt", selected, 2, 410)
	checkFile(post("/system/decrypt", selected, 1, 201))
	// Even a valid object encrypted with the same key must match the index.
	require.NoError(t, os.WriteFile(filepath.Join(backup, b.Target), encrypted, 0600))
	post("/system/decrypt", decryptRequest{IndexToken: page.Token, Key: &key, Path: b.Path}, 1, 400)
	call(httptest.NewRequest(http.MethodDelete, endpoint+"?token="+page.Token, nil), 1, 204)
	post("/system/decrypt", selected, 1, 410)

	upload := func(blob []byte, secret string, status int) []byte {
		t.Helper()
		body := new(bytes.Buffer)
		form := multipart.NewWriter(body)
		require.NoError(t, form.WriteField("key", secret))
		part, err := form.CreateFormFile("file", "renamed.bin")
		require.NoError(t, err)
		_, err = part.Write(blob)
		require.NoError(t, err)
		require.NoError(t, form.Close())
		r := httptest.NewRequest(http.MethodPost, "/system/decrypt/upload", body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		return call(r, 1, status)
	}
	upload(encrypted, wrong, 400)
	upload(encrypted[:len(encrypted)-1], key, 400)
	checkFile(upload(encrypted, key, 201))
}
