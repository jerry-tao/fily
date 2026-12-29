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
	"github.com/jerry-tao/fily/pkg/scraper"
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
	s, err := New(root, database, nil, scraper.NewRegistry())
	require.NoError(t, err)
	s.SetAutoScrape(false, "zh-CN")
	t.Cleanup(func() { require.NoError(t, s.Close()); require.NoError(t, database.Close()) })
	return s, database
}

// Recreate the records written before sources were restricted to whole buckets.
func legacySource(t *testing.T, s *Service, src Source) int {
	t.Helper()
	loc, err := s.location(src)
	require.NoError(t, err)
	_, identity, err := inspectRoot(loc)
	require.NoError(t, err)
	result, err := s.db.Exec("INSERT INTO sources(name,kind,bucket,path,identity) VALUES(?,?,?,?,?)", src.Name, src.Kind, src.BucketID, src.Path, identity)
	require.NoError(t, err)
	id, err := result.LastInsertId()
	require.NoError(t, err)
	s.queue(int(id), nil)
	return int(id)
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
	s, database := testService(t)
	root := filepath.Join(t.TempDir(), "movies")
	put(t, root, "A/Film.mkv", "video")
	put(t, root, "A/Film.nfo", `<movie><title>甲</title><originaltitle>Tomorrow</originaltitle><genre>家庭</genre><genre>喜剧</genre><actor><name>张</name><role>父亲</role></actor><uniqueid type="tmdb">42</uniqueid><thumb>https://example.invalid/a.jpg</thumb></movie>`)
	put(t, root, "A/movie.nfo", "<movie><title>其他</title></movie>")
	put(t, root, "A/poster.jpg", "poster")
	put(t, root, "A/Film-trailer.mp4", "extra")
	put(t, root, "B/同名.mp4", "video")
	put(t, root, "B/同名.nfo", "<movie><title>")
	id := legacySource(t, s, Source{Name: "电影", Kind: "movie", Path: root})
	src := waitScan(t, s, id, "", "ready")
	require.Equal(t, 2, src.Count)
	nested := &db.Bucket{Name: "重复", Location: filepath.Join(root, "A")}
	require.NoError(t, database.CreateBucket(nested))
	_, err := s.Add(Source{BucketID: nested.ID, Kind: "movie"})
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
	require.Eventually(t, func() bool {
		runs, err := database.RecentTaskRuns()
		return err == nil && len(runs) >= 3 && runs[0].Name == "indexMedia" &&
			runs[0].Status == db.TaskFailed && runs[1].Status == db.TaskWarning
	}, time.Second, 10*time.Millisecond)
	notices, err := database.RecentNotifications()
	require.NoError(t, err)
	require.Empty(t, notices, "media scans only update execution history")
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
	id := legacySource(t, s, Source{Name: "Shows", Kind: "show", Path: root})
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
func TestBluRayBucketUsesDiscMetadataAndMainStream(t *testing.T) {
	s, database := testService(t)
	root := t.TempDir()
	const disc = "Movie/CONANBD01/"
	const streams = disc + "BDMV/STREAM/"
	put(t, root, streams+"00000.m2ts", "menu")
	put(t, root, streams+"00022.m2ts", "main feature")
	put(t, root, streams+"00023.m2ts", "extra")
	put(t, root, disc+"movie.nfo", "<movie><title>CONANBD01</title></movie>")
	put(t, root, disc+"BDMV/index.nfo", "<movie><title>计时引爆摩天楼</title><year>1997</year><originaltitle>時計じかけの摩天楼</originaltitle></movie>")
	put(t, root, disc+"poster.jpg", "poster")
	put(t, root, disc+"fanart.jpg", "background")
	put(t, root, "Other/00000.m2ts", "other")
	put(t, root, "Other/00000.nfo", "<movie><title>Standalone</title></movie>")
	marker, err := fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	b := &db.Bucket{Location: root, Name: "MovieE", MarkerID: marker}
	require.NoError(t, database.CreateBucket(b))
	files := fs.NewFSWithHashPolicy(database, func() bool { return false })
	require.NoError(t, files.IndexBucket(b.Name))
	id, err := s.Add(Source{BucketID: b.ID, Kind: "movie"})
	require.NoError(t, err)
	src := waitScan(t, s, id, "", "ready")
	require.Equal(t, 2, src.Count)
	items, err := s.Catalog("movie", "時計じかけ", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	film := items[0]
	require.Equal(t, "计时引爆摩天楼", film.Title)
	require.Equal(t, "1997", film.Year)
	require.Equal(t, disc+"BDMV/index.nfo", film.NFO)
	require.Equal(t, streams+"00022.m2ts", film.Path)
	require.Equal(t, disc+"poster.jpg", film.Poster)
	require.Equal(t, disc+"fanart.jpg", film.Backdrop)
	f, err := s.Open(film.ID, "file")
	require.NoError(t, err)
	require.Equal(t, "00022.m2ts", filepath.Base(f.Name()))
	require.NoError(t, f.Close())
	issues, err := s.Issues(id)
	require.NoError(t, err)
	require.Empty(t, issues)

	// Publishing a new main stream must also retire the old index row.
	put(t, root, streams+"00003.m2ts", "longer main feature")
	changes := fs.PathChanges{streams + "00003.m2ts": false}
	_, _, err = fs.IndexBucketPaths(database, b, changes, false)
	require.NoError(t, err)
	s.BucketChanged(b.ID, changes)
	src = waitScan(t, s, id, src.LastScan, "ready")
	require.Equal(t, 2, src.Count)
	items, err = s.Catalog("movie", "计时", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, streams+"00003.m2ts", items[0].Path)
	_, err = s.item(film.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestBluRayDirectoryFallbacks(t *testing.T) {
	s, _ := testService(t)
	root := t.TempDir()
	put(t, root, "Disc/bdmv/stream/00008.M2TS", "same")
	put(t, root, "Disc/bdmv/stream/00003.m2ts", "size")
	put(t, root, "Disc/bdmv/INDEX.NFO", "<invalid/>")
	put(t, root, "Disc/movie.nfo", "<movie><title>Fallback</title><thumb>art/local.jpg</thumb></movie>")
	put(t, root, "Disc/art/local.jpg", "art")
	put(t, root, "Film (2001)/BDMV/STREAM/00001.m2ts", "no nfo")
	id := legacySource(t, s, Source{Name: "电影", Kind: "movie", Path: root})
	require.Equal(t, 2, waitScan(t, s, id, "", "ready").Count)
	items, err := s.Catalog("movie", "", 0)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "Fallback", items[0].Title)
	require.Equal(t, "Disc/bdmv/stream/00003.m2ts", items[0].Path)
	require.Equal(t, "Disc/art/local.jpg", items[0].Poster)
	require.Equal(t, "Film (2001)", items[1].Title)
	require.Equal(t, "2001", items[1].Year)
	issues, err := s.Issues(id)
	require.NoError(t, err)
	require.Len(t, issues, 2)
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
	id := legacySource(t, s, Source{BucketID: b.ID, Path: "Movies", Kind: "movie", Name: "电影"})
	_, err = s.Add(Source{BucketID: b.ID, Kind: "movie"})
	require.ErrorIs(t, err, ErrOverlap)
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

type blockedIndex struct {
	db.Database
	started chan struct{}
	resume  chan struct{}
}

func (b *blockedIndex) IndexedFiles(id int) ([]*db.File, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-b.resume
	return b.Database.IndexedFiles(id)
}

func TestBucketSelectionAndBackgroundScan(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	defer database.Close()
	bucket := &db.Bucket{Location: t.TempDir(), Name: "剧集"}
	put(t, bucket.Location, "Show/S01E01.mp4", "video")
	put(t, bucket.Location, "Show/tvshow.nfo", "<tvshow><title>山海</title></tvshow>")
	require.NoError(t, database.RegisterBucket(bucket, func(marker string) error {
		_, err := fs.BindBucketMarker(bucket.Location, marker)
		return err
	}))
	files := fs.NewFSWithHashPolicy(database, func() bool { return false })
	require.NoError(t, files.IndexBucket(bucket.Name))
	blocked := &blockedIndex{Database: database, started: make(chan struct{}, 1), resume: make(chan struct{})}
	s, err := New(root, blocked, nil)
	require.NoError(t, err)
	defer s.Close()
	defer func() {
		select {
		case <-blocked.resume:
		default:
			close(blocked.resume)
		}
	}()
	src := Source{BucketID: bucket.ID, Kind: "show"}
	id, err := s.Add(src)
	require.NoError(t, err)
	select {
	case <-blocked.started:
	case <-time.After(3 * time.Second):
		t.Fatal("media scan was not queued")
	}
	running, _ := s.ScanActivity()
	require.Equal(t, 1, running)
	again, err := s.Add(src)
	require.NoError(t, err)
	require.Equal(t, id, again)
	rows, err := s.Sources()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, bucket.Name, rows[0].Name)
	require.Equal(t, ".", rows[0].Path)
	require.Equal(t, "scanning", rows[0].State)
	require.NoError(t, s.Remove(id))
	close(blocked.resume)
	id, err = s.Add(src)
	require.NoError(t, err)
	ready := waitScan(t, s, id, "", "ready")
	require.Equal(t, 1, ready.Count)
	shows, err := s.Catalog("show", "山海", 0)
	require.NoError(t, err)
	require.Len(t, shows, 1)
	bucket.Name = "电视"
	require.NoError(t, database.UpdateBucket(bucket))
	require.NoError(t, s.SyncBuckets())
	renamed, err := s.source(id)
	require.NoError(t, err)
	require.Equal(t, bucket.Name, renamed.Name)
	require.NoError(t, database.DeleteBucket(bucket.ID))
	require.NoError(t, s.SyncBuckets())
	shows, err = s.Catalog("show", "", 0)
	require.NoError(t, err)
	require.Empty(t, shows)
	require.FileExists(t, filepath.Join(bucket.Location, "Show/S01E01.mp4"))
}

func TestOfflineBucketCanBeSelected(t *testing.T) {
	s, database := testService(t)
	b := &db.Bucket{Name: "电影", Location: filepath.Join(t.TempDir(), "offline")}
	require.NoError(t, database.CreateBucket(b))
	id, err := s.Add(Source{BucketID: b.ID, Kind: "movie"})
	require.NoError(t, err)
	waitScan(t, s, id, "", "offline")
	require.NoDirExists(t, b.Location)
}

func TestShowRecognizesRMVB(t *testing.T) {
	s, _ := testService(t)
	root := t.TempDir()
	put(t, root, "Criminal Minds(2005)/tvshow.nfo", "<tvshow><title>犯罪心理</title></tvshow>")
	put(t, root, "Criminal Minds(2005)/S01/season.nfo", "<season><title>季 1</title><seasonnumber>1</seasonnumber></season>")
	put(t, root, "Criminal Minds(2005)/S01/Criminal.Minds.S01E01.rmvb", "episode")
	id := legacySource(t, s, Source{Name: "Shows", Kind: "show", Path: root})
	waitScan(t, s, id, "", "ready")
	shows, err := s.Catalog("show", "犯罪心理", 0)
	require.NoError(t, err)
	require.Len(t, shows, 1)
	d, err := s.Detail(shows[0].ID)
	require.NoError(t, err)
	var season, ep bool
	for _, v := range d.Children {
		if v.Kind == "season" && v.Season == 1 {
			season = true
		}
		if v.Kind == "episode" && v.Season == 1 && v.Episode == 1 && v.Path == "Criminal Minds(2005)/S01/Criminal.Minds.S01E01.rmvb" {
			ep = true
		}
	}
	require.True(t, season && ep)
}

func TestMediaHomeRecentAndPlaybackHistory(t *testing.T) {
	s, _ := testService(t)
	movieRoot := filepath.Join(t.TempDir(), "movies")
	put(t, movieRoot, "Old/Old.mkv", "old")
	put(t, movieRoot, "New/New.mkv", "new")
	t1 := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(movieRoot, "Old/Old.mkv"), t1, t1))
	require.NoError(t, os.Chtimes(filepath.Join(movieRoot, "New/New.mkv"), t2, t2))
	movieSrc := legacySource(t, s, Source{Name: "电影", Kind: "movie", Path: movieRoot})
	waitScan(t, s, movieSrc, "", "ready")

	showRoot := filepath.Join(t.TempDir(), "shows")
	put(t, showRoot, "Series/Season 1/Series.S01E01.mkv", "ep1")
	put(t, showRoot, "Series/Season 1/Series.S01E02.mkv", "ep2")
	require.NoError(t, os.Chtimes(filepath.Join(showRoot, "Series/Season 1/Series.S01E01.mkv"), t1, t1))
	require.NoError(t, os.Chtimes(filepath.Join(showRoot, "Series/Season 1/Series.S01E02.mkv"), t3, t3))
	showSrc := legacySource(t, s, Source{Name: "剧集", Kind: "show", Path: showRoot})
	waitScan(t, s, showSrc, "", "ready")

	home, err := s.Home(1)
	require.NoError(t, err)
	require.Empty(t, home.History)
	require.Len(t, home.Recent, 3)
	require.Equal(t, []string{"Series", "New", "Old"}, []string{home.Recent[0].Title, home.Recent[1].Title, home.Recent[2].Title})

	showDetail, err := s.Detail(home.Recent[0].ID)
	require.NoError(t, err)
	var ep1, ep2 Item
	for _, child := range showDetail.Children {
		if child.Kind == "episode" && child.Episode == 1 {
			ep1 = child
		}
		if child.Kind == "episode" && child.Episode == 2 {
			ep2 = child
		}
	}
	require.NotEmpty(t, ep1.ID)
	require.NotEmpty(t, ep2.ID)
	movieID := home.Recent[1].ID

	require.ErrorIs(t, s.RecordPlayback(1, home.Recent[0].ID, 10, 100), ErrNotPlayable)
	require.NoError(t, s.RecordPlayback(1, ep1.ID, 120, 1800))
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, s.RecordPlayback(1, movieID, 600, 7200))
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, s.RecordPlayback(1, ep2.ID, 45, 1800))
	require.NoError(t, s.RecordPlayback(2, movieID, 30, 7200))

	home, err = s.Home(1)
	require.NoError(t, err)
	require.Len(t, home.History, 2)
	require.Equal(t, ep2.ID, home.History[0].Item.ID)
	require.NotNil(t, home.History[0].Show)
	require.Equal(t, "Series", home.History[0].Show.Title)
	require.Equal(t, float64(45), home.History[0].Position)
	require.Equal(t, movieID, home.History[1].Item.ID)
	require.Nil(t, home.History[1].Show)
	require.Equal(t, float64(600), home.History[1].Position)

	otherHome, err := s.Home(2)
	require.NoError(t, err)
	require.Len(t, otherHome.History, 1)
	require.Equal(t, float64(30), otherHome.History[0].Position)

	detail, err := s.DetailForAccount(movieID, 1)
	require.NoError(t, err)
	require.NotNil(t, detail.History)
	require.Equal(t, float64(600), detail.History.Position)
	require.Equal(t, float64(7200), detail.History.Duration)
}

