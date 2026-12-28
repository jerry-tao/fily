package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/lrclib"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
	"github.com/jerry-tao/fily/pkg/scraper/wikimedia"
	"github.com/stretchr/testify/require"
)

func TestMusicSourceRequestsOnlyQueueScans(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	b := &db.Bucket{Name: "Music", Location: t.TempDir() + "/offline"}
	require.NoError(t, database.CreateBucket(b))
	// Intentionally don't start the worker. No request should touch the mount.
	s := music.New(t.TempDir(), database)
	api := NewMusicAPI(s, database.Music())
	request := func(method, path, input string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(input))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	path := fmt.Sprintf("/sources/%d", b.ID)
	want := fmt.Sprintf(`[{"bucketId":%d,"path":"/"}]`, b.ID)
	require.JSONEq(t, "[]", request("GET", "/sources", "", 200))
	require.JSONEq(t, want, request("PUT", path, "", 200))
	require.JSONEq(t, want, request("GET", "/sources", "", 200))
	request("POST", "/scan", "", http.StatusAccepted)
	require.JSONEq(t, `{"sources":`+want+`,"scanning":true,"tracks":[],"warnings":[]}`, request("GET", "/library", "", 200))
	running, pending := s.ScanActivity()
	require.Zero(t, running)
	require.Equal(t, 1, pending)
	require.JSONEq(t, "[]", request("DELETE", path, "", 200))
	_, pending = s.ScanActivity()
	require.Zero(t, pending)
	request("POST", "/source", fmt.Sprintf(`{"bucketId":%d,"enabled":true}`, b.ID), 200)
	_, pending = s.ScanActivity()
	require.Equal(t, 1, pending)
}

func TestMusicMetadataRejectsAmbiguousInput(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer database.Close()
	api := NewMusicAPI(music.New(t.TempDir(), database), database.Music())
	post := func(endpoint, body string, auth bool) int {
		r := httptest.NewRequest("POST", "/metadata/"+endpoint, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r = r.WithContext(context.WithValue(r.Context(), accountContextKey{}, 1))
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code
	}
	for _, endpoint := range []string{"preview", "apply"} {
		require.Equal(t, 401, post(endpoint, "{}", false))
		require.Equal(t, 400, post(endpoint, "{}", true))
	}
	for _, body := range []string{
		`{"items":[{"trackId":"1","base":"abc","changes":{"artist":"Name","artist":null}}]}`,
		`{"items":[{"trackId":"1","path":"other.mp3","changes":{"artist":"x"}}]}`,
		`{"items":[{"trackId":"1","base":"abc","changes":{"artist":"x"}}]} {}`,
		`{"items":[{"changes":{"artist":false}}]}`,
	} {
		require.Equal(t, 400, post("apply", body, true))
	}
}

func TestMusicFilesRejectsInvalidRangeParams(t *testing.T) {
	handler := MusicFiles(nil, http.NotFoundHandler())
	for _, query := range []string{
		"music=flac&start=-1",
		"music=flac&start=abc",
		"music=flac&start=NaN",
		"music=flac&end=-5",
		"music=flac&end=Inf",
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/Music/song.m4a?"+query, nil))
		require.Equal(t, http.StatusBadRequest, w.Code, query)
	}
}

type mockRoundTripFunc func(*http.Request) (*http.Response, error)

func (f mockRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockScraperClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: mockRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler(w, r)
			return w.Result(), nil
		}),
	}
}

func TestMusicArtistPhotoCachesMissingPhoto(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	s := music.New(t.TempDir(), database)
	queries := 0
	client := mockScraperClient(func(w http.ResponseWriter, r *http.Request) {
		queries++
		require.Equal(t, "/artist", r.URL.Path)
		w.Write([]byte(`{"artists":[]}`))
	})
	reg := scraper.NewRegistry()
	mb := musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client})
	require.NoError(t, reg.Register(mb))
	require.NoError(t, reg.Register(wikimedia.New(mb.ResolveArtistWikidata, wikimedia.Options{HTTPClient: client})))
	s.SetScrapers(reg)
	api := NewMusicAPI(s, database.Music())
	for _, name := range []string{"Artist", "Artist", "Various+Artists"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/artist-photo?name="+name, nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, "null", w.Body.String())
	}
	require.Equal(t, 1, queries)
}

