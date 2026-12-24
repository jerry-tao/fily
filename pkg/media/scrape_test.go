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
