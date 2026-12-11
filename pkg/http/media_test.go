package http

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/stretchr/testify/require"
)

func TestMediaReadsUseSessionAndOriginalByteRanges(t *testing.T) {
	root := t.TempDir()
	catalog, err := db.Initialize(root)
	require.NoError(t, err)
	defer catalog.Close()
	library, err := media.New(root, catalog, nil)
	require.NoError(t, err)
	defer library.Close()
	folder := t.TempDir()
	content := []byte("movie container bytes")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "film.mkv"), content, 0644))
	var poster bytes.Buffer
	require.NoError(t, jpeg.Encode(&poster, image.NewRGBA(image.Rect(0, 0, 540, 720)), nil))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "poster.jpg"), poster.Bytes(), 0644))
	_, err = library.Add(media.Source{Name: "Movies", Kind: "movie", Path: folder})
	require.NoError(t, err)
	var id string
	require.Eventually(t, func() bool {
		items, err := library.Catalog("movie", "", 0)
		if err != nil || len(items) != 1 {
			return false
		}
		id = items[0].ID
		return true
	}, 10*time.Second, 25*time.Millisecond)
	accounts := catalog.Accounts()
	admin, err := accounts.CreateFirstAdmin("user", "password")
	require.NoError(t, err)
	session, err := accounts.NewSession(admin.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	handler := NewAuth(accounts).Protect(NewMediaAPI(library))
	get := func(role string, signedIn bool, span string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/items/"+id+"/"+role, nil)
		if signedIn {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		if span != "" {
			req.Header.Set("Range", span)
		}
		rw := httptest.NewRecorder()
		handler.ServeHTTP(rw, req)
		return rw
	}
	for _, role := range []string{"poster", "file", "download"} {
		require.Equal(t, 401, get(role, false, "").Code)
	}
	part := get("file", true, "bytes=4-8")
	require.Equal(t, 206, part.Code)
	require.Equal(t, "bytes 4-8/21", part.Header().Get("Content-Range"))
	require.Equal(t, content[4:9], part.Body.Bytes())
	download := get("download", true, "")
	require.Contains(t, download.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, content, download.Body.Bytes())
	for range 2 {
		img := get("poster", true, "")
		require.Equal(t, 200, img.Code)
		require.Equal(t, "image/jpeg", img.Header().Get("Content-Type"))
		scaled, err := jpeg.Decode(img.Body)
		require.NoError(t, err)
		require.Equal(t, 480, scaled.Bounds().Dy())
	}
	require.NoError(t, os.Remove(filepath.Join(folder, "film.mkv")))
	require.Equal(t, 404, get("file", true, "").Code)
}
