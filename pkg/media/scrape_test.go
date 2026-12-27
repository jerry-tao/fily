package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/stretchr/testify/require"
)

type fakeVideoProvider struct {
	id         string
	candidates []scraper.Candidate
	videos     map[string]*scraper.VideoMetadata
}

func (f *fakeVideoProvider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		ID:           f.id,
		Name:         "FakeVideo",
		Kinds:        []scraper.Kind{scraper.KindMovie, scraper.KindShow, scraper.KindSeason, scraper.KindEpisode},
		Capabilities: []scraper.Capability{scraper.CapMetadata, scraper.CapArtwork},
	}
}
func (f *fakeVideoProvider) Configure(scraper.Config) error { return nil }
func (f *fakeVideoProvider) Test(context.Context) error     { return nil }
func (f *fakeVideoProvider) Search(context.Context, scraper.SearchQuery) ([]scraper.Candidate, error) {
	return f.candidates, nil
}
func (f *fakeVideoProvider) FetchVideo(_ context.Context, req scraper.LookupRequest) (*scraper.VideoMetadata, error) {
	key := string(req.Kind) + ":" + req.ID
	if req.Season != nil {
		key += ":s" + string(rune('0'+*req.Season))
	}
	if req.Episode != nil {
		key += ":e" + string(rune('0'+*req.Episode))
	}
	if v, ok := f.videos[key]; ok {
		return v, nil
	}
	return nil, scraper.ErrNotFound
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}

func TestCleanVideoSearchTitle(t *testing.T) {
	title, year := cleanVideoSearchTitle("Inception.2010.1080p.BluRay.x264.mkv")
	require.Equal(t, "Inception", title)
	require.Equal(t, 2010, year)

	title2, year2 := cleanVideoSearchTitle("盗梦空间 (2010) [4K HDR]")
	require.Equal(t, "盗梦空间", title2)
	require.Equal(t, 2010, year2)
}

