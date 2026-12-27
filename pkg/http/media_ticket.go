package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/media"
)

const (
	// defaultMediaTicketTTL bounds cast playback tickets to a single viewing session.
	defaultMediaTicketTTL = 2 * time.Hour
	maxMediaTicketTTL     = 6 * time.Hour
)

type mediaPlayTicket struct {
	ItemID    string
	ExpiresAt time.Time
}

// MediaTicketStore issues short-lived opaque tokens bound to a single media item.
// AirPlay / DLNA / Chromecast receivers fetch playback URLs directly without forwarding
// session cookies or Authorization headers, so a scoped ticket URL enables secure casting.
type MediaTicketStore struct {
	mu      sync.Mutex
	tickets map[string]mediaPlayTicket
}

func NewMediaTicketStore() *MediaTicketStore {
	return &MediaTicketStore{
		tickets: make(map[string]mediaPlayTicket),
	}
}

func (ts *MediaTicketStore) Issue(itemID string, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = defaultMediaTicketTTL
	}
	if ttl > maxMediaTicketTTL {
		ttl = maxMediaTicketTTL
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw[:])
	now := time.Now().UTC()
	exp := now.Add(ttl)

	ts.mu.Lock()
	for k, v := range ts.tickets {
		if now.After(v.ExpiresAt) {
			delete(ts.tickets, k)
		}
	}
	ts.tickets[token] = mediaPlayTicket{
		ItemID:    itemID,
		ExpiresAt: exp,
	}
	ts.mu.Unlock()

	return token, exp, nil
}

func (ts *MediaTicketStore) Resolve(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	now := time.Now().UTC()
	ts.mu.Lock()
	entry, ok := ts.tickets[token]
	if ok && now.After(entry.ExpiresAt) {
		delete(ts.tickets, token)
		ok = false
	}
	ts.mu.Unlock()
	if !ok {
		return "", false
	}
	return entry.ItemID, true
}

// NewMediaPlayAPI serves ticket-authenticated media direct play and fMP4 HLS remux streams
// under /api/media/play/{ticket}/... for AirPlay, DLNA, and native AVPlayer playback.
func NewMediaPlayAPI(s *media.Service, tickets *MediaTicketStore) http.Handler {
	m := http.NewServeMux()
	resolve := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		if tickets == nil {
			jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "播放凭证无效或已过期"}, w)
			return "", false
		}
		itemID, ok := tickets.Resolve(r.PathValue("ticket"))
		if !ok {
			jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "播放凭证无效或已过期"}, w)
			return "", false
		}
		return itemID, true
	}

	m.HandleFunc("GET /{ticket}/file", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		serveMediaFile(s, itemID, "file", w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		serveRemuxPlaylist(s, itemID, 0, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/{file}", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		serveRemuxSegment(s, itemID, r.PathValue("file"), 0, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/a/{audio}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		serveRemuxPlaylist(s, itemID, idx, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/a/{audio}/{file}", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		serveRemuxSegment(s, itemID, r.PathValue("file"), idx, w, r)
	})
	m.HandleFunc("GET /{ticket}/hls/{quality}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		data, err := s.HLSPlaylist(itemID, r.PathValue("quality"), func(ctxID string, index int) string {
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
	m.HandleFunc("GET /{ticket}/hls/{quality}/ts/{ctx}/{segment}", func(w http.ResponseWriter, r *http.Request) {
		itemID, ok := resolve(w, r)
		if !ok {
			return
		}
		seg := strings.TrimSuffix(r.PathValue("segment"), ".ts")
		index, err := strconv.Atoi(seg)
		if err != nil || index < 0 {
			mediaResult(w, nil, media.ErrSession)
			return
		}
		chunk, err := s.HLSChunk(itemID, r.PathValue("ctx"), r.PathValue("quality"), index)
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
	return m
}
