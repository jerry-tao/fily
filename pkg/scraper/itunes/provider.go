package itunes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	ProviderID       = "itunes"
	defaultBaseURL   = "https://itunes.apple.com"
	defaultUserAgent = "Fily/1.0 (https://github.com/jerry-tao/fily)"
	defaultInterval  = 3100 * time.Millisecond
	maxResponseBytes = 4 << 20
)

// Options customizes the iTunes Search provider.
type Options struct {
	BaseURL     string
	Country     string
	UserAgent   string
	HTTPClient  *http.Client
	MinInterval time.Duration
}

// Provider implements scraper.Searcher and scraper.MusicMetadataProvider backed by the iTunes Search API.
type Provider struct {
	mu          sync.Mutex
	baseURL     string
	country     string
	userAgent   string
	client      *http.Client
	minInterval time.Duration
	lastReq     time.Time
}

// New creates an iTunes Search provider (no API key required) with built-in throttling (~19 req/min).
func New(opts ...Options) *Provider {
	p := &Provider{
		baseURL:     defaultBaseURL,
		userAgent:   defaultUserAgent,
		client:      scraper.NewHTTPClient(15 * time.Second),
		minInterval: defaultInterval,
	}
	if len(opts) > 0 {
		o := opts[0]
		if o.BaseURL != "" {
			p.baseURL = strings.TrimRight(o.BaseURL, "/")
		}
		if o.Country != "" {
			p.country = strings.ToUpper(strings.TrimSpace(o.Country))
		}
		if o.UserAgent != "" {
			p.userAgent = o.UserAgent
		}
		if o.HTTPClient != nil {
			p.client = o.HTTPClient
		}
		if o.MinInterval >= 0 {
			p.minInterval = o.MinInterval
		}
	}
	return p
}

var (
	_ scraper.Provider              = (*Provider)(nil)
	_ scraper.Searcher              = (*Provider)(nil)
	_ scraper.MusicMetadataProvider = (*Provider)(nil)
)

func (p *Provider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		Website:      "https://www.apple.com/itunes/",
		ArtworkHosts: []string{"mzstatic.com"},
		ID:           ProviderID,
		Name:         "iTunes",
		Description:  "Apple iTunes 音乐搜索（免 Key，欧美与华语曲库覆盖全面，含高清封面）",
		Kinds:        []scraper.Kind{scraper.KindTrack, scraper.KindAlbum},
		Capabilities: []scraper.Capability{scraper.CapMetadata, scraper.CapArtwork},
		AuthRequired: false,
		ConfigFields: []scraper.ConfigField{
			{
				Key:         "country",
				Label:       "商店地区代码",
				Description: "可选，如 US、CN、JP、HK，留空使用默认区",
			},
		},
	}
}

func (p *Provider) Configure(cfg scraper.Config) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := cfg.String("country"); c != "" {
		p.country = strings.ToUpper(c)
	}
	return nil
}

func (p *Provider) Test(ctx context.Context) error {
	params := url.Values{}
	params.Set("term", "Adele")
	params.Set("entity", "album")
	params.Set("limit", "1")
	var out itunesResponse
	return p.getJSON(ctx, "/search", params, &out)
}