func TestMusicArtistPhotoStoresUploadsAndDownloadsLocally(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	const mbid = "907cf35c-7630-4c08-8176-2d52a0ddb3f1"
	var remote, manual bytes.Buffer
	require.NoError(t, png.Encode(&remote, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	require.NoError(t, png.Encode(&manual, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	downloads := 0
	client := mockScraperClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "mock.mb":
			if r.URL.Path == "/release/release-id" {
				fmt.Fprintf(w, `{"id":"release-id","title":"Album","artist-credit":[{"name":"Artist","artist":{"id":%q}}]}`, mbid)
				return
			}
			require.Equal(t, "/artist/"+mbid, r.URL.Path)
			io.WriteString(w, `{"relations":[{"type":"wikidata","url":{"resource":"https://www.wikidata.org/wiki/Q42"}}]}`)
		case "www.wikidata.org":
			io.WriteString(w, `{"claims":{"P18":[{"rank":"normal","mainsnak":{"datavalue":{"value":"Example.png"}}}]}}`)
		case "commons.wikimedia.org":
			io.WriteString(w, `{"query":{"pages":[{"imageinfo":[{
				"thumburl":"https://upload.wikimedia.org/thumb.png",
				"descriptionurl":"https://commons.wikimedia.org/wiki/File:Example.png",
				"extmetadata":{"Artist":{"value":"Example Author"},"License":{"value":"cc-by-sa-4.0"},"LicenseShortName":{"value":"CC BY-SA 4.0"}}
			}]}]}}`)
		case "upload.wikimedia.org":
			downloads++
			w.Write(remote.Bytes())
		default:
			t.Fatalf("unexpected network request: %s", r.URL)
		}
	})
	root := t.TempDir()
	s := music.New(root, database)
	reg := scraper.NewRegistry()
	mb := musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client})
	require.NoError(t, reg.Register(mb))
	require.NoError(t, reg.Register(wikimedia.New(mb.ResolveArtistWikidata, wikimedia.Options{HTTPClient: client})))
	s.SetScrapers(reg)
	api := NewMusicAPI(s, database.Music())
	request := func(method, path string, body []byte, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/json")
		}
		api.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountContextKey{}, 1)))
		require.Equal(t, status, w.Code, w.Body.String())
		return w
	}
	readPhoto := func(w *httptest.ResponseRecorder) music.ArtistPhotoView {
		t.Helper()
		var photo music.ArtistPhotoView
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &photo))
		return photo
	}
	imagePath := func(photo music.ArtistPhotoView) string {
		t.Helper()
		require.True(t, strings.HasPrefix(photo.URL, "/api/music/artist-photo/image?"), photo.URL)
		return strings.TrimPrefix(photo.URL, "/api/music")
	}
	const path = "/artist-photo?name=Artist"
	const fetchAlbum = `{"providerId":"musicbrainz","id":"release-id","kind":"album"}`
	for range 2 {
		request("POST", "/scrape/fetch", []byte(fetchAlbum), 200)
	}
	require.Equal(t, 1, downloads)
	online := readPhoto(request("GET", path, nil, 200))
	require.False(t, online.Manual)
	require.Equal(t, "https://creativecommons.org/licenses/by-sa/4.0/", online.LicenseURL)
	require.Equal(t, "Example Author · CC BY-SA 4.0", online.Credit)
	w := request("GET", imagePath(online), nil, 200)
	require.Equal(t, "image/png", w.Header().Get("Content-Type"))
	require.Equal(t, remote.Bytes(), w.Body.Bytes())
	custom := readPhoto(request("PUT", path, manual.Bytes(), 200))
	require.True(t, custom.Manual)
	request("PUT", path, []byte("invalid image"), 422)

	// A new service can read both stored images without a configured network provider.
	s = music.New(root, database)
	s.SetScrapers(nil)
	api = NewMusicAPI(s, database.Music())
	require.Equal(t, custom, readPhoto(request("GET", path+"&mbid="+mbid, nil, 200)))
	require.Equal(t, manual.Bytes(), request("GET", imagePath(custom), nil, 200).Body.Bytes())
	_, err = s.MergeArtists(t.Context(), 1, music.MergeArtistsRequest{CanonicalName: "Renamed", Aliases: []string{"Artist"}})
	require.NoError(t, err)
	require.Equal(t, custom, readPhoto(request("GET", "/artist-photo?name=Renamed&manual=1", nil, 200)))
	request("DELETE", "/artist-photo?name=Renamed", nil, 200)
	require.Equal(t, online, readPhoto(request("GET", path+"&mbid="+mbid, nil, 200)))
	require.Equal(t, remote.Bytes(), request("GET", imagePath(online), nil, 200).Body.Bytes())
	request("GET", imagePath(custom), nil, 404)
	require.Equal(t, 1, downloads)
}

