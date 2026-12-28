package wikimedia

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
)

func TestLookupArtistPhoto(t *testing.T) {
	const id = "907cf35c-7630-4c08-8176-2d52a0ddb3f1"
	client := &http.Client{Transport: photoTestTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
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
		return w.Result(), nil
	})}
	mb := musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client})
	for _, ids := range []scraper.ExternalIDs{nil, {"musicbrainz_artist": id}, {"wikidata": "Q42"}} {
		p := New(mb.ResolveArtistWikidata, Options{HTTPClient: client})
		if ids.Get("wikidata") != "" {
			p = New(nil, Options{HTTPClient: client})
		}
		photo, err := p.LookupArtistPhoto(t.Context(), scraper.LookupRequest{Kind: scraper.KindArtist, Artist: "Local Alias", ExternalIDs: ids})
		if err != nil || photo == nil || photo.URL != "https://upload.wikimedia.org/photo.jpg" ||
			photo.SourceURL != "https://commons.wikimedia.org/wiki/File:Artist_photo.jpg" || photo.Credit != "Photo & Co · CC BY 4.0" {
			t.Fatalf("LookupArtistPhoto(%v) = %+v, %v", ids, photo, err)
		}
	}
}

type photoTestTransport func(*http.Request) (*http.Response, error)

func (f photoTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
