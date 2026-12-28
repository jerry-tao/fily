package musicbrainz

import (
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
)

func TestResolveArtistWikidataSkipsAmbiguousNames(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/artist" {
			t.Errorf("unexpected lookup for ambiguous artist: %s", r.URL)
		}
		io.WriteString(w, `{"artists":[{"id":"one","name":"Artist"},{"id":"two","name":"Artist"}]}`)
	})
	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client})
	item, err := p.ResolveArtistWikidata(t.Context(), "Artist", "")
	if item != "" || !errors.Is(err, scraper.ErrNotFound) {
		t.Fatalf("expected fallback for ambiguous name, got %+v, %v", item, err)
	}
}
