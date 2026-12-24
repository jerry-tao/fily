package itunes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestSearchAndFetchAlbum(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search":
			w.Write([]byte(`{
				"resultCount": 1,
				"results": [{
					"wrapperType": "collection",
					"collectionId": 1544491232,
					"artistName": "Adele",
					"collectionName": "21",
					"trackCount": 12,
					"releaseDate": "2011-01-24T08:00:00Z",
					"artworkUrl100": "https://example.com/100x100bb.jpg"
				}]
			}`))
		case "/lookup":
			w.Write([]byte(`{
				"resultCount": 2,
				"results": [
					{
						"wrapperType": "collection",
						"collectionId": 1544491232,
						"artistName": "Adele",
						"collectionName": "21",
						"trackCount": 12,
						"releaseDate": "2011-01-24T08:00:00Z",
						"primaryGenreName": "Pop",
						"artworkUrl100": "https://example.com/100x100bb.jpg"
					},
					{
						"wrapperType": "track",
						"trackId": 1544491233,
						"artistName": "Adele",
						"trackName": "Rolling in the Deep",
						"discNumber": 1,
						"trackNumber": 1,
						"trackTimeMillis": 228000
					}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://mock.itunes", HTTPClient: client})
	candidates, err := p.Search(context.Background(), scraper.SearchQuery{
		Kind:        scraper.KindAlbum,
		Album:       "21",
		AlbumArtist: "Adele",
	})
	if err != nil || len(candidates) != 1 {
		t.Fatalf("Search failed: %v, %+v", err, candidates)
	}
	if candidates[0].ID != "1544491232" || candidates[0].Title != "21" || candidates[0].Year != "2011" {
		t.Fatalf("unexpected candidate: %+v", candidates[0])
	}

	meta, err := p.FetchMusic(context.Background(), scraper.LookupRequest{
		Kind: scraper.KindAlbum,
		ID:   "1544491232",
	})
	if err != nil {
		t.Fatalf("FetchMusic failed: %v", err)
	}
	if meta.Album != "21" || meta.AlbumArtist != "Adele" || len(meta.Tracks) != 1 || meta.Tracks[0].Title != "Rolling in the Deep" {
		t.Fatalf("unexpected album metadata: %+v", meta)
	}
	if len(meta.Artworks) != 1 || !strings.Contains(meta.Artworks[0].URL, "600x600bb") {
		t.Fatalf("expected 600x600 artwork URL, got %+v", meta.Artworks)
	}
}