func TestScrapeMovieApplyAndRescan(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "movies")
	put(t, root, "Inception (2010)/Inception.2010.1080p.BluRay.mkv", "fake-video")

	srcID := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, srcID, "", "ready")

	items, err := s.Catalog("movie", "", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	movie := items[0]

	jpegBytes := makeTestJPEG(t)
	s.downloadClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes)
			return w.Result(), nil
		}),
	}

	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(&fakeVideoProvider{
		id: "fake",
		candidates: []scraper.Candidate{{
			ProviderID: "fake",
			ID:         "27205",
			Kind:       scraper.KindMovie,
			Title:      "盗梦空间",
			Year:       "2010",
		}},
		videos: map[string]*scraper.VideoMetadata{
			"movie:27205": {
				ProviderID:    "fake",
				Kind:          scraper.KindMovie,
				Title:         "盗梦空间",
				OriginalTitle: "Inception",
				Year:          "2010",
				Plot:          "进入梦境",
				Rating:        "8.4",
				Aired:         "2010-07-16",
				Genres:        []string{"科幻", "动作"},
				Directors:     []string{"Christopher Nolan"},
				Actors:        []scraper.Actor{{Name: "Leonardo DiCaprio", Role: "Cobb"}},
				ExternalIDs:   scraper.ExternalIDs{"tmdb": "27205", "imdb": "tt1375666"},
				Artworks: []scraper.Artwork{
					{Type: scraper.ArtworkPoster, URL: "https://img.test/poster.jpg"},
					{Type: scraper.ArtworkBackdrop, URL: "https://img.test/backdrop.jpg"},
				},
			},
		},
	}))
	s.SetScrapers(reg)

	searchRes, err := s.ScrapeSearch(context.Background(), ScrapeSearchRequest{ItemID: movie.ID})
	require.NoError(t, err)
	require.Equal(t, "Inception", searchRes.Query.Title)
	require.Equal(t, 2010, searchRes.Query.Year)
	require.Len(t, searchRes.Candidates, 1)

	fetched, err := s.ScrapeFetch(context.Background(), ScrapeFetchRequest{
		ProviderID: "fake",
		ID:         "27205",
		Kind:       scraper.KindMovie,
	})
	require.NoError(t, err)
	require.Equal(t, "盗梦空间", fetched.Title)

	applyRes, err := s.ApplyScrape(context.Background(), 1, movie.ID, ApplyScrapeRequest{
		Title:           fetched.Title,
		Original:        fetched.OriginalTitle,
		Year:            fetched.Year,
		Plot:            fetched.Plot,
		Rating:          fetched.Rating,
		Aired:           fetched.Aired,
		Genres:          fetched.Genres,
		Directors:       fetched.Directors,
		Actors:          []Actor{{Name: "Leonardo DiCaprio", Role: "Cobb"}},
		ExternalIDs:     fetched.ExternalIDs,
		PosterURL:       "https://img.test/poster.jpg",
		BackdropURL:     "https://img.test/backdrop.jpg",
		DownloadArtwork: true,
	})
	require.NoError(t, err)
	require.Empty(t, applyRes.Warnings)
	require.Equal(t, "盗梦空间", applyRes.Detail.Item.Title)
	require.Equal(t, "Inception", applyRes.Detail.Item.Original)
	require.Equal(t, "8.4", applyRes.Detail.Item.Rating)
	require.NotEmpty(t, applyRes.Detail.Item.NFO)
	require.NotEmpty(t, applyRes.Detail.Item.Poster)
	require.NotEmpty(t, applyRes.Detail.Item.Backdrop)

	_, err = os.Stat(filepath.Join(root, filepath.FromSlash(applyRes.NFOPath)))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, filepath.FromSlash(applyRes.PosterPath)))
	require.NoError(t, err)

	// Force a full rescan and ensure the written NFO and artwork are read back identically.
	prevSrc, err := s.source(srcID)
	require.NoError(t, err)
	require.NoError(t, s.Refresh(srcID))
	waitScan(t, s, srcID, prevSrc.LastScan, "ready")

	detail, err := s.Detail(movie.ID)
	require.NoError(t, err)
	require.Equal(t, "盗梦空间", detail.Item.Title)
	require.Equal(t, "tt1375666", detail.Item.ExternalIDs["imdb"])
	require.Equal(t, applyRes.PosterPath, detail.Item.Poster)
	require.Equal(t, applyRes.BackdropPath, detail.Item.Backdrop)
}

func TestScrapeShowWithEpisodes(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "shows")
	put(t, root, "Breaking Bad/Season 01/Breaking.Bad.S01E01.mkv", "fake-ep1")

	srcID := legacySource(t, s, Source{Name: "Shows", Kind: "show", Path: root})
	waitScan(t, s, srcID, "", "ready")

	shows, err := s.Catalog("show", "", 0)
	require.NoError(t, err)
	require.Len(t, shows, 1)
	show := shows[0]

	jpegBytes := makeTestJPEG(t)
	s.downloadClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes)
			return w.Result(), nil
		}),
	}

	s1, e1 := 1, 1
	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(&fakeVideoProvider{
		id: "fake",
		videos: map[string]*scraper.VideoMetadata{
			"season:1396:s1": {
				ProviderID: "fake",
				Kind:       scraper.KindSeason,
				Title:      "第 1 季",
				Plot:       "第一季简介",
				Season:     &s1,
				Artworks:   []scraper.Artwork{{Type: scraper.ArtworkPoster, URL: "https://img.test/s1.jpg"}},
			},
			"episode:1396:s1:e1": {
				ProviderID: "fake",
				Kind:       scraper.KindEpisode,
				Title:      "试播集",
				Plot:       "第一集简介",
				Aired:      "2008-01-20",
				Rating:     "8.3",
				Season:     &s1,
				Episode:    &e1,
				Artworks:   []scraper.Artwork{{Type: scraper.ArtworkThumb, URL: "https://img.test/ep1.jpg"}},
			},
		},
	}))
	s.SetScrapers(reg)

	res, err := s.ApplyScrape(context.Background(), 1, show.ID, ApplyScrapeRequest{
		Title:           "绝命毒师",
		Original:        "Breaking Bad",
		Year:            "2008",
		Plot:            "化学老师的故事",
		Rating:          "9.0",
		ExternalIDs:     map[string]string{"tmdb": "1396"},
		PosterURL:       "https://img.test/show.jpg",
		DownloadArtwork: true,
		ScrapeEpisodes:  true,
		ProviderID:      "fake",
		ProviderItemID:  "1396",
	})
	require.NoError(t, err)
	require.Equal(t, "绝命毒师", res.Detail.Item.Title)
	require.Equal(t, 1, res.UpdatedSeasons)
	require.Equal(t, 1, res.UpdatedEpisodes)

	var foundEp *Item
	for i := range res.Detail.Children {
		if res.Detail.Children[i].Kind == "episode" {
			foundEp = &res.Detail.Children[i]
		}
	}
	require.NotNil(t, foundEp)
	require.Equal(t, "试播集", foundEp.Title)
	require.Equal(t, "第一集简介", foundEp.Plot)
	require.NotEmpty(t, foundEp.NFO)
	require.NotEmpty(t, foundEp.Poster)
}

