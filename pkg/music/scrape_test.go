package music

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/itunes"
	"github.com/jerry-tao/fily/pkg/scraper/lrclib"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockHTTPClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler(w, r)
			return w.Result(), nil
		}),
	}
}

func TestCleanSearchTitle(t *testing.T) {
	cases := map[string]string{
		"01 - 晴天 [FLAC]":   "晴天",
		"03. 以父之名 (24bit)": "以父之名",
		"  稻香  ":           "稻香",
		"12_夜曲 [Lossless]": "夜曲",
	}
	for in, want := range cases {
		if got := cleanSearchTitle(in); got != want {
			t.Fatalf("cleanSearchTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLyricsRelPath(t *testing.T) {
	if got := lyricsRelPath("/Adele/21/01 - Rolling in the Deep.flac"); got != "/Adele/21/lyrics/01 - Rolling in the Deep.lrc" {
		t.Fatalf("unexpected lyricsRelPath: %q", got)
	}
	if got := lyricsRelPath("/song.mp3"); got != "/lyrics/song.lrc" {
		t.Fatalf("unexpected root lyricsRelPath: %q", got)
	}
	if got := cueLyricsRelPath("/Adele/21/Album.flac", "Rolling in the Deep"); got != "/Adele/21/lyrics/Rolling in the Deep.lrc" {
		t.Fatalf("unexpected cueLyricsRelPath: %q", got)
	}
	if got := cueLyricsRelPath("/Adele/21/Album.flac", "A/B:C?"); got != "/Adele/21/lyrics/A B C.lrc" {
		t.Fatalf("unexpected sanitized cueLyricsRelPath: %q", got)
	}
}

func TestPatchAlbumNFOPreservesTrackArtists(t *testing.T) {
	duet := "A & B"
	existing := musicNFO{
		Tracks: []nfoTrack{
			{File: "03.flac", Artist: &duet},
		},
	}
	albumTitle, albumArtist, year, genre := "21", "Adele", "2011", "Pop"
	next := patchMusicNFO(existing, "01.flac", true, false, 0, map[string]string{}, tagChanges{
		"album":       &albumTitle,
		"albumArtist": &albumArtist,
		"year":        &year,
		"genre":       &genre,
	})
	raw, err := encodeMusicNFO(next)
	if err != nil {
		t.Fatalf("encodeMusicNFO: %v", err)
	}
	parsed, err := parseMusicNFO(raw)
	if err != nil {
		t.Fatalf("parseMusicNFO: %v", err)
	}
	if parsed.Title == nil || *parsed.Title != "21" || parsed.AlbumArtist == nil || *parsed.AlbumArtist != "Adele" {
		t.Fatalf("unexpected album root fields: %+v", parsed)
	}
	if parsed.Year == nil || *parsed.Year != "2011" || parsed.Genre == nil || *parsed.Genre != "Pop" {
		t.Fatalf("unexpected year/genre: %+v", parsed)
	}
	if tr := parsed.entry("03.flac", 0); tr.Artist == nil || *tr.Artist != "A & B" {
		t.Fatalf("expected duet track artist preserved, got %+v", tr)
	}
}

func TestDefaultScraperProvidersRegistered(t *testing.T) {
	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatalf("db.Initialize: %v", err)
	}
	defer database.Close()

	s := New(t.TempDir(), database)
	providers := s.ScraperProviders()
	if len(providers) != 3 {
		t.Fatalf("expected 3 default music providers, got %d: %+v", len(providers), providers)
	}
	if providers[0].ID != itunes.ProviderID || providers[1].ID != lrclib.ProviderID || providers[2].ID != musicbrainz.ProviderID {
		t.Fatalf("unexpected default providers: %+v", providers)
	}
}

func TestScrapeSearchAndFetchWithMockProviders(t *testing.T) {
	client := mockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/release":
			w.Write([]byte(`{"releases":[{"id":"rel-1","title":"叶惠美","score":100,"date":"2003-07-31","artist-credit":[{"name":"周杰伦"}]}]}`))
		case "/release/rel-1":
			w.Write([]byte(`{"id":"rel-1","title":"叶惠美","date":"2003-07-31","artist-credit":[{"name":"周杰伦"}],"media":[{"position":1,"tracks":[{"position":1,"title":"以父之名","recording":{"id":"r1"}}]}]}`))
		default:
			http.NotFound(w, r)
		}
	})

	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatalf("db.Initialize: %v", err)
	}
	defer database.Close()

	s := New(t.TempDir(), database)
	reg := scraper.NewRegistry()
	if err := reg.Register(musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})); err != nil {
		t.Fatalf("register: %v", err)
	}
	s.SetScrapers(reg)

	res, err := s.ScrapeSearch(context.Background(), ScrapeSearchRequest{
		Kind:        scraper.KindAlbum,
		Album:       "叶惠美",
		AlbumArtist: "周杰伦",
	})
	if err != nil || len(res.Candidates) != 1 {
		t.Fatalf("ScrapeSearch failed: %v, %+v", err, res)
	}
	meta, err := s.ScrapeFetch(context.Background(), ScrapeFetchRequest{
		ProviderID: musicbrainz.ProviderID,
		ID:         res.Candidates[0].ID,
		Kind:       scraper.KindAlbum,
	})
	if err != nil {
		t.Fatalf("ScrapeFetch failed: %v", err)
	}
	if meta.Album != "叶惠美" || len(meta.Tracks) != 1 || meta.Tracks[0].Title != "以父之名" {
		t.Fatalf("unexpected album metadata: %+v", meta)
	}
}

