package tmdb

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler(w, r)
			return w.Result(), nil
		}),
	}
}

func TestTMDBNotConfigured(t *testing.T) {
	t.Setenv("FILY_TMDB_API_KEY", "")
	p := New()
	if p.Configured() || p.HasBuiltinKey() || p.KeySource() != KeySourceNone {
		t.Fatalf("expected unconfigured state, got configured=%v builtin=%v source=%q", p.Configured(), p.HasBuiltinKey(), p.KeySource())
	}
	if err := p.Test(context.Background()); !errors.Is(err, scraper.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}

func encodeTestBuiltinKey(raw string) string {
	mask := []byte(builtinKeyMask)
	buf := []byte(raw)
	out := make([]byte, len(buf))
	for i, b := range buf {
		out[i] = b ^ mask[i%len(mask)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func TestTMDBBuiltinKeyAndCustomOverride(t *testing.T) {
	t.Setenv("FILY_TMDB_API_KEY", "")
	origPlain, origEncoded := builtinAPIKey, builtinAPIKeyEncoded
	t.Cleanup(func() {
		builtinAPIKey = origPlain
		builtinAPIKeyEncoded = origEncoded
	})

	builtinAPIKey = ""
	builtinAPIKeyEncoded = encodeTestBuiltinKey("builtin-v3-key")

	var seenKey string
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.URL.Query().Get("api_key")
		_, _ = w.Write([]byte(`{"images":{"secure_base_url":"https://image.tmdb.org/t/p/"}}`))
	})

	p := New(Options{BaseURL: "https://tmdb.test", HTTPClient: client})
	if !p.Configured() || !p.HasBuiltinKey() || p.KeySource() != KeySourceBuiltin {
		t.Fatalf("expected builtin key state, got configured=%v builtin=%v source=%q", p.Configured(), p.HasBuiltinKey(), p.KeySource())
	}
	if err := p.Test(context.Background()); err != nil {
		t.Fatalf("Test with builtin key failed: %v", err)
	}
	if seenKey != "builtin-v3-key" {
		t.Fatalf("expected builtin-v3-key, got %q", seenKey)
	}

	// Custom key overrides built-in key.
	if err := p.Configure(scraper.Config{"api_key": "custom-v3-key"}); err != nil {
		t.Fatal(err)
	}
	if !p.Configured() || !p.HasBuiltinKey() || p.KeySource() != KeySourceCustom {
		t.Fatalf("expected custom key state, got configured=%v builtin=%v source=%q", p.Configured(), p.HasBuiltinKey(), p.KeySource())
	}
	if err := p.Test(context.Background()); err != nil {
		t.Fatalf("Test with custom key failed: %v", err)
	}
	if seenKey != "custom-v3-key" {
		t.Fatalf("expected custom-v3-key, got %q", seenKey)
	}

	// Clearing custom key reverts to built-in key.
	if err := p.Configure(scraper.Config{"api_key": ""}); err != nil {
		t.Fatal(err)
	}
	if p.KeySource() != KeySourceBuiltin {
		t.Fatalf("expected KeySourceBuiltin after clearing custom key, got %q", p.KeySource())
	}
	if err := p.Test(context.Background()); err != nil {
		t.Fatalf("Test after reverting to builtin key failed: %v", err)
	}
	if seenKey != "builtin-v3-key" {
		t.Fatalf("expected builtin-v3-key after revert, got %q", seenKey)
	}
}

func TestTMDBSearchAndFetchMovie(t *testing.T) {
	var seenAPIKey string
	var seenLang string
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		seenAPIKey = r.URL.Query().Get("api_key")
		seenLang = r.URL.Query().Get("language")
		switch r.URL.Path {
		case "/configuration":
			_, _ = w.Write([]byte(`{"images":{"secure_base_url":"https://image.tmdb.org/t/p/"}}`))
		case "/search/movie":
			_, _ = w.Write([]byte(`{
				"results": [{
					"id": 27205,
					"title": "盗梦空间",
					"original_title": "Inception",
					"release_date": "2010-07-16",
					"overview": "进入梦境窃取机密",
					"poster_path": "/poster.jpg",
					"vote_average": 8.4
				}]
			}`))
		case "/movie/27205":
			_, _ = w.Write([]byte(`{
				"id": 27205,
				"title": "盗梦空间",
				"original_title": "Inception",
				"release_date": "2010-07-16",
				"overview": "进入梦境窃取机密",
				"vote_average": 8.36,
				"poster_path": "/poster.jpg",
				"backdrop_path": "/back.jpg",
				"genres": [{"name": "科幻"}, {"name": "动作"}],
				"credits": {
					"crew": [{"name": "Christopher Nolan", "job": "Director"}],
					"cast": [{"name": "Leonardo DiCaprio", "character": "Cobb", "profile_path": "/leo.jpg"}]
				},
				"external_ids": {"imdb_id": "tt1375666"}
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://tmdb.test", ImageBase: "https://img.test", HTTPClient: client})
	if err := p.Configure(scraper.Config{"api_key": "test-v3-key", "language": "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Test(context.Background()); err != nil {
		t.Fatalf("Test failed: %v", err)
	}
	if seenAPIKey != "test-v3-key" {
		t.Fatalf("expected api_key query param, got %q", seenAPIKey)
	}

	cands, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:  scraper.KindMovie,
		Title: "Inception",
		Year:  2010,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(cands) != 1 || cands[0].ID != "27205" || cands[0].Year != "2010" || cands[0].Title != "盗梦空间" {
		t.Fatalf("unexpected candidates: %+v", cands)
	}
	if seenLang != "zh-CN" {
		t.Fatalf("expected zh-CN, got %q", seenLang)
	}

	meta, err := p.FetchVideo(context.Background(), scraper.LookupRequest{
		Kind: scraper.KindMovie,
		ID:   "27205",
	})
	if err != nil {
		t.Fatalf("FetchVideo failed: %v", err)
	}
	if meta.Title != "盗梦空间" || meta.OriginalTitle != "Inception" || meta.Rating != "8.4" {
		t.Fatalf("unexpected movie metadata: %+v", meta)
	}
	if meta.ExternalIDs.Get("imdb") != "tt1375666" || meta.ExternalIDs.Get("tmdb") != "27205" {
		t.Fatalf("unexpected external IDs: %+v", meta.ExternalIDs)
	}
	if len(meta.Directors) != 1 || meta.Directors[0] != "Christopher Nolan" {
		t.Fatalf("unexpected directors: %+v", meta.Directors)
	}
	if len(meta.Actors) != 1 || meta.Actors[0].Name != "Leonardo DiCaprio" || meta.Actors[0].Role != "Cobb" {
		t.Fatalf("unexpected actors: %+v", meta.Actors)
	}
	if len(meta.Artworks) != 2 {
		t.Fatalf("expected 2 artworks, got %+v", meta.Artworks)
	}
}

func TestTMDBBearerTokenAndShowSeasonEpisode(t *testing.T) {
	var seenAuth string
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/tv/1396":
			_, _ = w.Write([]byte(`{
				"id": 1396,
				"name": "绝命毒师",
				"original_name": "Breaking Bad",
				"first_air_date": "2008-01-20",
				"overview": "化学老师制毒",
				"vote_average": 8.9,
				"poster_path": "/bb.jpg",
				"backdrop_path": "/bb-bg.jpg",
				"genres": [{"name": "剧情"}],
				"created_by": [{"name": "Vince Gilligan"}],
				"credits": {"cast": [{"name": "Bryan Cranston", "character": "Walter White"}]},
				"external_ids": {"imdb_id": "tt0903747", "tvdb_id": 81189}
			}`))
		case "/tv/1396/season/1":
			_, _ = w.Write([]byte(`{
				"name": "第 1 季",
				"overview": "第一季简介",
				"air_date": "2008-01-20",
				"poster_path": "/s1.jpg"
			}`))
		case "/tv/1396/season/1/episode/1":
			_, _ = w.Write([]byte(`{
				"name": "试播集",
				"overview": "老白确诊肺癌",
				"air_date": "2008-01-20",
				"vote_average": 8.3,
				"still_path": "/ep1.jpg",
				"crew": [{"name": "Vince Gilligan", "job": "Director"}],
				"guest_stars": [{"name": "Max Arciniega", "character": "Krazy-8"}]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	token := "eyJhbGciOiJIUzI1NiJ9.test.token"
	p := New(Options{BaseURL: "https://tmdb.test", APIKey: token, HTTPClient: client})

	show, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindShow, ID: "1396"})
	if err != nil {
		t.Fatal(err)
	}
	if seenAuth != "Bearer "+token {
		t.Fatalf("expected Bearer auth header, got %q", seenAuth)
	}
	if show.Title != "绝命毒师" || show.ExternalIDs.Get("tvdb") != "81189" {
		t.Fatalf("unexpected show: %+v", show)
	}

	s1 := 1
	season, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindSeason, ID: "1396", Season: &s1})
	if err != nil {
		t.Fatal(err)
	}
	if season.Title != "第 1 季" || len(season.Artworks) != 1 {
		t.Fatalf("unexpected season: %+v", season)
	}

	e1 := 1
	ep, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindEpisode, ID: "1396", Season: &s1, Episode: &e1})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Title != "试播集" || ep.Rating != "8.3" || len(ep.Artworks) != 1 || ep.Artworks[0].Type != scraper.ArtworkThumb {
		t.Fatalf("unexpected episode: %+v", ep)
	}
}