func TestCatalogPageSortFilterAndFacets(t *testing.T) {
	s, _ := testService(t)
	root := t.TempDir()
	put(t, root, "Alpha/Alpha.mkv", "a")
	put(t, root, "Alpha/Alpha.nfo", `<movie><title>Alpha</title><year>2020</year><rating>7.5</rating><genre>Sci-Fi</genre><genre>Action</genre></movie>`)
	put(t, root, "Beta/Beta.mkv", "b")
	put(t, root, "Beta/Beta.nfo", `<movie><title>Beta</title><year>2024</year><rating>9.1</rating><genre>Drama</genre></movie>`)
	put(t, root, "Gamma/Gamma.mkv", "c")
	put(t, root, "Gamma/Gamma.nfo", `<movie><title>Gamma</title><year>2018</year><rating>8.2</rating><genre>Sci-Fi</genre></movie>`)

	t1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(root, "Alpha/Alpha.mkv"), t1, t1))
	require.NoError(t, os.Chtimes(filepath.Join(root, "Beta/Beta.mkv"), t2, t2))
	require.NoError(t, os.Chtimes(filepath.Join(root, "Gamma/Gamma.mkv"), t3, t3))

	srcID := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, srcID, "", "ready")

	facets, err := s.Facets("movie")
	require.NoError(t, err)
	require.Equal(t, []string{"Action", "Drama", "Sci-Fi"}, facets.Genres)
	require.Equal(t, []string{"2024", "2020", "2018"}, facets.Years)

	byYearDesc, err := s.CatalogPage(CatalogQuery{Kind: "movie", Sort: "year_desc"})
	require.NoError(t, err)
	require.Len(t, byYearDesc, 3)
	require.Equal(t, []string{"Beta", "Alpha", "Gamma"}, []string{byYearDesc[0].Title, byYearDesc[1].Title, byYearDesc[2].Title})

	byRatingDesc, err := s.CatalogPage(CatalogQuery{Kind: "movie", Sort: "rating_desc"})
	require.NoError(t, err)
	require.Equal(t, []string{"Beta", "Gamma", "Alpha"}, []string{byRatingDesc[0].Title, byRatingDesc[1].Title, byRatingDesc[2].Title})

	byAddedDesc, err := s.CatalogPage(CatalogQuery{Kind: "movie", Sort: "added_desc"})
	require.NoError(t, err)
	require.Equal(t, []string{"Gamma", "Beta", "Alpha"}, []string{byAddedDesc[0].Title, byAddedDesc[1].Title, byAddedDesc[2].Title})

	byGenre, err := s.CatalogPage(CatalogQuery{Kind: "movie", Genre: "Sci-Fi", Sort: "year_asc"})
	require.NoError(t, err)
	require.Len(t, byGenre, 2)
	require.Equal(t, []string{"Gamma", "Alpha"}, []string{byGenre[0].Title, byGenre[1].Title})

	byYear, err := s.CatalogPage(CatalogQuery{Kind: "movie", Year: "2024", SourceID: srcID})
	require.NoError(t, err)
	require.Len(t, byYear, 1)
	require.Equal(t, "Beta", byYear[0].Title)
}
