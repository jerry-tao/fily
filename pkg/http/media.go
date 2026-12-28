package http

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/video"
)

func NewMediaAPI(s *media.Service, indexing func(int) bool) http.Handler {
	return NewMediaAPIWithTickets(s, indexing, NewMediaTicketStore())
}

func NewMediaAPIWithTickets(s *media.Service, indexing func(int) bool, tickets *MediaTicketStore) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /sources", func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.Sources()
		for i, src := range rows {
			// A new bucket may still be publishing its first file index.
			if src.BucketID > 0 && src.State == "ready" && indexing(src.BucketID) {
				rows[i].State = "indexing"
			}
		}
		mediaResult(w, rows, err)
	})
	m.HandleFunc("POST /sources", func(w http.ResponseWriter, r *http.Request) {
		var src media.Source
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&src) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		id, err := s.Add(src)
		if err != nil {
			code := 400
			if errors.Is(err, media.ErrOverlap) {
				code = 409
			}
			jsonResponse(code, Error{Code: code, Err: err.Error()}, w)
			return
		}
		jsonResponse(201, map[string]int{"id": id}, w)
	})
	m.HandleFunc("DELETE /sources/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		mediaResult(w, nil, s.Remove(id))
	})
	m.HandleFunc("POST /sources/{id}/refresh", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		mediaResult(w, nil, s.Refresh(id))
	})
	m.HandleFunc("POST /sources/{id}/rebind", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if err := s.Rebind(id); err != nil {
			jsonResponse(409, Error{Code: 409, Err: err.Error()}, w)
			return
		}
		JSONResponse(nil, w)
	})
	m.HandleFunc("GET /sources/{id}/issues", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		rows, err := s.Issues(id)
		mediaResult(w, rows, err)
	})
	m.HandleFunc("GET /home", func(w http.ResponseWriter, r *http.Request) {
		home, err := s.Home(mediaAccountID(r))
		mediaResult(w, home, err)
	})
	m.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		sourceID, _ := strconv.Atoi(q.Get("sourceId"))
		kind := q.Get("kind")
		if offset < 0 || (kind != "movie" && kind != "show") {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		rows, err := s.CatalogPage(media.CatalogQuery{
			Kind:     kind,
			Search:   q.Get("q"),
			Sort:     q.Get("sort"),
			Genre:    q.Get("genre"),
			Year:     q.Get("year"),
			SourceID: sourceID,
			Offset:   offset,
		})
		more := len(rows) > 60
		if more {
			rows = rows[:60]
		}
		mediaResult(w, map[string]any{"items": rows, "more": more}, err)
	})
	m.HandleFunc("GET /facets", func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		if kind != "movie" && kind != "show" {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		facets, err := s.Facets(kind)
		mediaResult(w, facets, err)
	})
	m.HandleFunc("GET /scrape/providers", func(w http.ResponseWriter, r *http.Request) {
		mediaResult(w, s.ScraperProviders(), nil)
	})
	m.HandleFunc("GET /scrape/artwork", func(w http.ResponseWriter, r *http.Request) {
		raw, err := s.PreviewScrapeArtwork(r.Context(), r.URL.Query().Get("url"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(raw))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(raw)
	})
	m.HandleFunc("GET /scrape/queue", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		summaryOnly := q.Get("summary") == "1" || q.Get("summary") == "true"
		out, err := s.ScrapeQueuePage(r.Context(), media.ScrapeQueueQuery{
			Tab:         q.Get("tab"),
			Query:       q.Get("q"),
			Limit:       limit,
			Offset:      offset,
			SummaryOnly: summaryOnly,
		})
		mediaResult(w, out, err)
	})
	m.HandleFunc("POST /scrape/run", func(w http.ResponseWriter, r *http.Request) {
		var input media.TriggerAutoScrapeRequest
		if r.ContentLength != 0 {
			typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
				ErrorResponse(ErrInvalidParam, w)
				return
			}
		}
		mediaResult(w, map[string]bool{"ok": true}, s.TriggerAutoScrape(r.Context(), input.Mode))
	})
	m.HandleFunc("POST /scrape/queue/{id}/confirm", func(w http.ResponseWriter, r *http.Request) {
		var input media.ConfirmScrapeCandidateRequest
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.ConfirmScrapeCandidate(r.Context(), mediaAccountID(r), r.PathValue("id"), input)
		mediaResult(w, out, err)
	})
	m.HandleFunc("POST /scrape/queue/{id}/dismiss", func(w http.ResponseWriter, r *http.Request) {
		mediaResult(w, map[string]bool{"ok": true}, s.DismissScrapeReview(r.Context(), r.PathValue("id")))
	})
	m.HandleFunc("POST /scrape/search", func(w http.ResponseWriter, r *http.Request) {
		var input media.ScrapeSearchRequest
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.ScrapeSearch(r.Context(), input)
		mediaResult(w, out, err)
	})
	m.HandleFunc("POST /scrape/fetch", func(w http.ResponseWriter, r *http.Request) {
		var input media.ScrapeFetchRequest
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.ScrapeFetch(r.Context(), input)
		mediaResult(w, out, err)
	})
	m.HandleFunc("POST /items/{id}/scrape", func(w http.ResponseWriter, r *http.Request) {
		var input media.ApplyScrapeRequest
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		out, err := s.ApplyScrape(r.Context(), mediaAccountID(r), r.PathValue("id"), input)
		mediaResult(w, out, err)
	})
	m.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.DetailForAccount(r.PathValue("id"), mediaAccountID(r))
		mediaResult(w, v, err)
	})
	m.HandleFunc("PUT /items/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Position float64 `json:"position"`
			Duration float64 `json:"duration"`
		}
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		mediaResult(w, nil, s.RecordPlayback(mediaAccountID(r), r.PathValue("id"), input.Position, input.Duration))
	})
	m.HandleFunc("GET /subtitles/providers", func(w http.ResponseWriter, r *http.Request) {
		mediaResult(w, s.SubtitleProviders(), nil)
	})
	m.HandleFunc("GET /items/{id}/subtitles/search", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		rows, err := s.SearchSubtitles(r.Context(), r.PathValue("id"), query.Get("provider"), query.Get("q"), query.Get("language"))
		mediaResult(w, rows, err)
	})
	m.HandleFunc("POST /items/{id}/subtitles/download", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			media.SubtitleDownload
			Provider string `json:"provider"`
		}
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if typ != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		track, err := s.DownloadSubtitle(r.Context(), mediaAccountID(r), r.PathValue("id"), input.Provider, input.SubtitleDownload)
		mediaResult(w, track, err)
	})
	m.HandleFunc("GET /items/{id}/tracks", func(w http.ResponseWriter, r *http.Request) {
		tracks, err := s.Tracks(r.Context(), r.PathValue("id"))
		mediaResult(w, tracks, err)
	})
	m.HandleFunc("GET /items/{id}/streams", func(w http.ResponseWriter, r *http.Request) {
		streams, err := s.Streams(r.PathValue("id"))
		mediaResult(w, streams, err)
	})
	m.HandleFunc("POST /items/{id}/play-ticket", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f, err := s.Open(id, "file")
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		_ = f.Close()
		token, expiresAt, err := tickets.Issue(id, defaultMediaTicketTTL)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		JSONResponse(map[string]any{
			"ticket":    token,
			"expiresAt": expiresAt.Format(time.RFC3339),
			"directUrl": "/api/media/play/" + token + "/file",
			"remuxUrl":  "/api/media/play/" + token + "/remux/index.m3u8",
		}, w)
	})
	m.HandleFunc("GET /items/{id}/remux/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		serveRemuxPlaylist(s, r.PathValue("id"), 0, w, r)
	})
	m.HandleFunc("GET /items/{id}/remux/{file}", func(w http.ResponseWriter, r *http.Request) {
		serveRemuxSegment(s, r.PathValue("id"), r.PathValue("file"), 0, w, r)
	})
	m.HandleFunc("GET /items/{id}/remux/a/{audio}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		serveRemuxPlaylist(s, r.PathValue("id"), idx, w, r)
	})
	m.HandleFunc("GET /items/{id}/remux/a/{audio}/{file}", func(w http.ResponseWriter, r *http.Request) {
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		serveRemuxSegment(s, r.PathValue("id"), r.PathValue("file"), idx, w, r)
	})
	m.HandleFunc("GET /items/{id}/hls/{quality}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		data, err := s.HLSPlaylist(r.PathValue("id"), r.PathValue("quality"), func(ctxID string, index int) string {
			return fmt.Sprintf("ts/%s/%d.ts", ctxID, index)
		})
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	})
	m.HandleFunc("GET /items/{id}/hls/{quality}/ts/{ctx}/{segment}", func(w http.ResponseWriter, r *http.Request) {
		seg := strings.TrimSuffix(r.PathValue("segment"), ".ts")
		index, err := strconv.Atoi(seg)
		if err != nil || index < 0 {
			mediaResult(w, nil, media.ErrSession)
			return
		}
		chunk, err := s.HLSChunk(r.PathValue("id"), r.PathValue("ctx"), r.PathValue("quality"), index)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		defer chunk.Close()
		w.Header().Set("Content-Type", "video/MP2T")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.Copy(w, chunk)
	})
	m.HandleFunc("GET /items/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
		if mode == "" || mode == "origin" {
			serveMediaFile(s, r.PathValue("id"), "download", w, r)
			return
		}
		quality := strings.TrimSpace(r.URL.Query().Get("quality"))
		audioIdx := 0
		if rawAudio := strings.TrimSpace(r.URL.Query().Get("audio")); rawAudio != "" {
			if parsed, err := strconv.Atoi(rawAudio); err == nil && parsed >= 0 {
				audioIdx = parsed
			}
		}
		if err := s.StreamOfflineExport(r.Context(), r.PathValue("id"), mode, quality, audioIdx, w); err != nil {
			mediaResult(w, nil, err)
		}
	})
	m.HandleFunc("GET /items/{id}/tracks/{key}", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		if r.URL.Query().Get("full") == "1" && strings.HasPrefix(key, "p") {
			data, err := s.FullBitmapSubtitle(r.Context(), r.PathValue("id"), key)
			if err != nil {
				mediaResult(w, nil, err)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
			return
		}
		start, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		data, kind, err := s.TrackData(r.Context(), r.PathValue("id"), key, start)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	})
	m.HandleFunc("GET /items/{id}/{role}", func(w http.ResponseWriter, r *http.Request) {
		serveMediaFile(s, r.PathValue("id"), r.PathValue("role"), w, r)
	})
	return m
}