func TestMusicScrapeEndpoints(t *testing.T) {
	mbClient := mockScraperClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/recording":
			w.Write([]byte(`{"recordings":[{"id":"rec-1","title":"晴天","score":99,"artist-credit":[{"name":"周杰伦"}],"releases":[{"id":"rel-1","title":"叶惠美","status":"Official","date":"2003-07-31"}]}]}`))
		case "/recording/rec-1":
			w.Write([]byte(`{"id":"rec-1","title":"晴天","length":269000,"artist-credit":[{"name":"周杰伦"}],"releases":[{"id":"rel-1","title":"叶惠美","status":"Official","date":"2003-07-31","artist-credit":[{"name":"周杰伦"}]}]}`))
		case "/release/rel-1":
			w.Write([]byte(`{"id":"rel-1","title":"Example Album","media":[{"position":1,"tracks":[{"position":1,"title":"藍色的海"},{"position":2,"title":"Quiet Morning"}]}]}`))
		default:
			http.NotFound(w, r)
		}
	})

	lrcClient := mockScraperClient(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer database.Close()

	s := music.New(t.TempDir(), database)
	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: mbClient, MinInterval: 0})))
	require.NoError(t, reg.Register(lrclib.New(lrclib.Options{BaseURL: "https://mock.lrc", HTTPClient: lrcClient})))
	s.SetScrapers(reg)

	api := NewMusicAPI(s, database.Music())

	// 1. List providers.
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/scrape/providers", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var providers []scraper.ProviderInfo
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &providers))
	require.Len(t, providers, 2)

	// 2. Search track candidates.
	req := httptest.NewRequest(http.MethodPost, "/scrape/search", strings.NewReader(`{"title":"晴天","artist":"周杰伦"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	api.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var searchRes music.ScrapeSearchResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &searchRes))
	require.Len(t, searchRes.Candidates, 1)
	require.Equal(t, "rec-1", searchRes.Candidates[0].ID)

	// 3. Fetch track detail.
	req = httptest.NewRequest(http.MethodPost, "/scrape/fetch", strings.NewReader(`{"providerId":"musicbrainz","id":"rec-1","kind":"track"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	api.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var meta scraper.MusicMetadata
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &meta))
	require.Equal(t, "晴天", meta.Title)
	require.Equal(t, "叶惠美", meta.Album)

	t.Run("album matches are scoped to the supplied tracks", func(t *testing.T) {
		fetch := func(localTracks string) map[string]int {
			t.Helper()
			body := `{"providerId":"musicbrainz","id":"rel-1","kind":"album"` + localTracks + `}`
			req := httptest.NewRequest(http.MethodPost, "/scrape/fetch", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			api.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var result struct {
				scraper.MusicMetadata
				TrackMatches map[string]int `json:"trackMatches"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
			require.Len(t, result.Tracks, 2)
			return result.TrackMatches
		}
		require.Equal(t, map[string]int{"101": 1, "102": 0}, fetch(`,"localTracks":[{"trackId":"101","fileName":"01 - Quiet Morning.flac"},{"trackId":"102","title":"蓝色的海"},{"trackId":"103","title":"Unknown"}]`))
		require.Nil(t, fetch(""))
	})

	// 4. Lyrics fetch requires auth.
	req = httptest.NewRequest(http.MethodPost, "/lyrics/fetch", strings.NewReader(`{"trackId":"1"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	api.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)
}