func (p *Provider) Search(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	switch query.Kind {
	case scraper.KindTrack:
		return p.searchTracks(ctx, query)
	case scraper.KindAlbum:
		return p.searchAlbums(ctx, query)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) FetchMusic(ctx context.Context, req scraper.LookupRequest) (*scraper.MusicMetadata, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = req.ExternalIDs.Get(ProviderID)
	}
	if id == "" {
		return nil, scraper.ErrNotFound
	}
	switch req.Kind {
	case scraper.KindTrack:
		return p.fetchTrack(ctx, id)
	case scraper.KindAlbum:
		return p.fetchAlbum(ctx, id)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) searchTracks(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	term := joinTerms(query.Title, query.Artist, query.Album)
	if term == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("term", term)
	params.Set("media", "music")
	params.Set("entity", "song")
	params.Set("limit", "10")

	var resp itunesResponse
	if err := p.getJSON(ctx, "/search", params, &resp); err != nil {
		return nil, err
	}
	out := make([]scraper.Candidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		if r.TrackID == 0 || r.TrackName == "" {
			continue
		}
		subtitle := joinSep(" · ", r.ArtistName, r.CollectionName)
		out = append(out, scraper.Candidate{
			ProviderID:  ProviderID,
			ID:          strconv.FormatInt(r.TrackID, 10),
			Kind:        scraper.KindTrack,
			Title:       r.TrackName,
			Subtitle:    subtitle,
			Year:        extractYear(r.ReleaseDate),
			PosterURL:   highResArtwork(r.ArtworkURL100, 250),
			ExternalIDs: scraper.ExternalIDs{ProviderID: strconv.FormatInt(r.TrackID, 10)},
		})
	}
	return out, nil
}

func (p *Provider) searchAlbums(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	album := strings.TrimSpace(query.Album)
	if album == "" {
		album = strings.TrimSpace(query.Title)
	}
	artist := strings.TrimSpace(query.AlbumArtist)
	if artist == "" {
		artist = strings.TrimSpace(query.Artist)
	}
	term := joinTerms(album, artist)
	if term == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("term", term)
	params.Set("media", "music")
	params.Set("entity", "album")
	params.Set("limit", "10")

	var resp itunesResponse
	if err := p.getJSON(ctx, "/search", params, &resp); err != nil {
		return nil, err
	}
	out := make([]scraper.Candidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		if r.CollectionID == 0 || r.CollectionName == "" {
			continue
		}
		var countStr string
		if r.TrackCount > 0 {
			countStr = fmt.Sprintf("%d 首", r.TrackCount)
		}
		out = append(out, scraper.Candidate{
			ProviderID:  ProviderID,
			ID:          strconv.FormatInt(r.CollectionID, 10),
			Kind:        scraper.KindAlbum,
			Title:       r.CollectionName,
			Subtitle:    joinSep(" · ", r.ArtistName, countStr),
			Year:        extractYear(r.ReleaseDate),
			PosterURL:   highResArtwork(r.ArtworkURL100, 250),
			ExternalIDs: scraper.ExternalIDs{ProviderID: strconv.FormatInt(r.CollectionID, 10)},
		})
	}
	return out, nil
}

func (p *Provider) fetchTrack(ctx context.Context, id string) (*scraper.MusicMetadata, error) {
	params := url.Values{}
	params.Set("id", id)
	params.Set("entity", "song")

	var resp itunesResponse
	if err := p.getJSON(ctx, "/lookup", params, &resp); err != nil {
		return nil, err
	}
	for _, r := range resp.Results {
		if r.WrapperType != "track" {
			continue
		}
		var genres []string
		if r.PrimaryGenreName != "" {
			genres = []string{r.PrimaryGenreName}
		}
		var artworks []scraper.Artwork
		if u := highResArtwork(r.ArtworkURL100, 600); u != "" {
			artworks = []scraper.Artwork{{ProviderID: ProviderID, Type: scraper.ArtworkCover, URL: u}}
		}
		return &scraper.MusicMetadata{
			ProviderID:  ProviderID,
			Kind:        scraper.KindTrack,
			Title:       r.TrackName,
			Artist:      r.ArtistName,
			Album:       r.CollectionName,
			AlbumArtist: firstNonEmpty(r.CollectionArtistName, r.ArtistName),
			Year:        extractYear(r.ReleaseDate),
			ReleaseDate: extractDate(r.ReleaseDate),
			Genres:      genres,
			DiscNumber:  r.DiscNumber,
			DiscTotal:   r.DiscCount,
			TrackNumber: r.TrackNumber,
			TrackTotal:  r.TrackCount,
			DurationSec: r.TrackTimeMillis / 1000,
			ExternalIDs: scraper.ExternalIDs{ProviderID: strconv.FormatInt(r.TrackID, 10)},
			Artworks:    artworks,
		}, nil
	}
	return nil, scraper.ErrNotFound
}

func (p *Provider) fetchAlbum(ctx context.Context, id string) (*scraper.MusicMetadata, error) {
	params := url.Values{}
	params.Set("id", id)
	params.Set("entity", "song")

	var resp itunesResponse
	if err := p.getJSON(ctx, "/lookup", params, &resp); err != nil {
		return nil, err
	}
	var col *itunesResult
	var tracks []scraper.TrackEntry
	for i := range resp.Results {
		r := &resp.Results[i]
		switch r.WrapperType {
		case "collection":
			col = r
		case "track":
			tracks = append(tracks, scraper.TrackEntry{
				Disc:        r.DiscNumber,
				Number:      r.TrackNumber,
				Title:       r.TrackName,
				Artist:      r.ArtistName,
				DurationSec: r.TrackTimeMillis / 1000,
				ExternalIDs: scraper.ExternalIDs{ProviderID: strconv.FormatInt(r.TrackID, 10)},
			})
		}
	}
	if col == nil {
		return nil, scraper.ErrNotFound
	}
	var genres []string
	if col.PrimaryGenreName != "" {
		genres = []string{col.PrimaryGenreName}
	}
	var artworks []scraper.Artwork
	if u := highResArtwork(col.ArtworkURL100, 600); u != "" {
		artworks = []scraper.Artwork{{ProviderID: ProviderID, Type: scraper.ArtworkCover, URL: u}}
	}
	return &scraper.MusicMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindAlbum,
		Title:       col.CollectionName,
		Album:       col.CollectionName,
		AlbumArtist: col.ArtistName,
		Artist:      col.ArtistName,
		Year:        extractYear(col.ReleaseDate),
		ReleaseDate: extractDate(col.ReleaseDate),
		Genres:      genres,
		TrackTotal:  col.TrackCount,
		Tracks:      tracks,
		ExternalIDs: scraper.ExternalIDs{ProviderID: strconv.FormatInt(col.CollectionID, 10)},
		Artworks:    artworks,
	}, nil
}

