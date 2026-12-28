package lrclib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	ProviderID       = "lrclib"
	defaultBaseURL   = "https://lrclib.net"
	defaultUserAgent = "Fily/1.0 (https://github.com/jerry-tao/fily)"
	maxResponseBytes = 2 << 20
)

// Options customizes the LRCLIB provider.
type Options struct {
	BaseURL    string
	UserAgent  string
	HTTPClient *http.Client
}

// Provider implements scraper.LyricsProvider backed by LRCLIB.
type Provider struct {
	mu        sync.Mutex
	baseURL   string
	userAgent string
	client    *http.Client
}

// New creates an LRCLIB lyrics provider.
func New(opts ...Options) *Provider {
	p := &Provider{
		baseURL:   defaultBaseURL,
		userAgent: defaultUserAgent,
		client:    scraper.NewHTTPClient(15 * time.Second),
	}
	if len(opts) > 0 {
		o := opts[0]
		if o.BaseURL != "" {
			p.baseURL = strings.TrimRight(o.BaseURL, "/")
		}
		if o.UserAgent != "" {
			p.userAgent = o.UserAgent
		}
		if o.HTTPClient != nil {
			p.client = o.HTTPClient
		}
	}
	return p
}

var (
	_ scraper.Provider       = (*Provider)(nil)
	_ scraper.LyricsProvider = (*Provider)(nil)
)

func (p *Provider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		Website:      "https://lrclib.net/",
		ID:           ProviderID,
		Name:         "LRCLIB",
		Description:  "开源免费歌词库，支持时间轴同步歌词（.lrc）与纯文本歌词",
		Kinds:        []scraper.Kind{scraper.KindTrack},
		Capabilities: []scraper.Capability{scraper.CapLyrics},
		AuthRequired: false,
	}
}

func (p *Provider) Configure(cfg scraper.Config) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ua := cfg.String("userAgent"); ua != "" {
		p.userAgent = ua
	}
	return nil
}

func (p *Provider) Test(ctx context.Context) error {
	params := url.Values{}
	params.Set("q", "test")
	var out []lrcRecord
	return p.getJSON(ctx, "/api/search", params, &out)
}

func (p *Provider) FetchLyrics(ctx context.Context, req scraper.LookupRequest) (*scraper.Lyrics, error) {
	if req.Kind != "" && req.Kind != scraper.KindTrack {
		return nil, scraper.ErrUnsupported
	}
	title := strings.TrimSpace(req.Title)
	artist := strings.TrimSpace(req.Artist)
	album := strings.TrimSpace(req.Album)
	if title == "" {
		return nil, scraper.ErrNotFound
	}

	// 1. Exact lookup when track, artist, and duration are available.
	if artist != "" && req.DurationSec > 0 {
		params := url.Values{}
		params.Set("track_name", title)
		params.Set("artist_name", artist)
		if album != "" {
			params.Set("album_name", album)
		}
		params.Set("duration", strconv.Itoa(req.DurationSec))

		var rec lrcRecord
		err := p.getJSON(ctx, "/api/get", params, &rec)
		if err == nil {
			if lyr := rec.toLyrics(); lyr != nil {
				return lyr, nil
			}
		} else if !errors.Is(err, scraper.ErrNotFound) {
			return nil, err
		}
	}

	// 2. Fallback to search and pick the best matching record.
	params := url.Values{}
	if artist != "" {
		params.Set("track_name", title)
		params.Set("artist_name", artist)
		if album != "" {
			params.Set("album_name", album)
		}
	} else {
		params.Set("q", title)
	}
	var results []lrcRecord
	if err := p.getJSON(ctx, "/api/search", params, &results); err != nil {
		return nil, err
	}
	best := pickBest(results, req.DurationSec)
	if best == nil {
		return nil, scraper.ErrNotFound
	}
	return best, nil
}

type lrcRecord struct {
	ID           int     `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

func (r lrcRecord) toLyrics() *scraper.Lyrics {
	synced := strings.TrimSpace(r.SyncedLyrics)
	plain := strings.TrimSpace(r.PlainLyrics)
	if synced == "" && plain == "" && !r.Instrumental {
		return nil
	}
	return &scraper.Lyrics{
		ProviderID:   ProviderID,
		Synced:       synced,
		Plain:        plain,
		Instrumental: r.Instrumental,
	}
}

func pickBest(records []lrcRecord, targetDuration int) *scraper.Lyrics {
	var best *scraper.Lyrics
	bestRank := -1
	bestDiff := math.MaxFloat64

	for _, rec := range records {
		lyr := rec.toLyrics()
		if lyr == nil {
			continue
		}
		diff := 0.0
		if targetDuration > 0 && rec.Duration > 0 {
			diff = math.Abs(rec.Duration - float64(targetDuration))
			if diff > 5 {
				continue
			}
		}
		// Rank: synced lyrics (3) > plain lyrics (2) > instrumental (1).
		rank := 1
		if lyr.Plain != "" {
			rank = 2
		}
		if lyr.Synced != "" {
			rank = 3
		}
		if rank > bestRank || (rank == bestRank && diff < bestDiff) {
			best = lyr
			bestRank = rank
			bestDiff = diff
		}
	}
	return best
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, params url.Values, dst any) error {
	p.mu.Lock()
	ua := p.userAgent
	base := p.baseURL
	client := p.client
	p.mu.Unlock()

	reqURL := base + endpoint
	if len(params) > 0 {
		reqURL += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Lrclib-Client", ua)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(dst)
	case http.StatusNotFound:
		return scraper.ErrNotFound
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		var retryAfter time.Duration
		if raw := resp.Header.Get("Retry-After"); raw != "" {
			if secs, convErr := strconv.Atoi(raw); convErr == nil && secs > 0 {
				retryAfter = time.Duration(secs) * time.Second
			}
		}
		return &scraper.RateLimitError{ProviderID: ProviderID, RetryAfter: retryAfter}
	default:
		return fmt.Errorf("lrclib: unexpected status %d", resp.StatusCode)
	}
}
