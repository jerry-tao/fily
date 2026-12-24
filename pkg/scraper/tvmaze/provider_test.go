package tvmaze

import (
	"context"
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

func TestTVMazeSearchAndFetch(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/shows":
			_, _ = w.Write([]byte(`[{
				"score": 0.9,
				"show": {
					"id": 169,
					"name": "Breaking Bad",
					"premiered": "2008-01-20",
					"summary": "<p>A <b>chemistry</b> teacher.</p>",
					"image": {"medium": "https://img.test/m.jpg", "original": "https://img.test/o.jpg"},
					"externals": {"thetvdb": 81189, "imdb": "tt0903747"}
				}
			}]`))
		case "/shows/169":
			_, _ = w.Write([]byte(`{
				"id": 169,
				"name": "Breaking Bad",
				"premiered": "2008-01-20",
				"summary": "<p>A chemistry teacher.</p>",
				"genres": ["Drama", "Crime"],
				"rating": {"average": 9.2},
				"image": {"original": "https://img.test/o.jpg"},
				"externals": {"thetvdb": 81189, "imdb": "tt0903747"},
				"_embedded": {
					"cast": [{"person": {"name": "Bryan Cranston"}, "character": {"name": "Walter White"}}]
				}
			}`))
		case "/shows/169/seasons":
			_, _ = w.Write([]byte(`[{"number": 1, "name": "Season 1", "premiereDate": "2008-01-20", "summary": "<p>First</p>", "image": {"original": "https://img.test/s1.jpg"}}]`))
		case "/shows/169/episodebynumber":
			_, _ = w.Write([]byte(`{"name": "Pilot", "airdate": "2008-01-20", "summary": "<p>Ep 1</p>", "rating": {"average": 8.4}, "image": {"original": "https://img.test/e1.jpg"}}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://tvmaze.test", HTTPClient: client})
	if err := p.Test(context.Background()); err != nil {
		t.Fatal(err)
	}

	cands, err := p.Search(context.Background(), scraper.SearchQuery{Kind: scraper.KindShow, Title: "Breaking Bad"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].ID != "169" || cands[0].Overview != "A chemistry teacher." {
		t.Fatalf("unexpected candidates: %+v", cands)
	}

	show, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindShow, ID: "169"})
	if err != nil {
		t.Fatal(err)
	}
	if show.Rating != "9.2" || len(show.Actors) != 1 || show.ExternalIDs.Get("imdb") != "tt0903747" {
		t.Fatalf("unexpected show: %+v", show)
	}

	s1, e1 := 1, 1
	season, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindSeason, ID: "169", Season: &s1})
	if err != nil {
		t.Fatal(err)
	}
	if season.Title != "Season 1" || season.Plot != "First" {
		t.Fatalf("unexpected season: %+v", season)
	}

	ep, err := p.FetchVideo(context.Background(), scraper.LookupRequest{Kind: scraper.KindEpisode, ID: "169", Season: &s1, Episode: &e1})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Title != "Pilot" || ep.Plot != "Ep 1" || len(ep.Artworks) != 1 {
		t.Fatalf("unexpected episode: %+v", ep)
	}
}
