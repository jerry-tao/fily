package fily

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/http"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/stretchr/testify/require"
)

func TestSimilarImageNotification(t *testing.T) {
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	require.NoError(t, settings.Register(*defaultSettings["Duplicates"]))
	cron.Init(t.TempDir())
	t.Cleanup(func() { cron.RemoveTask(duplicateJobName) })
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	bucket := func(name string) *db.Bucket {
		t.Helper()
		b := &db.Bucket{Name: name, Location: t.TempDir()}
		b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
		require.NoError(t, err)
		require.NoError(t, store.CreateBucket(b))
		return b
	}
	originals, exports := bucket("originals"), bucket("exports")
	picture := func(width, height int, mirror bool) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for y := range height {
			for x := range width {
				r := uint8(240 * x / width)
				if mirror {
					r = 240 - r
				}
				img.SetRGBA(x, y, color.RGBA{R: r, G: uint8(240 * y / height), B: 50, A: 255})
			}
		}
		return img
	}
	write := func(b *db.Bucket, name string, data []byte) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(b.Location, name), data, 0600))
	}
	var original, small, reversed bytes.Buffer
	require.NoError(t, png.Encode(&original, picture(320, 240, false)))
	require.NoError(t, jpeg.Encode(&small, picture(64, 48, false), &jpeg.Options{Quality: 65}))
	require.NoError(t, png.Encode(&reversed, picture(160, 120, true)))
	write(originals, "original.png", original.Bytes())
	write(exports, "copy.png", original.Bytes())
	write(exports, "small.JPG", small.Bytes())
	write(exports, "other.png", reversed.Bytes())
	write(exports, "generated.thumbnail.jpg", original.Bytes())
	write(exports, "corrupt.png", []byte("broken"))
	index := fs.NewFS(store)
	require.NoError(t, index.IndexBucket(originals.Name))
	require.NoError(t, index.IndexBucket(exports.Name))

	s := &Service{db: store, buckets: make(map[int]*bucketWorker)}
	api := http.NewAPIService(http.NewAPIImpl(store))
	api.RegisterDuplicates(store, s.detectDuplicates)
	call := func(method, path, body string, code int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	call("PUT", "/system/schedules", `{"task":"detectDuplicates","schedule":"0 2 * * *","similarImages":true}`, 200)
	require.NoError(t, s.setDuplicateSchedule())
	call("POST", "/system/duplicates/scan", "", 204)
	items, err := store.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.True(t, items[0].HasSimilarImages)
	require.Empty(t, items[0].DuplicateState)
	require.Contains(t, items[0].Content, "已比较 4 张")
	require.Contains(t, items[0].Content, "1 张图片无法读取")
	url := fmt.Sprintf("/system/duplicates/similar-images/%d", items[0].ID)
	var groups [][]db.SimilarImage
	require.NoError(t, json.Unmarshal(call("GET", url, "", 200), &groups))
	require.Len(t, groups, 1)
	var paths []string
	for _, file := range groups[0] {
		paths = append(paths, file.Bucket+file.Path)
	}
	require.ElementsMatch(t, []string{"originals/original.png", "exports/copy.png", "exports/small.JPG"}, paths)
	call("POST", url, "", 405)
	call("POST", fmt.Sprintf("/system/duplicates/%d", items[0].ID), "", 404)

	// Removing the exact copy and replacing the encoded variant must leave no
	// match. The previous report remains a snapshot of its own scan.
	require.NoError(t, os.Remove(filepath.Join(exports.Location, "copy.png")))
	smallFile, err := store.GetFile(exports.ID, "/small.JPG")
	require.NoError(t, err)
	require.Empty(t, smallFile.Checksum)
	write(exports, "small.JPG", bytes.Repeat([]byte("x"), small.Len()))
	require.NoError(t, os.Chtimes(filepath.Join(exports.Location, "small.JPG"), smallFile.ModTime, smallFile.ModTime))
	_, retry, err := fs.IndexBucketPaths(store, exports, fs.PathChanges{"small.JPG": false}, false)
	require.NoError(t, err)
	require.Empty(t, retry)
	require.NoError(t, index.IndexBucket(exports.Name))
	call("POST", "/system/duplicates/scan", "", 204)
	items, err = store.RecentNotifications()
	require.NoError(t, err)
	require.False(t, items[0].HasSimilarImages)
	require.Contains(t, items[0].Content, "未发现相似图片")
	require.Contains(t, items[0].Content, "2 张图片无法读取")
	call("GET", url, "", 200)
}
