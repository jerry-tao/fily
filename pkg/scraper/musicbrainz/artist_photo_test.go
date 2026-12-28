package musicbrainz

import (
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
)

func TestLookupArtistPhoto(t *testing.T) {
	const id = "907cf35c-7630-4c08-8176-2d52a0ddb3f1"
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch {
		case r.URL.Path == "/artist":
			if query.Get("query") != `artist:"Local Alias" OR alias:"Local Alias"` {
				t.Errorf("unexpected artist search: %s", r.URL)
			}
			io.WriteString(w, `{"artists":[{"id":"`+id+`","name":"Artist","aliases":[{"name":"Local Alias"}]}]}`)
		case r.URL.Path == "/artist/"+id:
			if query.Get("inc") != "url-rels" {
				t.Errorf("missing URL relations: %s", r.URL)
			}
			io.WriteString(w, `{"relations":[{"type":"wikidata","url":{"resource":"https://www.wikidata.org/wiki/Q42"}}]}`)
		case r.URL.Host == "www.wikidata.org":
			if query.Get("entity") != "Q42" || query.Get("property") != "P18" {
				t.Errorf("unexpected Wikidata claim: %s", r.URL)
			}
			io.WriteString(w, `{"claims":{"P18":[
				{"rank":"normal","mainsnak":{"datavalue":{"value":"Old photo.jpg"}}},
				{"rank":"preferred","mainsnak":{"datavalue":{"value":"Artist photo.jpg"}}}
			]}}`)
		case r.URL.Host == "commons.wikimedia.org":
			if query.Get("titles") != "File:Artist photo.jpg" {
				t.Errorf("unexpected Commons file: %s", r.URL)
			}
			io.WriteString(w, `{"query":{"pages":[{"imageinfo":[{
				"thumburl":"https://upload.wikimedia.org/photo.jpg",
				"descriptionurl":"https://commons.wikimedia.org/wiki/File:Artist_photo.jpg",
				"extmetadata":{"Artist":{"value":"<a>Photo &amp; Co</a>"},"License":{"value":"cc-by-4.0"},"LicenseShortName":{"value":"CC BY 4.0"}}
			}]}]}}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client})
	for _, mbid := range []string{"", id} {
		photo, err := p.LookupArtistPhoto(t.Context(), "Local Alias", mbid)
		if err != nil || photo == nil || photo.URL != "https://upload.wikimedia.org/photo.jpg" ||
			photo.SourceURL != "https://commons.wikimedia.org/wiki/File:Artist_photo.jpg" || photo.Credit != "Photo & Co · CC BY 4.0" {
			t.Fatalf("LookupArtistPhoto(%q) = %+v, %v", mbid, photo, err)
		}
	}
}

func TestLookupArtistPhotoSkipsAmbiguousNames(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/artist" {
			t.Errorf("unexpected lookup for ambiguous artist: %s", r.URL)
		}
		io.WriteString(w, `{"artists":[{"id":"one","name":"Artist"},{"id":"two","name":"Artist"}]}`)
	})
	p := New(Options{BaseURL: "https://mock.mb", HTTPClient: client})
	photo, err := p.LookupArtistPhoto(t.Context(), "Artist", "")
	if photo != nil || !errors.Is(err, scraper.ErrNotFound) {
		t.Fatalf("expected fallback for ambiguous name, got %+v, %v", photo, err)
	}
}
