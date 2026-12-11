package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestCreateDirectoryFromPicker(t *testing.T) {
	api := NewAPIService(&mockImpl{})
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	create := func(parent, name string) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(map[string]string{"parent": parent, "name": name})
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodPost, "/system/dirs", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	name := "照片 & 归档"
	response := create(parent, name)
	require.Equal(t, http.StatusCreated, response.Code)
	var selected fs.Dir
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &selected))
	require.Equal(t, filepath.Join(parent, name), selected.Path)
	require.Equal(t, name, selected.Name)
	require.DirExists(t, selected.Path)
	require.Equal(t, http.StatusConflict, create(parent, name).Code)
	existingFile := filepath.Join(parent, "file")
	require.NoError(t, os.WriteFile(existingFile, []byte("original"), 0o600))
	require.Equal(t, http.StatusConflict, create(parent, "file").Code)
	content, err := os.ReadFile(existingFile)
	require.NoError(t, err)
	require.Equal(t, "original", string(content))

	for _, invalid := range []string{" ", ".", "..", "one/two", `one\two`, "x\x00y"} {
		require.Equal(t, http.StatusBadRequest, create(parent, invalid).Code)
	}
	require.Equal(t, http.StatusBadRequest, create("relative", "child").Code)
	missing := filepath.Join(parent, "missing")
	require.Equal(t, http.StatusNotFound, create(missing, "child").Code)
	require.NoDirExists(t, missing)
	require.Equal(t, http.StatusNotFound, create(existingFile, "child").Code)
}
