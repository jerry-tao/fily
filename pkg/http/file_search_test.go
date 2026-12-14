package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestSearchFilesFromBucketIndex(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()
	api := NewAPIService(NewAPIImpl(store))
	for _, name := range []string{"Home", "Work"} {
		b := &db.Bucket{Name: name, Location: t.TempDir()}
		b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
		require.NoError(t, err)
		require.NoError(t, store.CreateBucket(b))
		require.NoError(t, os.Mkdir(filepath.Join(b.Location, "秋游"), 0700))
		for _, file := range []string{"秋游/IMG_01.JPG", "秋游/IMGX01.JPG", "秋游/歌.flac", "秋游/清单.TXT", "秋游/短片.mkv", "秋游/备份.zip"} {
			require.NoError(t, os.WriteFile(filepath.Join(b.Location, file), []byte("body only"), 0600))
		}
		require.NoError(t, fs.NewFS(store).IndexBucket(name))
	}
	get := func(q, params string, count int) db.FileSearchPage {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/search/files?q="+url.QueryEscape(q)+params, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		var page db.FileSearchPage
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
		require.NotNil(t, page.Items)
		require.Len(t, page.Items, count)
		return page
	}
	first := get("img_01", "&limit=1", 1)
	require.True(t, first.HasMore)
	require.Equal(t, "image/jpeg", first.Items[0].PreviewType)
	second := get("img_01", "&limit=1&offset=1", 1)
	require.False(t, second.HasMore)
	require.NotEqual(t, first.Items[0].BucketID, second.Items[0].BucketID)
	require.Equal(t, "/秋游/IMG_01.JPG", second.Items[0].Path)
	require.True(t, get("秋游", "&type=folder", 2).Items[0].IsDir)
	require.True(t, get("秋游", "&type=audio", 2).Items[0].PlayableAudio)
	get("秋游", "&type=image&bucketId=1&dir=/秋游", 2)
	require.Equal(t, "video/x-matroska", get("秋游", "&type=video", 2).Items[0].PreviewType)
	get("秋游", "&type=archive", 2)
	get("秋游", "&type=document&minSize=9&maxSize=9&modifiedSince=1", 2)
	get("秋游", "&minSize=10", 0)
	get("秋游", "&modifiedSince=4102444800", 0)
	get("body only", "", 0)
	get("%", "", 0)
}

func TestSearchFilesInvalidParameters(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()
	api := NewAPIService(NewAPIImpl(store))
	for _, q := range []string{"", "q=++", "q=%00", "q=" + strings.Repeat("a+", 33),
		"q=x&limit=101", "q=x&limit=0", "q=x&offset=-1", "q=x&bucketId=0", "q=x&bucketId=x",
		"q=x&dir=/foo", "q=x&bucketId=1&dir=/../a", "q=x&type=unknown", "q=x&minSize=-1",
		"q=x&minSize=8&maxSize=1", "q=x&type=folder&minSize=1", "q=x&modifiedSince=yesterday"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/search/files?"+q, nil))
		require.Equal(t, 400, w.Code, q)
	}
}

func TestSearchFilesCanceledRequest(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/search/files?q=合同", nil)
	NewAPIService(NewAPIImpl(store)).ServeHTTP(w, r.WithContext(ctx))
	require.Equal(t, 408, w.Code)
}
