package media

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func put(t *testing.T, root, rel, data string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0755))
	require.NoError(t, os.WriteFile(filename, []byte(data), 0644))
}
func testService(t *testing.T) (*Service, db.Database) {
	t.Helper()
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	s, err := New(root, database, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()); require.NoError(t, database.Close()) })
	return s, database
}
func waitScan(t *testing.T, s *Service, id int, previous, state string) Source {
	t.Helper()
	var src Source
	require.Eventually(t, func() bool {
		var err error
		src, err = s.source(id)
		return err == nil && src.State == state && (state != "ready" || src.LastScan != previous)
	}, 12*time.Second, 25*time.Millisecond)
	return src
}
func TestMovieSourceRefreshAndDisconnect(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "movies")
	put(t, root, "A/Film.mkv", "video")
	put(t, root, "A/Film.nfo", `<movie><title>甲</title><originaltitle>Tomorrow</originaltitle><genre>家庭</genre><genre>喜剧</genre><actor><name>张</name><role>父亲</role></actor><uniqueid type="tmdb">42</uniqueid><thumb>https://example.invalid/a.jpg</thumb></movie>`)
	put(t, root, "A/movie.nfo", "<movie><title>其他</title></movie>")
	put(t, root, "A/poster.jpg", "poster")
	put(t, root, "A/Film-trailer.mp4", "extra")
	put(t, root, "B/同名.mp4", "video")
	put(t, root, "B/同名.nfo", "<movie><title>")
	id, err := s.Add(Source{Name: "电影", Kind: "movie", Path: root})
	require.NoError(t, err)
	src := waitScan(t, s, id, "", "ready")
	require.Equal(t, 2, src.Count)
	_, err = s.Add(Source{Name: "重复", Kind: "movie", Path: filepath.Join(root, "A")})
	require.ErrorIs(t, err, ErrOverlap)
	items, err := s.Catalog("movie", "tomorrow", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	film := items[0]
	require.Equal(t, "甲", film.Title)
	require.Equal(t, "A/poster.jpg", film.Poster)
	require.Equal(t, "42", film.ExternalIDs["tmdb"])
	require.Equal(t, []Actor{{"张", "父亲"}}, film.Actors)
	require.Len(t, film.Genres, 2)
	issues, err := s.Issues(id)
	require.NoError(t, err)
	require.Len(t, issues, 1)
	put(t, root, "A/Second.mkv", "two")
	put(t, root, "A/Film.nfo", "<movie><title>更新</title></movie>")
	require.NoError(t, os.Remove(filepath.Join(root, "B/同名.mp4")))
	require.NoError(t, s.Refresh(id))
	src = waitScan(t, s, id, src.LastScan, "ready")
	film, err = s.item(film.ID)
	require.NoError(t, err)
	require.Equal(t, "更新", film.Title)
	require.Empty(t, film.Poster)
	require.Equal(t, 2, src.Count)
	issues, err = s.Issues(id)
	require.NoError(t, err)
	require.Contains(t, issues, Issue{"A/movie.nfo", "多部电影共用目录，通用 NFO 归属不明"})
	require.NoError(t, os.Rename(root, root+".detached"))
	require.NoError(t, os.Mkdir(root, 0755)) // Same mount point now shows a different empty directory.
	require.NoError(t, s.Refresh(id))
	offline := waitScan(t, s, id, "", "offline")
	require.Equal(t, 2, offline.Count)
	_, err = s.Open(film.ID, "file")
	require.ErrorIs(t, err, ErrOffline)
	require.NoError(t, os.Remove(root))
	require.NoError(t, os.Rename(root+".detached", root))
	require.NoError(t, s.Refresh(id))
	src = waitScan(t, s, id, src.LastScan, "ready")
	require.Equal(t, 2, src.Count)
	require.NoError(t, s.Remove(id))
	_, err = s.item(film.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, err = os.Stat(filepath.Join(root, "A/Film.mkv"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, fs.BucketMarkerName))
	require.True(t, errors.Is(err, os.ErrNotExist))
}
func TestShowHierarchyAndSourceBoundary(t *testing.T) {
	s, _ := testService(t)
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	require.NoError(t, os.WriteFile(outside, []byte("other"), 0644))
	put(t, root, "Show/tvshow.nfo", "<tvshow><title>山海</title><thumb>"+outside+"</thumb></tvshow>")
	put(t, root, "Show/Specials/S00E01.mkv", "special")
	put(t, root, "Show/Season 01/season.nfo", "<season><title>第一季</title><seasonnumber>1</seasonnumber></season>")
	put(t, root, "Show/Season 01/S01E01-E02.mkv", "double")
	put(t, root, "Show/Season 01/S01E03.mkv", "three")
	put(t, root, "Show/Season 01/S01E03.nfo", "<episodedetails><title>新生</title><season>1</season><episode>4</episode></episodedetails>")
	put(t, root, "Show/Unknown.mkv", "unknown")
	put(t, root, "Show/extras/trailer.mkv", "extra")
	id, err := s.Add(Source{Name: "Shows", Kind: "show", Path: root})
	require.NoError(t, err)
	waitScan(t, s, id, "", "ready")
	shows, err := s.Catalog("show", "新生", 0)
	require.NoError(t, err)
	require.Len(t, shows, 1)
	d, err := s.Detail(shows[0].ID)
	require.NoError(t, err)
	require.Empty(t, d.Item.Poster)
	var double, special, unknown, season bool
	for _, v := range d.Children {
		switch v.Title {
		case "第一季":
			season = v.Kind == "season" && v.Season == 1
		case "S00E01":
			special = v.Season == 0 && v.Episode == 1
		case "Unknown":
			unknown = v.Season == -1
		case "S01E01-E02":
			double = v.EndEpisode == 2 && v.Episode == 1
		case "新生":
			require.Equal(t, 4, v.Episode)
			ep, err := s.Detail(v.ID)
			require.NoError(t, err)
			require.Equal(t, d.Item.ID, ep.Show.ID)
		}
	}
	require.True(t, season && double && special && unknown)
	require.Len(t, d.Children, 7)
}
func TestBucketSubdirectoryIncrementalRefresh(t *testing.T) {
	s, database := testService(t)
	root := t.TempDir()
	put(t, root, "Movies/A/A.mkv", "A")
	put(t, root, "Movies/B/B.mkv", "B")
	put(t, root, "Other/H.mp4", "other")
	marker, err := fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	b := &db.Bucket{Location: root, Name: "片库", MarkerID: marker}
	require.NoError(t, database.CreateBucket(b))
	files := fs.NewFSWithHashPolicy(database, func() bool { return false })
	require.NoError(t, files.IndexBucket(b.Name))
	id, err := s.Add(Source{BucketID: b.ID, Path: "Movies", Kind: "movie", Name: "电影"})
	require.NoError(t, err)
	src := waitScan(t, s, id, "", "ready")
	require.Equal(t, 2, src.Count)
	put(t, root, "Movies/A/A.nfo", "<movie><title>版本二</title></movie>")
	changes := fs.PathChanges{"Movies/A/A.nfo": false}
	_, _, err = fs.IndexBucketPaths(database, b, changes, false)
	require.NoError(t, err)
	s.BucketChanged(b.ID, changes)
	src = waitScan(t, s, id, src.LastScan, "ready")
	require.Equal(t, 2, src.Count)
	entries, err := s.Catalog("movie", "版本二", 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.NoError(t, os.Remove(filepath.Join(root, "Movies/B/B.mkv")))
	changes = fs.PathChanges{"Movies/B/B.mkv": true}
	_, _, err = fs.IndexBucketPaths(database, b, changes, false)
	require.NoError(t, err)
	s.BucketChanged(b.ID, changes)
	src = waitScan(t, s, id, src.LastScan, "ready")
	require.Equal(t, 1, src.Count)
}
