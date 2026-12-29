package http

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/scraper"
)

type accountContextKey struct{}

func musicResponse(w http.ResponseWriter, v any, err error) {
	if err == nil {
		JSONResponse(v, w)
		return
	}
	code := 422
	switch {
	case errors.Is(err, music.ErrRepresentation):
		code = 415
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, os.ErrNotExist), errors.Is(err, scraper.ErrNotFound):
		code = 404
	case errors.Is(err, scraper.ErrNoAvailableProvider):
		code = 503
	case errors.Is(err, scraper.ErrRateLimited):
		code = 429
	case errors.Is(err, fs.ErrBucketOffline):
		code = 409
	case errors.Is(err, context.Canceled):
		code = 408
	}
	jsonResponse(code, Error{Code: code, Err: err.Error()}, w)
}
func musicBody(w http.ResponseWriter, r *http.Request, v any) bool {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return false
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(v)
	if err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return false
	}
	return true
}

// Editing a file requires an unambiguous patch. In particular, the usual
// last-value-wins handling of duplicate JSON keys could turn a set into a delete.
func editBody(w http.ResponseWriter, r *http.Request, v any) bool {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err != nil || !utf8.Valid(data) || dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF || !uniqueKeys(json.NewDecoder(bytes.NewReader(data))) {
		ErrorResponse(ErrInvalidParam, w)
		return false
	}
	return true
}

