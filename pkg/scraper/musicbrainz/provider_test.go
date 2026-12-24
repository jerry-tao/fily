package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestSearchAndFetchTrack(t *testing.T) {
	var gotUA string
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/recording" && strings.Contains(r.URL.Query().Get("query"), "晴天"):
			w.Write([]byte(`{
				"recordings": [{
					"id": "rec-1",
					"title": "晴天",
					"score": 98,
					"length": 269000,
					"artist-credit": [{"name": "周杰伦"}],
					"releases": [{"id": "rel-1", "title": "叶惠美", "status": "Official", "date": "2003-07-31"}]
				}]
			}`))
		case r.URL.Path == "/recording/rec-1":
			w.Write([]byte(`{
				"id": "rec-1",
				"title": "晴天",
				"length": 269000,
				"artist-credit": [{"name": "周杰伦"}],
				"releases": [{"id": "rel-1", "title": "叶惠美", "status": "Official", "date": "2003-07-31", "artist-credit": [{"name": "周杰伦"}]}],
				"tags": [{"count": 5, "name": "mandopop"}]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})
	candidates, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:   scraper.KindTrack,
		Title:  "晴天",
		Artist: "周杰伦",
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if gotUA != defaultUserAgent {
		t.Fatalf("unexpected User-Agent: %q", gotUA)
	}
	if len(candidates) != 1 || candidates[0].ID != "rec-1" || candidates[0].Year != "2003" || candidates[0].Score != 0.98 {
		t.Fatalf("unexpected candidates: %+v", candidates)
	}

	meta, err := p.FetchMusic(context.Background(), scraper.LookupRequest{
		Kind:        scraper.KindTrack,
		ID:          "rec-1",
		ExternalIDs: candidates[0].ExternalIDs,
	})
	if err != nil {
		t.Fatalf("FetchMusic failed: %v", err)
	}
	if meta.Title != "晴天" || meta.Artist != "周杰伦" || meta.Album != "叶惠美" || meta.AlbumArtist != "周杰伦" || meta.DurationSec != 269 {
		t.Fatalf("unexpected track metadata: %+v", meta)
	}
	if len(meta.Artworks) != 1 || !strings.Contains(meta.Artworks[0].URL, "rel-1") {
		t.Fatalf("expected cover art URL for rel-1, got %+v", meta.Artworks)
	}
}

func TestSearchAndFetchAlbum(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/release":
			w.Write([]byte(`{
				"releases": [{
					"id": "rel-1",
					"title": "叶惠美",
					"score": 100,
					"date": "2003-07-31",
					"country": "TW",
					"track-count": 2,
					"artist-credit": [{"name": "周杰伦"}]
				}]
			}`))
		case "/release/rel-1":
			w.Write([]byte(`{
				"id": "rel-1",
				"title": "叶惠美",
				"date": "2003-07-31",
				"artist-credit": [{"name": "周杰伦"}],
				"media": [{
					"position": 1,
					"tracks": [
						{"position": 1, "title": "以父之名", "length": 342000, "recording": {"id": "r1"}},
						{"position": 3, "title": "晴天", "length": 269000, "recording": {"id": "r3"}}
					]
				}]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})
	candidates, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:        scraper.KindAlbum,
		Album:       "叶惠美",
		AlbumArtist: "周杰伦",
	})
	if err != nil || len(candidates) != 1 {
		t.Fatalf("Search album failed: %v, %+v", err, candidates)
	}

	meta, err := p.FetchMusic(context.Background(), scraper.LookupRequest{
		Kind: scraper.KindAlbum,
		ID:   "rel-1",
	})
	if err != nil {
		t.Fatalf("FetchMusic album failed: %v", err)
	}
	if meta.Album != "叶惠美" || meta.AlbumArtist != "周杰伦" || len(meta.Tracks) != 2 {
		t.Fatalf("unexpected album metadata: %+v", meta)
	}
	if meta.Tracks[1].Number != 3 || meta.Tracks[1].Title != "晴天" || meta.Tracks[1].Artist != "周杰伦" {
		t.Fatalf("unexpected second track: %+v", meta.Tracks[1])
	}
}

func TestRateLimitError(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})
	_, err := p.Search(context.Background(), scraper.SearchQuery{Kind: scraper.KindTrack, Title: "test"})
	var rlErr *scraper.RateLimitError
	if !errors.As(err, &rlErr) || !errors.Is(err, scraper.ErrRateLimited) || rlErr.RetryAfter != 3*time.Second {
		t.Fatalf("expected RateLimitError(3s), got %v", err)
	}
}