func TestAlbumDirOfAndFolderGrouping(t *testing.T) {
	cases := map[string]string{
		"/Artist/Album (2004)/01.flac": "/Artist/Album (2004)",
		"/Artist/Album/CD1/01.flac":    "/Artist/Album",
		"/Artist/Album/Disc 2/01.flac": "/Artist/Album",
		"/Artist/Album/CD/01.flac":     "/Artist/Album",
		"/Album/CD1/01.flac":           "/Album",
		"/loose.mp3":                   "/",
	}
	for in, want := range cases {
		if got := albumDirOf(in); got != want {
			t.Fatalf("albumDirOf(%q) = %q, want %q", in, got, want)
		}
	}

	tracks := []Track{
		// Same album in two different folders must stay two independent units.
		{ID: "1", Bucket: "Music", Path: "/FLAC/Adele/21/01.flac", Album: "21", Artist: "Adele"},
		{ID: "2", Bucket: "Music", Path: "/FLAC/Adele/21/02.flac", Album: "21", Artist: "Adele"},
		{ID: "3", Bucket: "Music", Path: "/MP3/Adele/21/01.mp3", Album: "21", Artist: "Adele"},
		// Multi-disc album in CD1/CD2 collapses into a single unit.
		{ID: "4", Bucket: "Music", Path: "/HOT/Best/CD1/01.flac", Album: "Best CD1", Artist: "H.O.T."},
		{ID: "5", Bucket: "Music", Path: "/HOT/Best/CD2/01.flac", Album: "Best CD2", Artist: "H.O.T."},
		// Root loose file stays a single-track unit.
		{ID: "6", Bucket: "Music", Path: "/single.mp3", Title: "Single", Artist: "Solo"},
	}
	units := groupScrapeUnits(tracks)
	if len(units) != 4 {
		t.Fatalf("expected 4 scrape units, got %d: %+v", len(units), units)
	}
	albumUnits := 0
	trackUnits := 0
	for _, u := range units {
		if u.isAlbum {
			albumUnits++
			if u.albumDir == "/HOT/Best" && (len(u.tracks) != 2 || u.albumTitle != "Best") {
				t.Fatalf("unexpected multi-disc unit: %+v", u)
			}
		} else {
			trackUnits++
		}
	}
	if albumUnits != 3 || trackUnits != 1 {
		t.Fatalf("expected 3 album units and 1 track unit, got %d album / %d track", albumUnits, trackUnits)
	}
}