func uniqueKeys(dec *json.Decoder) bool {
	first, err := dec.Token()
	if err != nil {
		return false
	}
	if first != json.Delim('{') && first != json.Delim('[') {
		return true
	}
	keys := map[string]bool{}
	for dec.More() {
		if first == json.Delim('{') {
			key, e := dec.Token()
			if e != nil {
				return false
			}
			k := strings.ToLower(key.(string))
			if keys[k] {
				return false
			}
			keys[k] = true
		}
		if !uniqueKeys(dec) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}
func NewMusicAPI(s *music.Service, store *db.MusicStore) http.Handler {
	router := mux.NewRouter()
	router.HandleFunc("/library", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.Library(r.Context())
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/summary", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.LibrarySummary(r.Context())
		musicResponse(w, out, err)
	}).Methods("GET")
	parseCatalogQuery := func(r *http.Request) music.CatalogQuery {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		return music.CatalogQuery{
			Query:       q.Get("q"),
			Sort:        q.Get("sort"),
			Genre:       q.Get("genre"),
			Year:        q.Get("year"),
			Bucket:      q.Get("bucket"),
			Cover:       q.Get("cover"),
			Group:       q.Get("group"),
			Dir:         q.Get("dir"),
			ReviewOnly:  q.Get("review") == "1" || q.Get("review") == "true",
			TrackArtist: q.Get("trackArtist") == "1" || q.Get("trackArtist") == "true",
			Original:    q.Get("original") == "1" || q.Get("original") == "true",
			Limit:       limit,
			Offset:      offset,
		}
	}
	router.HandleFunc("/albums", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.AlbumsPage(r.Context(), parseCatalogQuery(r))
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/artists", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ArtistsPage(r.Context(), parseCatalogQuery(r))
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/artists/detail", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if name == "" {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.ArtistDetail(r.Context(), name, parseCatalogQuery(r))
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/tracks", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.TracksPage(r.Context(), parseCatalogQuery(r))
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/tracks/lookup", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			IDs []string `json:"ids"`
		}
		if !musicBody(w, r, &input) {
			return
		}
		if len(input.IDs) > 2000 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		tracks, err := s.TracksByIDs(r.Context(), input.IDs)
		musicResponse(w, map[string]any{"tracks": tracks}, err)
	}).Methods("POST")
	router.HandleFunc("/folders", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Folders(r.Context())
		musicResponse(w, map[string]any{"items": items}, err)
	}).Methods("GET")
	sources := func(w http.ResponseWriter, r *http.Request) {
		out, err := store.Sources()
		musicResponse(w, out, err)
	}
	router.HandleFunc("/sources", sources).Methods("GET")
	router.HandleFunc("/sources/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(mux.Vars(r)["id"])
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		if err := s.SetSource(id, r.Method == http.MethodPut); err != nil {
			musicResponse(w, nil, err)
			return
		}
		sources(w, r)
	}).Methods("PUT", "DELETE")
	router.HandleFunc("/scan", func(w http.ResponseWriter, r *http.Request) {
		if err := store.Invalidate(0, nil); err != nil {
			musicResponse(w, nil, err)
			return
		}
		if err := s.QueueScan(); err != nil {
			musicResponse(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}).Methods("POST")
	router.HandleFunc("/metadata/preview", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input struct {
			TrackIDs []string `json:"trackIds"`
			Album    bool     `json:"album"`
		}
		if !editBody(w, r, &input) {
			return
		}
		if len(input.TrackIDs) == 0 || len(input.TrackIDs) > 500 || !input.Album && len(input.TrackIDs) != 1 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		musicResponse(w, s.PreviewMetadata(r.Context(), account, input.TrackIDs, input.Album), nil)
	}).Methods("POST")
	router.HandleFunc("/metadata/apply", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input struct {
			Items []music.EditItem `json:"items"`
		}
		if !editBody(w, r, &input) {
			return
		}
		if len(input.Items) == 0 || len(input.Items) > 500 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		musicResponse(w, s.ApplyMetadata(r.Context(), account, input.Items), nil)
	}).Methods("POST")
	router.HandleFunc("/scrape/providers", func(w http.ResponseWriter, r *http.Request) {
		musicResponse(w, s.ScraperProviders(), nil)
	}).Methods("GET")
	router.HandleFunc("/scrape/queue", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		summaryOnly := q.Get("summary") == "1" || q.Get("summary") == "true"
		out, err := s.ScrapeQueuePage(r.Context(), music.ScrapeQueueQuery{
			Tab:         q.Get("tab"),
			Query:       q.Get("q"),
			Limit:       limit,
			Offset:      offset,
			SummaryOnly: summaryOnly,
		})
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/scrape/run", func(w http.ResponseWriter, r *http.Request) {
		var input music.TriggerAutoScrapeRequest
		if r.ContentLength != 0 {
			if !musicBody(w, r, &input) {
				return
			}
		}
		musicResponse(w, map[string]bool{"ok": true}, s.TriggerAutoScrape(r.Context(), input.Mode))
	}).Methods("POST")
	router.HandleFunc("/scrape/queue/{id}/detail", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ScrapeQueueDetail(r.Context(), mux.Vars(r)["id"])
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/scrape/queue/{id}/confirm", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input music.ConfirmScrapeCandidateRequest
		if !musicBody(w, r, &input) {
			return
		}
		musicResponse(w, map[string]bool{"ok": true}, s.ConfirmScrapeCandidate(r.Context(), account, mux.Vars(r)["id"], input))
	}).Methods("POST")
	router.HandleFunc("/scrape/queue/{id}/dismiss", func(w http.ResponseWriter, r *http.Request) {
		musicResponse(w, map[string]bool{"ok": true}, s.DismissScrapeReview(r.Context(), mux.Vars(r)["id"]))
	}).Methods("POST")
	router.HandleFunc("/artists/aliases", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ArtistAliasGroups(r.Context())
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/artists/suggestions", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ArtistMergeSuggestions(r.Context())
		musicResponse(w, out, err)
	}).Methods("GET")
	router.HandleFunc("/artists/merge", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input music.MergeArtistsRequest
		if !musicBody(w, r, &input) {
			return
		}
		out, err := s.MergeArtists(r.Context(), account, input)
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/artists/unmerge", func(w http.ResponseWriter, r *http.Request) {
		var input music.UnmergeArtistRequest
		if !musicBody(w, r, &input) {
			return
		}
		musicResponse(w, map[string]bool{"ok": true}, s.UnmergeArtist(r.Context(), input))
	}).Methods("POST")
	router.HandleFunc("/artists/enrich-mb", func(w http.ResponseWriter, r *http.Request) {
		var input music.EnrichArtistsMBRequest
		if r.ContentLength != 0 {
			if !musicBody(w, r, &input) {
				return
			}
		}
		out, err := s.EnrichArtistsFromMusicBrainz(r.Context(), input)
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/scrape/test", func(w http.ResponseWriter, r *http.Request) {
		var input music.ScraperTestRequest
		if r.ContentLength != 0 {
			if !musicBody(w, r, &input) {
				return
			}
		}
		out, err := s.TestScrapers(r.Context(), input)
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/scrape/search", func(w http.ResponseWriter, r *http.Request) {
		var input music.ScrapeSearchRequest
		if !musicBody(w, r, &input) {
			return
		}
		out, err := s.ScrapeSearch(r.Context(), input)
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/scrape/fetch", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			music.ScrapeFetchRequest
			LocalTracks []music.LocalAlbumTrack `json:"localTracks,omitempty"`
		}
		if !musicBody(w, r, &input) {
			return
		}
		out, err := s.ScrapeFetch(r.Context(), input.ScrapeFetchRequest)
		if err == nil && out != nil {
			s.PrefetchScrapedArtistPhotos(r.Context(), out.AlbumArtist, out.Artist, out.ExternalIDs.Get("musicbrainz_artist"))
		}
		if err == nil && out != nil && input.Kind == scraper.KindAlbum && len(input.LocalTracks) > 0 {
			musicResponse(w, struct {
				*scraper.MusicMetadata
				TrackMatches map[string]int `json:"trackMatches"`
			}{out, music.MatchAlbumTracks(input.LocalTracks, out.Tracks)}, nil)
			return
		}
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/lyrics/fetch", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input music.LyricsFetchRequest
		if !musicBody(w, r, &input) {
			return
		}
		out, err := s.FetchLyrics(r.Context(), account, input)
		musicResponse(w, out, err)
	}).Methods("POST")
	router.HandleFunc("/album/cover", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		var input music.AlbumCoverRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&input); err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.SaveAlbumCover(r.Context(), account, input)
		musicResponse(w, out, err)
	}).Methods("POST")
	// Older clients can still manage directory-scoped sources.
	router.HandleFunc("/source", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			db.MusicSource
			Enabled bool `json:"enabled"`
		}
		if !musicBody(w, r, &input) {
			return
		}
		musicResponse(w, true, s.Source(input.MusicSource, input.Enabled))
	}).Methods("POST")
	router.HandleFunc("/playback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, _ := strconv.Atoi(q.Get("id"))
		v, err := s.Playback(r.Context(), id, q.Get("track"))
		musicResponse(w, v, err)
	}).Methods("GET")
	router.HandleFunc("/preparation", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, _ := strconv.Atoi(q.Get("id"))
		start, err := parseOptionalFloat(q.Get("start"))
		if err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		end, err := parseOptionalFloat(q.Get("end"))
		if err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		state, err := s.PreparationRange(r.Context(), id, q.Get("version"), q.Get("mode"), start, end)
		musicResponse(w, state, err)
	}).Methods("GET")
	router.HandleFunc("/prepare", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			ID            int
			Version, Mode string
			Start, End    float64
		}
		if !musicBody(w, r, &v) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Hour)
		defer cancel()
		a, err := s.PrepareRange(ctx, v.ID, v.Version, v.Mode, v.Start, v.End)
		musicResponse(w, a, err)
	}).Methods("POST")
	router.HandleFunc("/cover", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		if err := s.Cover(w, r, id); err != nil {
			musicResponse(w, nil, err)
		}
	}).Methods("GET")
	router.HandleFunc("/artist-photo", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		name, mbid := strings.TrimSpace(q.Get("name")), strings.TrimSpace(q.Get("mbid"))
		if name == "" || len(name) > 512 || len(mbid) > 36 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		if r.Method != http.MethodGet {
			if _, ok := r.Context().Value(accountContextKey{}).(int); !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		switch r.Method {
		case http.MethodPut:
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, music.MaxArtistPhotoSize))
			if err != nil {
				var sizeErr *http.MaxBytesError
				if errors.As(err, &sizeErr) {
					jsonResponse(http.StatusRequestEntityTooLarge, Error{Code: http.StatusRequestEntityTooLarge, Err: "图片为空或超过 10 MB"}, w)
					return
				}
				ErrorResponse(ErrInvalidParam, w)
				return
			}
			photo, err := s.SaveManualArtistPhoto(r.Context(), name, data)
			musicResponse(w, photo, err)
			return
		case http.MethodDelete:
			musicResponse(w, map[string]bool{"ok": true}, s.DeleteManualArtistPhoto(r.Context(), name))
			return
		}
		if q.Get("manual") == "1" {
			photo, err := s.ManualArtistPhoto(r.Context(), name)
			musicResponse(w, photo, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		photo, err := s.ArtistPhoto(ctx, name, mbid)
		musicResponse(w, photo, err)
	}).Methods("GET", "PUT", "DELETE")
	router.HandleFunc("/artist-photo/image", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := strconv.Atoi(q.Get("id"))
		version := q.Get("v")
		if err != nil || id <= 0 || len(version) != 64 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		if err := s.ServeArtistPhoto(w, r, id, version); err != nil {
			musicResponse(w, nil, err)
		}
	}).Methods("GET", "HEAD")
	router.HandleFunc("/collection", func(w http.ResponseWriter, r *http.Request) {
		account, ok := r.Context().Value(accountContextKey{}).(int)
		if !ok {
			w.WriteHeader(401)
			return
		}
		if r.Method == "GET" {
			v, err := store.Collection(account)
			musicResponse(w, v, err)
			return
		}
		var v db.MusicCollection
		if !musicBody(w, r, &v) {
			return
		}
		if v.Revision < 0 || !validCollection(v.Contents) {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		saved, err := store.SaveCollection(account, v)
		if err == nil && !saved {
			jsonResponse(409, Error{Code: 409, Err: "收藏已在其他窗口更改，请刷新后重试"}, w)
			return
		}
		v.Revision++
		musicResponse(w, v, err)
	}).Methods("GET", "PUT")
	return router
}

