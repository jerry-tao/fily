package music

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
