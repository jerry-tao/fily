package http

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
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
	bucket := &db.Bucket{Name: "Movies", Location: folder}
	require.NoError(t, catalog.RegisterBucket(bucket, func(marker string) error {
		_, err := fs.BindBucketMarker(folder, marker)
		return err
	}))
	require.NoError(t, fs.NewFSWithHashPolicy(catalog, func() bool { return false }).IndexBucket(bucket.Name))
	indexing := true
	api := NewMediaAPI(library, func(id int) bool { return id == bucket.ID && indexing })
	add := func(src media.Source) int {
		body, err := json.Marshal(src)
		require.NoError(t, err)
		r := httptest.NewRequest("POST", "/sources", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, 400, add(media.Source{Name: "Movies", Kind: "movie", Path: folder}))
	require.Equal(t, 400, add(media.Source{BucketID: bucket.ID, Kind: "movie", Path: "subfolder"}))
	require.Equal(t, 400, add(media.Source{BucketID: bucket.ID, Kind: "music"}))
	require.Equal(t, 201, add(media.Source{BucketID: bucket.ID, Kind: "movie"}))
	require.Equal(t, 409, add(media.Source{BucketID: bucket.ID, Kind: "show"}))
	var id string
	require.Eventually(t, func() bool {
		items, err := library.Catalog("movie", "", 0)
		if err != nil || len(items) != 1 {
			return false
		}
		id = items[0].ID
		return true
	}, 10*time.Second, 25*time.Millisecond)
	state := func() string {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/sources", nil))
		var sources []media.Source
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &sources))
		require.Len(t, sources, 1)
		return sources[0].State
	}
	require.Eventually(t, func() bool { return state() == "indexing" }, time.Second, 10*time.Millisecond)
	indexing = false
	require.Equal(t, "ready", state())
	accounts := catalog.Accounts()
	admin, err := accounts.CreateFirstAdmin("user", "password")
	require.NoError(t, err)
	session, err := accounts.NewSession(admin.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	handler := NewAuth(accounts).Protect(api)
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
	for _, role := range []string{"poster", "file", "download", "tracks", "tracks/a0?start=0", "tracks/s0?start=0"} {
		require.Equal(t, 401, get(role, false, "").Code)
	}
	for _, path := range []string{"tracks/a0?start=-1", "tracks/s0?start=invalid", "tracks/0:v?start=0", "tracks/e123?start=0"} {
		require.Equal(t, 400, get(path, true, "").Code)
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
	// Verify home and playback history endpoints require authentication and persist progress.
	unauthHome := httptest.NewRecorder()
	handler.ServeHTTP(unauthHome, httptest.NewRequest("GET", "/home", nil))
	require.Equal(t, 401, unauthHome.Code)

	saveReq := httptest.NewRequest("PUT", "/items/"+id+"/history", bytes.NewReader([]byte(`{"position":125.5,"duration":3600}`)))
	saveReq.Header.Set("Content-Type", "application/json")
	saveReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	saveResp := httptest.NewRecorder()
	handler.ServeHTTP(saveResp, saveReq)
	require.Equal(t, 200, saveResp.Code)

	homeReq := httptest.NewRequest("GET", "/home", nil)
	homeReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	homeResp := httptest.NewRecorder()
	handler.ServeHTTP(homeResp, homeReq)
	require.Equal(t, 200, homeResp.Code)
	var home media.Home
	require.NoError(t, json.Unmarshal(homeResp.Body.Bytes(), &home))
	require.Len(t, home.Recent, 1)
	require.Equal(t, id, home.Recent[0].ID)
	require.Len(t, home.History, 1)
	require.Equal(t, id, home.History[0].Item.ID)
	require.Equal(t, 125.5, home.History[0].Position)

	detailReq := httptest.NewRequest("GET", "/items/"+id, nil)
	detailReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	detailResp := httptest.NewRecorder()
	handler.ServeHTTP(detailResp, detailReq)
	require.Equal(t, 200, detailResp.Code)
	var detail media.Detail
	require.NoError(t, json.Unmarshal(detailResp.Body.Bytes(), &detail))
	require.NotNil(t, detail.History)
	require.Equal(t, 125.5, detail.History.Position)

	require.NoError(t, os.Remove(filepath.Join(folder, "film.mkv")))
	require.Equal(t, 404, get("file", true, "").Code)
}