// Keep malformed clients from saving a document that the library cannot read.
func validCollection(data json.RawMessage) bool {
	var contents struct {
		Favorites []string
		Playlists []struct {
			ID, Name string
			Tracks   []string
		}
		Edits map[string]struct {
			Title, Artist, Album, AlbumArtist, Group string
			CoverID                                  int
		}
		Snapshots map[string]music.Track
	}
	if len(data) == 0 || data[0] != '{' || json.Unmarshal(data, &contents) != nil {
		return false
	}
	for id, t := range contents.Snapshots {
		if t.FileID <= 0 || id != t.ID {
			return false
		}
	}
	seen := make(map[string]bool)
	for _, p := range contents.Playlists {
		if p.ID == "" || p.Name == "" || seen[p.ID] {
			return false
		}
		seen[p.ID] = true
	}
	return true
}

func parseOptionalFloat(raw string) (float64, error) {
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, ErrInvalidParam
	}
	return v, nil
}

func MusicFiles(s *music.Service, files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.URL.Query().Get("music")
		if mode == "" {
			files.ServeHTTP(w, r)
			return
		}
		if isAPIKeyRequest(r) {
			jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		q := r.URL.Query()
		start, err := parseOptionalFloat(q.Get("start"))
		if err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		end, err := parseOptionalFloat(q.Get("end"))
		if err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		seek := q.Get("seek") == "1"
		bucket, p, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		id, err := s.FileID(bucket, "/"+p)
		if err == nil {
			err = s.ServeAudioRange(w, r, id, q.Get("version"), mode, start, end, seek)
		}
		if err != nil {
			musicResponse(w, nil, err)
		}
	})
}
