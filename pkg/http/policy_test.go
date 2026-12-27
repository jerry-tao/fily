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
	"github.com/stretchr/testify/require"
)

func TestAPIEnforcesAccessPolicy(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(allowed, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))

	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()

	policy, err := fs.NewAccessPolicy(fs.AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{allowed},
		BlockSystemDirs: false,
	})
	require.NoError(t, err)

	api := NewAPIService(NewAPIImplWithPolicy(database, policy))

	// 1. Listing "/" returns only allowed roots and sets restricted=true.
	req := httptest.NewRequest(http.MethodGet, "/system/dirs?path=/", nil)
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var listing struct {
		Files      []fs.Dir `json:"files"`
		Restricted bool     `json:"restricted"`
		Parent     string   `json:"parent"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listing))
	require.True(t, listing.Restricted)
	require.Equal(t, "/", listing.Parent)
	require.Len(t, listing.Files, 1)

	resolvedRoot := listing.Files[0].Path

	// 2. Listing an outside directory returns 403.
	req = httptest.NewRequest(http.MethodGet, "/system/dirs?path="+outside, nil)
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 3. Creating a directory outside allowed root returns 403.
	body, _ := json.Marshal(map[string]string{"parent": outside, "name": "hack"})
	req = httptest.NewRequest(http.MethodPost, "/system/dirs", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 4. Creating a directory inside allowed root succeeds.
	body, _ = json.Marshal(map[string]string{"parent": resolvedRoot, "name": "photos"})
	req = httptest.NewRequest(http.MethodPost, "/system/dirs", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	// 5. Registering a bucket outside allowed root returns 403.
	bucketBody, _ := json.Marshal(map[string]string{"name": "bad", "location": outside})
	req = httptest.NewRequest(http.MethodPost, "/buckets", bytes.NewReader(bucketBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
}
