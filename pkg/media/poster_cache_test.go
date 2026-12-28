package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func posterJPEG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for y := range 600 {
		for x := range 600 {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}))
	return buf.Bytes()
}

func TestPosterCacheServesListAndDetailRefreshes(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "movies")
	put(t, root, "A/Film.mkv", "video")
	put(t, root, "A/Film.nfo", "<movie><title>Film</title></movie>")
	posterPath := filepath.Join(root, "A", "poster.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(posterPath), 0755))
	red := posterJPEG(t, color.RGBA{R: 240, G: 20, B: 20, A: 255})
	require.NoError(t, os.WriteFile(posterPath, red, 0644))
	id := legacySource(t, s, Source{Name: "电影", Kind: "movie", Path: root})
	waitScan(t, s, id, "", "ready")
	items, err := s.Catalog("movie", "Film", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	itemID := items[0].ID

	cached, _, ok, err := s.CachedPoster(context.Background(), itemID)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotEmpty(t, cached)

	require.NoError(t, os.Remove(posterPath))
	cachedWithoutSource, _, ok, err := s.CachedPoster(context.Background(), itemID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, cached, cachedWithoutSource)

	blue := posterJPEG(t, color.RGBA{R: 20, G: 20, B: 240, A: 255})
	require.NoError(t, os.WriteFile(posterPath, blue, 0644))
	next := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(posterPath, next, next))

	file, err := s.Open(itemID, "poster")
	require.NoError(t, err)
	info, err := file.Stat()
	require.NoError(t, err)
	refreshed, err := s.Poster(context.Background(), itemID, file, info)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	require.NotEmpty(t, refreshed)
	require.NotEqual(t, cached, refreshed)

	cachedAfterRefresh, _, ok, err := s.CachedPoster(context.Background(), itemID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, refreshed, cachedAfterRefresh)
}
