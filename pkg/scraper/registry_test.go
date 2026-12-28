package scraper

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

type stubVideoProvider struct {
	info ProviderInfo
	cfg  Config
}

func (s *stubVideoProvider) Info() ProviderInfo { return s.info }
func (s *stubVideoProvider) Configure(cfg Config) error {
	if s.info.AuthRequired && !cfg.Has("apiKey") {
		return ErrNotConfigured
	}
	s.cfg = cfg
	return nil
}
func (s *stubVideoProvider) Test(context.Context) error { return nil }
func (s *stubVideoProvider) Search(context.Context, SearchQuery) ([]Candidate, error) {
	return nil, nil
}
func (s *stubVideoProvider) FetchVideo(context.Context, LookupRequest) (*VideoMetadata, error) {
	return &VideoMetadata{ProviderID: s.info.ID, Kind: KindMovie, Title: "Example"}, nil
}
func (s *stubVideoProvider) FetchArtwork(context.Context, LookupRequest) ([]Artwork, error) {
	return nil, nil
}

type stubLyricsProvider struct {
	info ProviderInfo
}

func (s *stubLyricsProvider) Info() ProviderInfo            { return s.info }
func (s *stubLyricsProvider) Configure(Config) error        { return nil }
func (s *stubLyricsProvider) Test(context.Context) error    { return nil }
func (s *stubLyricsProvider) FetchLyrics(context.Context, LookupRequest) (*Lyrics, error) {
	return &Lyrics{ProviderID: s.info.ID, Plain: "hello"}, nil
}