func (p *Provider) waitTurn(ctx context.Context) error {
	p.mu.Lock()
	interval := p.minInterval
	if interval <= 0 {
		p.mu.Unlock()
		return nil
	}
	now := time.Now()
	wait := interval - now.Sub(p.lastReq)
	if wait <= 0 {
		p.lastReq = now
		p.mu.Unlock()
		return nil
	}
	p.lastReq = now.Add(wait)
	p.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, params url.Values, dst any) error {
	if err := p.waitTurn(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	base := p.baseURL
	country := p.country
	ua := p.userAgent
	client := p.client
	p.mu.Unlock()

	if country != "" && params.Get("country") == "" {
		params.Set("country", country)
	}
	reqURL := base + endpoint
	if len(params) > 0 {
		reqURL += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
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
	case http.StatusTooManyRequests, http.StatusForbidden:
		return &scraper.RateLimitError{ProviderID: ProviderID}
	default:
		return fmt.Errorf("itunes: unexpected status %d", resp.StatusCode)
	}
}

type itunesResponse struct {
	ResultCount int            `json:"resultCount"`
	Results     []itunesResult `json:"results"`
}

type itunesResult struct {
	WrapperType          string `json:"wrapperType"`
	CollectionID         int64  `json:"collectionId"`
	TrackID              int64  `json:"trackId"`
	ArtistName           string `json:"artistName"`
	CollectionArtistName string `json:"collectionArtistName"`
	CollectionName       string `json:"collectionName"`
	TrackName            string `json:"trackName"`
	ArtworkURL100        string `json:"artworkUrl100"`
	ReleaseDate          string `json:"releaseDate"`
	PrimaryGenreName     string `json:"primaryGenreName"`
	DiscCount            int    `json:"discCount"`
	DiscNumber           int    `json:"discNumber"`
	TrackCount           int    `json:"trackCount"`
	TrackNumber          int    `json:"trackNumber"`
	TrackTimeMillis      int    `json:"trackTimeMillis"`
}

func joinTerms(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

func joinSep(sep string, parts ...string) string {
	var out []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, sep)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func extractYear(iso string) string {
	iso = strings.TrimSpace(iso)
	if len(iso) >= 4 {
		return iso[:4]
	}
	return iso
}

func extractDate(iso string) string {
	iso = strings.TrimSpace(iso)
	if len(iso) >= 10 {
		return iso[:10]
	}
	return iso
}

func highResArtwork(raw string, size int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return strings.Replace(raw, "100x100bb", fmt.Sprintf("%dx%dbb", size, size), 1)
}