type queryRecordingProvider struct {
	fakeVideoProvider
	queries []scraper.SearchQuery
	onQuery func(scraper.SearchQuery) []scraper.Candidate
}

func (p *queryRecordingProvider) Search(_ context.Context, q scraper.SearchQuery) ([]scraper.Candidate, error) {
	p.queries = append(p.queries, q)
	if p.onQuery != nil {
		return p.onQuery(q), nil
	}
	return p.candidates, nil
}

func TestScrapeSearchFallbackAndDirectID(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "movies")
	put(t, root, "流浪地球2.The.Wandering.Earth.II.2023.2160p.WEB-DL.H265.mkv", "fake-video")

	srcID := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, srcID, "", "ready")

	items, err := s.Catalog("movie", "", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	movie := items[0]

	// Detail should include structured Parsed hints.
	detail, err := s.Detail(movie.ID)
	require.NoError(t, err)
	require.NotNil(t, detail.Parsed)
	require.Equal(t, "流浪地球2", detail.Parsed.Title)
	require.Equal(t, "The Wandering Earth II", detail.Parsed.AlternateTitle)
	require.Equal(t, 2023, detail.Parsed.Year)

	// Provider only matches on the English alternate title (simulating primary Chinese + year returning 0).
	rec := &queryRecordingProvider{
		fakeVideoProvider: fakeVideoProvider{id: "rec"},
		onQuery: func(q scraper.SearchQuery) []scraper.Candidate {
			if q.ExternalIDs.Get("imdb") == "tt1375666" {
				return []scraper.Candidate{{ProviderID: "rec", ID: "27205", Kind: scraper.KindMovie, Title: "Inception"}}
			}
			if q.Title == "The Wandering Earth II" {
				return []scraper.Candidate{{ProviderID: "rec", ID: "842675", Kind: scraper.KindMovie, Title: "流浪地球2", Year: "2023"}}
			}
			return nil
		},
	}
	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(rec))
	s.SetScrapers(reg)

	// Automatic fallback: Chinese+2023 -> Chinese(no year) -> English+2023 (hit!)
	res, err := s.ScrapeSearch(context.Background(), ScrapeSearchRequest{ItemID: movie.ID})
	require.NoError(t, err)
	require.Len(t, res.Candidates, 1)
	require.Equal(t, "842675", res.Candidates[0].ID)
	require.Equal(t, "The Wandering Earth II", res.Query.Title)
	require.GreaterOrEqual(t, len(rec.queries), 3)

	// Direct IMDb ID input in search box.
	idRes, err := s.ScrapeSearch(context.Background(), ScrapeSearchRequest{
		ItemID: movie.ID,
		Title:  "tt1375666",
	})
	require.NoError(t, err)
	require.Len(t, idRes.Candidates, 1)
	require.Equal(t, "27205", idRes.Candidates[0].ID)
	require.Equal(t, "tt1375666", idRes.Query.ExternalIDs["imdb"])
}

