package scraper

import (
	"context"
	"errors"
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