func TestScrapePersistentCacheHitAndExpiry(t *testing.T) {
	var searchCalls atomic.Int32
	var fetchCalls atomic.Int32
	client := mockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/release":
			searchCalls.Add(1)
			w.Write([]byte(`{"releases":[{"id":"rel-cache","title":"七里香","score":100,"date":"2004-08-03","artist-credit":[{"name":"周杰伦"}]}]}`))
		case "/release/rel-cache":
			fetchCalls.Add(1)
			w.Write([]byte(`{"id":"rel-cache","title":"七里香","date":"2004-08-03","artist-credit":[{"name":"周杰伦"}],"media":[{"position":1,"tracks":[{"position":1,"title":"我的地盘","recording":{"id":"r1"}}]}]}`))
		default:
			http.NotFound(w, r)
		}
	})

	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatalf("db.Initialize: %v", err)
	}
	defer database.Close()

	newSvc := func() *Service {
		s := New(t.TempDir(), database)
		reg := scraper.NewRegistry()
		if err := reg.Register(musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})); err != nil {
			t.Fatalf("register: %v", err)
		}
		s.SetScrapers(reg)
		return s
	}

	ctx := context.Background()
	s1 := newSvc()

	// First search & fetch hit remote once each.
	res1, err := s1.ScrapeSearch(ctx, ScrapeSearchRequest{Kind: scraper.KindAlbum, Album: "七里香", AlbumArtist: "周杰伦"})
	if err != nil || len(res1.Candidates) != 1 {
		t.Fatalf("first ScrapeSearch failed: %v, %+v", err, res1)
	}
	meta1, err := s1.ScrapeFetch(ctx, ScrapeFetchRequest{ProviderID: musicbrainz.ProviderID, ID: "rel-cache", Kind: scraper.KindAlbum})
	if err != nil || meta1.Album != "七里香" || len(meta1.Tracks) != 1 {
		t.Fatalf("first ScrapeFetch failed: %v, %+v", err, meta1)
	}
	if searchCalls.Load() != 1 || fetchCalls.Load() != 1 {
		t.Fatalf("expected 1 search and 1 fetch call, got %d / %d", searchCalls.Load(), fetchCalls.Load())
	}

	// Second call on a brand-new Service instance (simulating restart) must hit SQLite cache with 0 remote calls.
	s2 := newSvc()
	res2, err := s2.ScrapeSearch(ctx, ScrapeSearchRequest{Kind: scraper.KindAlbum, Album: "七里香", AlbumArtist: "周杰伦"})
	if err != nil || len(res2.Candidates) != 1 || res2.Candidates[0].ID != "rel-cache" {
		t.Fatalf("cached ScrapeSearch failed: %v, %+v", err, res2)
	}
	meta2, err := s2.ScrapeFetch(ctx, ScrapeFetchRequest{ProviderID: musicbrainz.ProviderID, ID: "rel-cache", Kind: scraper.KindAlbum})
	if err != nil || meta2.Album != "七里香" || len(meta2.Tracks) != 1 || meta2.Tracks[0].Title != "我的地盘" {
		t.Fatalf("cached ScrapeFetch failed: %v, %+v", err, meta2)
	}
	if searchCalls.Load() != 1 || fetchCalls.Load() != 1 {
		t.Fatalf("expected 0 additional remote calls on cache hit, got %d / %d", searchCalls.Load(), fetchCalls.Load())
	}

	// Expire fetch cache entry and verify prune + re-fetch.
	fetchKey := scrapeFetchCacheKey(musicbrainz.ProviderID, scraper.KindAlbum, "rel-cache", nil)
	if err := database.Music().PutScrapeCache(ctx, fetchKey, "fetch", []byte(`{}`), time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatalf("PutScrapeCache expired: %v", err)
	}
	meta3, err := s2.ScrapeFetch(ctx, ScrapeFetchRequest{ProviderID: musicbrainz.ProviderID, ID: "rel-cache", Kind: scraper.KindAlbum})
	if err != nil || meta3.Album != "七里香" {
		t.Fatalf("re-fetch after expiry failed: %v, %+v", err, meta3)
	}
	if fetchCalls.Load() != 2 {
		t.Fatalf("expected 2 fetch calls after expiry, got %d", fetchCalls.Load())
	}
}