func TestTMDBFindByIMDbAndTVDB(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt1375666":
			if r.URL.Query().Get("external_source") != "imdb_id" {
				t.Fatalf("expected imdb_id source, got %q", r.URL.Query().Get("external_source"))
			}
			_, _ = w.Write([]byte(`{
				"movie_results": [{
					"id": 27205,
					"title": "盗梦空间",
					"original_title": "Inception",
					"release_date": "2010-07-16"
				}]
			}`))
		case "/find/81189":
			if r.URL.Query().Get("external_source") != "tvdb_id" {
				t.Fatalf("expected tvdb_id source, got %q", r.URL.Query().Get("external_source"))
			}
			_, _ = w.Write([]byte(`{
				"tv_results": [{
					"id": 1396,
					"name": "绝命毒师",
					"original_name": "Breaking Bad",
					"first_air_date": "2008-01-20"
				}]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://tmdb.test", APIKey: "test-key", HTTPClient: client})

	movies, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:        scraper.KindMovie,
		ExternalIDs: scraper.ExternalIDs{"imdb": "tt1375666"},
	})
	if err != nil {
		t.Fatalf("imdb find failed: %v", err)
	}
	if len(movies) != 1 || movies[0].ID != "27205" || movies[0].Title != "盗梦空间" {
		t.Fatalf("unexpected imdb find result: %+v", movies)
	}

	shows, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:        scraper.KindShow,
		ExternalIDs: scraper.ExternalIDs{"tvdb": "81189"},
	})
	if err != nil {
		t.Fatalf("tvdb find failed: %v", err)
	}
	if len(shows) != 1 || shows[0].ID != "1396" || shows[0].Title != "绝命毒师" {
		t.Fatalf("unexpected tvdb find result: %+v", shows)
	}
}