func serveRemuxPlaylist(s *media.Service, itemID string, audioIdx int, w http.ResponseWriter, r *http.Request) {
	data, err := s.RemuxPlaylistForAudio(r.Context(), itemID, audioIdx)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// Relative rendition filenames work with both authenticated and play-ticket routes.
func remuxPlaylistRendition(filename string) (string, bool) {
	switch filename {
	case "stream.m3u8":
		return "", true
	case "native.m3u8":
		return "native", true
	case "aac.m3u8":
		return "aac", true
	default:
		return "", false
	}
}

func serveRemuxSegment(s *media.Service, itemID, filename string, audioIdx int, w http.ResponseWriter, r *http.Request) {
	if rendition, ok := remuxPlaylistRendition(filename); ok {
		data, err := s.RemuxRenditionPlaylistForAudio(r.Context(), itemID, audioIdx, rendition)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return
	}
	if trackKey, kind, start, ok := media.ParseRemuxSubtitleFile(filename); ok {
		if kind == "playlist" {
			data, err := s.RemuxSubtitlePlaylistForAudio(r.Context(), itemID, trackKey, audioIdx)
			if err != nil {
				mediaResult(w, nil, err)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
			return
		}
		var (
			data []byte
			err  error
		)
		if kind == "segment" {
			data, err = s.RemuxSubtitleSegmentVTTForAudio(r.Context(), itemID, trackKey, start, audioIdx)
		} else {
			data, err = s.RemuxSubtitleVTTForAudio(r.Context(), itemID, trackKey, audioIdx)
		}
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return
	}
	f, contentType, err := s.RemuxSegmentForAudio(r.Context(), itemID, filename, audioIdx)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	if st.Size() == 0 {
		w.Header().Set("Cache-Control", "no-store")
		jsonResponse(http.StatusServiceUnavailable, Error{Code: http.StatusServiceUnavailable, Err: "媒体片段尚未就绪"}, w)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filename, st.ModTime(), f)
}

func serveMediaFile(s *media.Service, itemID, role string, w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"
	if role == "poster" && !refresh {
		data, modified, ok, err := s.CachedPoster(r.Context(), itemID)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		if ok {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.ServeContent(w, r, "poster.jpg", time.Unix(0, modified), bytes.NewReader(data))
			return
		}
	}
	f, err := s.Open(itemID, role)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	ext := strings.ToLower(filepath.Ext(st.Name()))
	typ := videoMIMETypes[ext]
	if typ == "" && ext == ".tbn" {
		typ = "image/jpeg"
	}
	if typ == "" {
		typ = mime.TypeByExtension(ext)
	}
	if typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	disposition := "inline"
	if role == "download" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": st.Name()}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if role == "poster" {
		data, err := s.Poster(r.Context(), itemID, f, st)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		if refresh {
			w.Header().Set("Cache-Control", "private, no-store")
		} else {
			w.Header().Set("Cache-Control", "private, max-age=300")
		}
		if len(data) > 0 {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Disposition", "inline")
			http.ServeContent(w, r, "poster.jpg", st.ModTime(), bytes.NewReader(data))
			return
		}
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}
func mediaAccountID(r *http.Request) int {
	if p, ok := principalFromRequest(r); ok {
		return p.AccountID
	}
	return 0
}
func mediaResult(w http.ResponseWriter, value any, err error) {
	if err == nil {
		JSONResponse(value, w)
		return
	}
	code := 500
	switch {
	case errors.Is(err, media.ErrTrack), errors.Is(err, media.ErrQuality), errors.Is(err, media.ErrNotPlayable), errors.Is(err, scraper.ErrNotConfigured), errors.Is(err, video.ErrRemuxUnsupported), errors.Is(err, video.ErrRemuxSegment), errors.Is(err, video.ErrRemuxAudioTrack):
		code = 400
	case errors.Is(err, scraper.ErrUnauthorized):
		code = 401
	case errors.Is(err, media.ErrSubtitleExists):
		code = 409
	case errors.Is(err, media.ErrTrackRead):
		code = 422
	case errors.Is(err, scraper.ErrRateLimited):
		code = 429
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, os.ErrNotExist), errors.Is(err, scraper.ErrNotFound), errors.Is(err, media.ErrSession):
		code = 404
	case errors.Is(err, os.ErrPermission):
		code = 403
	case errors.Is(err, media.ErrOffline), errors.Is(err, media.ErrTranscodeUnavailable), errors.Is(err, scraper.ErrNoAvailableProvider):
		code = 503
	}
	jsonResponse(code, Error{Code: code, Err: err.Error()}, w)
}