func TestRegistryRegisterAndResolve(t *testing.T) {
	reg := NewRegistry()

	tmdb := &stubVideoProvider{
		info: ProviderInfo{
			ID:           "tmdb",
			Name:         "TMDB",
			Kinds:        []Kind{KindMovie, KindShow, KindSeason, KindEpisode},
			Capabilities: []Capability{CapMetadata, CapArtwork},
			AuthRequired: true,
			ConfigFields: []ConfigField{{Key: "apiKey", Label: "API Key", Secret: true, Required: true}},
		},
	}
	tvmaze := &stubVideoProvider{
		info: ProviderInfo{
			ID:           "tvmaze",
			Name:         "TVMaze",
			Kinds:        []Kind{KindShow, KindSeason, KindEpisode},
			Capabilities: []Capability{CapMetadata},
		},
	}
	lrclib := &stubLyricsProvider{
		info: ProviderInfo{
			ID:           "lrclib",
			Name:         "LRCLIB",
			Kinds:        []Kind{KindTrack},
			Capabilities: []Capability{CapLyrics},
		},
	}

	for _, p := range []Provider{tmdb, tvmaze, lrclib} {
		if err := reg.Register(p); err != nil {
			t.Fatalf("Register(%s) failed: %v", p.Info().ID, err)
		}
	}
	if err := reg.Register(tmdb); !errors.Is(err, ErrProviderExists) {
		t.Fatalf("expected ErrProviderExists, got %v", err)
	}

	if err := reg.Configure("tmdb", Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
	if err := reg.Configure("tmdb", Config{"apiKey": "secret"}); err != nil {
		t.Fatalf("Configure(tmdb) failed: %v", err)
	}

	// Default ordering (sorted by ID) for show metadata.
	shows := reg.VideoProviders(KindShow, nil)
	if len(shows) != 2 || shows[0].Info().ID != "tmdb" || shows[1].Info().ID != "tvmaze" {
		t.Fatalf("unexpected default show providers: %+v", shows)
	}

	// Explicit priority ordering with duplicate and unknown IDs ignored.
	ordered := reg.VideoProviders(KindShow, []string{"tvmaze", "unknown", "lrclib", "tmdb", "tvmaze"})
	if len(ordered) != 2 || ordered[0].Info().ID != "tvmaze" || ordered[1].Info().ID != "tmdb" {
		t.Fatalf("unexpected ordered show providers: %+v", ordered)
	}

	// Movie only matches TMDB.
	movies := reg.VideoProviders(KindMovie, nil)
	if len(movies) != 1 || movies[0].Info().ID != "tmdb" {
		t.Fatalf("unexpected movie providers: %+v", movies)
	}

	// Artwork only matches TMDB.
	art := reg.ArtworkProviders(KindShow, nil)
	if len(art) != 1 || art[0].Info().ID != "tmdb" {
		t.Fatalf("unexpected artwork providers: %+v", art)
	}

	// Lyrics only matches LRCLIB.
	lyrics := reg.LyricsProviders(nil)
	if len(lyrics) != 1 || lyrics[0].Info().ID != "lrclib" {
		t.Fatalf("unexpected lyrics providers: %+v", lyrics)
	}
}

func TestDisabledProvider(t *testing.T) {
	reg := NewRegistry()
	provider := &stubVideoProvider{info: ProviderInfo{
		ID: "tmdb", Kinds: []Kind{KindMovie}, Capabilities: []Capability{CapMetadata},
		ArtworkHosts: []string{"image.tmdb.org"},
	}}
	if err := reg.Register(provider); err != nil {
		t.Fatal(err)
	}
	imageURL, err := url.Parse("https://image.tmdb.org/t/p/poster.jpg")
	if err != nil {
		t.Fatal(err)
	}

	reg.SetDisabled([]string{"tmdb"})
	if all := reg.List(); len(all) != 1 || !all[0].Disabled {
		t.Fatalf("expected the disabled provider to remain visible: %+v", all)
	}
	if _, err := reg.Get("tmdb"); !errors.Is(err, ErrProviderDisabled) {
		t.Fatalf("direct lookup of disabled provider: %v", err)
	}
	if got := reg.Searchers(KindMovie, []string{"tmdb"}); len(got) != 0 {
		t.Fatalf("explicit search selected a disabled provider: %+v", got)
	}
	if err := reg.Configure("tmdb", Config{"apiKey": "test-key"}); err != nil {
		t.Fatal(err)
	}
	for _, preview := range []bool{true, false} {
		if err := reg.CheckArtworkURL(imageURL, preview); !errors.Is(err, ErrProviderDisabled) {
			t.Fatalf("disabled provider artwork, preview=%t: %v", preview, err)
		}
	}
	reg.SetDisabled(nil)
	if got := reg.Searchers(KindMovie, nil); len(got) != 1 {
		t.Fatalf("expected the re-enabled provider to be available: %+v", got)
	}
	if err := reg.CheckArtworkURL(imageURL, true); err != nil {
		t.Fatal(err)
	}
	imageURL.Host = "image.tmdb.org.example.test"
	if err := reg.CheckArtworkURL(imageURL, true); err == nil {
		t.Fatal("preview accepted an unregistered artwork host")
	}
}

func TestHelpersAndErrors(t *testing.T) {
	ids := ExternalIDs{"TMDB": " 12345 "}
	if got := ids.Get("tmdb"); got != "12345" {
		t.Fatalf("ExternalIDs.Get mismatch: got %q", got)
	}
	if !KindMovie.IsVideo() || KindMovie.IsMusic() {
		t.Fatalf("KindMovie classification mismatch")
	}
	if !KindAlbum.IsMusic() || KindAlbum.IsVideo() {
		t.Fatalf("KindAlbum classification mismatch")
	}

	rlErr := &RateLimitError{ProviderID: "musicbrainz", RetryAfter: 2 * time.Second}
	if !errors.Is(rlErr, ErrRateLimited) {
		t.Fatalf("RateLimitError should match ErrRateLimited")
	}
}

func TestSearchFirstTriesProvidersInOrder(t *testing.T) {
	reg := NewRegistry()
	for _, id := range []string{"a", "b", "c"} {
		if err := reg.Register(&stubVideoProvider{info: ProviderInfo{
			ID: id, Kinds: []Kind{KindMovie}, Capabilities: []Capability{CapMetadata},
		}}); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	var calls []string
	candidates, err := reg.SearchFirst(ctx, KindMovie, nil, func(p Searcher) ([]Candidate, error) {
		id := p.Info().ID
		calls = append(calls, id)
		if id == "a" {
			return nil, ErrNotConfigured
		}
		return []Candidate{{ProviderID: id}}, nil
	})
	if err != nil || len(candidates) != 1 || candidates[0].ProviderID != "b" {
		t.Fatalf("expected results from b: %+v, %v", candidates, err)
	}
	if len(calls) != 2 || calls[0] != "a" || calls[1] != "b" {
		t.Fatalf("unexpected provider order: %v", calls)
	}

	_, err = reg.SearchFirst(ctx, KindMovie, nil, func(Searcher) ([]Candidate, error) {
		return nil, ErrRateLimited
	})
	if !errors.Is(err, ErrNoAvailableProvider) {
		t.Fatalf("expected unavailable when every provider fails, got %v", err)
	}

	candidates, err = reg.SearchFirst(ctx, KindMovie, nil, func(p Searcher) ([]Candidate, error) {
		if p.Info().ID == "a" {
			return nil, ErrNotFound
		}
		return nil, ErrRateLimited
	})
	if err != nil || len(candidates) != 0 {
		t.Fatalf("expected no matches when an available provider answers: %+v, %v", candidates, err)
	}
}