func TestScanComplexEpisodeNaming(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "shows")
	put(t, root, "葬送的芙莉莲/第一季/【幻樱字幕组】葬送的芙莉莲 Sousou no Frieren [01][1920x1080].mp4", "ep1")
	put(t, root, "葬送的芙莉莲/第一季/葬送的芙莉莲 第02话.mp4", "ep2")
	put(t, root, "葬送的芙莉莲/特别篇/SP01.mkv", "sp1")

	srcID := legacySource(t, s, Source{Name: "Anime", Kind: "show", Path: root})
	waitScan(t, s, srcID, "", "ready")

	shows, err := s.Catalog("show", "", 0)
	require.NoError(t, err)
	require.Len(t, shows, 1)

	d, err := s.Detail(shows[0].ID)
	require.NoError(t, err)

	episodes := map[[2]int]bool{}
	for _, ch := range d.Children {
		if ch.Kind == "episode" {
			episodes[[2]int{ch.Season, ch.Episode}] = true
		}
	}
	require.True(t, episodes[[2]int{1, 1}], "expected S01E01 from [01] in 第一季")
	require.True(t, episodes[[2]int{1, 2}], "expected S01E02 from 第02话 in 第一季")
	require.True(t, episodes[[2]int{0, 1}], "expected S00E01 from SP01 in 特别篇")
}

func TestMixedSourceAndFlatMultiShowVirtualGrouping(t *testing.T) {
	s, _ := testService(t)
	s.SetAutoScrape(false, "zh-CN")
	root := filepath.Join(t.TempDir(), "downloads")

	// Single flat directory containing 2 movies + episodes from 2 different TV shows.
	put(t, root, "Inception.2010.1080p.BluRay.mkv", "m1")
	put(t, root, "Blade.Runner.2049.2017.2160p.mkv", "m2")
	put(t, root, "Breaking.Bad.S01E01.1080p.mkv", "bb1")
	put(t, root, "Breaking.Bad.S01E02.1080p.mkv", "bb2")
	put(t, root, "Game.of.Thrones.S01E01.1080p.mkv", "got1")

	srcID := legacySource(t, s, Source{Name: "Downloads", Kind: "mixed", Path: root})
	waitScan(t, s, srcID, "", "ready")

	// 2 movies should be classified as movies (not confused with episodes).
	movies, err := s.Catalog("movie", "", 0)
	require.NoError(t, err)
	require.Len(t, movies, 2)

	// 2 distinct virtual shows should be created instead of merging into one "downloads" show.
	shows, err := s.Catalog("show", "", 0)
	require.NoError(t, err)
	require.Len(t, shows, 2)

	byTitle := map[string]Item{}
	for _, sh := range shows {
		require.True(t, sh.Virtual)
		byTitle[sh.Title] = sh
	}
	bb, ok := byTitle["Breaking Bad"]
	require.True(t, ok, "expected virtual show Breaking Bad, got %+v", shows)
	got, ok := byTitle["Game of Thrones"]
	require.True(t, ok, "expected virtual show Game of Thrones, got %+v", shows)

	// Verify virtual show NFO target is isolated (<Show>.tvshow.nfo, NOT shared tvshow.nfo).
	require.Equal(t, "Breaking Bad.tvshow.nfo", nfoTargetPath(bb))
	require.Equal(t, "Game of Thrones.tvshow.nfo", nfoTargetPath(got))

	// Applying scrape to Breaking Bad writes its isolated sidecar and survives rescan without affecting Game of Thrones.
	res, err := s.ApplyScrape(context.Background(), 1, bb.ID, ApplyScrapeRequest{
		Title:    "绝命毒师",
		Original: "Breaking Bad",
		Year:     "2008",
	})
	require.NoError(t, err)
	require.Equal(t, "Breaking Bad.tvshow.nfo", res.NFOPath)

	prevSrc, err := s.source(srcID)
	require.NoError(t, err)
	require.NoError(t, s.Refresh(srcID))
	waitScan(t, s, srcID, prevSrc.LastScan, "ready")

	dBB, err := s.Detail(bb.ID)
	require.NoError(t, err)
	require.Equal(t, "绝命毒师", dBB.Item.Title)
	dGoT, err := s.Detail(got.ID)
	require.NoError(t, err)
	require.Equal(t, "Game of Thrones", dGoT.Item.Title)
}
