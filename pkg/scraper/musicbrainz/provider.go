package musicbrainz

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
	ProviderID       = "musicbrainz"
	defaultBaseURL   = "https://musicbrainz.org/ws/2"
	defaultUserAgent = "Fily/1.0 (https://github.com/jerry-tao/fily)"
	defaultInterval  = 1100 * time.Millisecond
	coverArtBaseURL  = "https://coverartarchive.org"
	maxResponseBytes = 4 << 20
)

// Options customizes the MusicBrainz provider (primarily for testing or proxies).
type Options struct {
	BaseURL     string
	UserAgent   string
	HTTPClient  *http.Client
	MinInterval time.Duration
}

// Provider implements scraper.Searcher and scraper.MusicMetadataProvider backed by MusicBrainz WS/2.
type Provider struct {
	mu          sync.Mutex
	baseURL     string
	userAgent   string
	client      *http.Client
	minInterval time.Duration
	lastReq     time.Time
}

// New creates a MusicBrainz provider with sensible defaults and built-in 1 req/s throttling.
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
		ID:           ProviderID,
		Name:         "MusicBrainz",
		Description:  "开源音乐元数据库（曲目、专辑、发行信息与 Cover Art Archive 封面）",
		Kinds:        []scraper.Kind{scraper.KindTrack, scraper.KindAlbum},
		Capabilities: []scraper.Capability{scraper.CapMetadata},
		AuthRequired: false,
		ConfigFields: []scraper.ConfigField{
			{
				Key:         "userAgent",
				Label:       "User-Agent",
				Description: "可选，自定义联系信息以满足 MusicBrainz 礼貌访问规范",
				Default:     defaultUserAgent,
			},
		},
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
	params.Set("query", "recording:test")
	params.Set("limit", "1")
	params.Set("fmt", "json")
	var out struct {
		Count int `json:"count"`
	}
	return p.getJSON(ctx, "/recording", params, &out)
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
	mbid := strings.TrimSpace(req.ID)
	if mbid == "" {
		mbid = req.ExternalIDs.Get(ProviderID)
	}
	if mbid == "" {
		return nil, scraper.ErrNotFound
	}
	switch req.Kind {
	case scraper.KindTrack:
		return p.fetchTrack(ctx, mbid, req.ExternalIDs.Get("musicbrainz_release"))
	case scraper.KindAlbum:
		return p.fetchAlbum(ctx, mbid)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) searchTracks(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	var parts []string
	if title := cleanTerm(query.Title); title != "" {
		parts = append(parts, fmt.Sprintf(`recording:"%s"`, escapeLucene(title)))
	}
	if artist := cleanTerm(query.Artist); artist != "" {
		parts = append(parts, fmt.Sprintf(`artist:"%s"`, escapeLucene(artist)))
	}
	if album := cleanTerm(query.Album); album != "" {
		parts = append(parts, fmt.Sprintf(`release:"%s"`, escapeLucene(album)))
	}
	if len(parts) == 0 {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("query", strings.Join(parts, " AND "))
	params.Set("limit", "10")
	params.Set("fmt", "json")

	var resp struct {
		Recordings []mbRecording `json:"recordings"`
	}
	if err := p.getJSON(ctx, "/recording", params, &resp); err != nil {
		return nil, err
	}
	candidates := make([]scraper.Candidate, 0, len(resp.Recordings))
	for _, r := range resp.Recordings {
		artist := formatArtistCredit(r.ArtistCredit)
		rel := pickRelease(r.Releases, "")
		extIDs := scraper.ExternalIDs{ProviderID: r.ID}
		var poster, year, subtitle string
		if artist != "" {
			subtitle = artist
		}
		if rel != nil {
			extIDs["musicbrainz_release"] = rel.ID
			poster = fmt.Sprintf("%s/release/%s/front-250", coverArtBaseURL, rel.ID)
			year = extractYear(rel.Date)
			if rel.Title != "" {
				if subtitle != "" {
					subtitle += " · " + rel.Title
				} else {
					subtitle = rel.Title
				}
			}
		}
		candidates = append(candidates, scraper.Candidate{
			ProviderID:  ProviderID,
			ID:          r.ID,
			Kind:        scraper.KindTrack,
			Title:       r.Title,
			Subtitle:    subtitle,
			Year:        year,
			PosterURL:   poster,
			ExternalIDs: extIDs,
			Score:       float64(r.Score) / 100.0,
		})
	}
	return candidates, nil
}

func (p *Provider) searchAlbums(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	var parts []string
	albumTitle := cleanTerm(query.Album)
	if albumTitle == "" {
		albumTitle = cleanTerm(query.Title)
	}
	if albumTitle != "" {
		parts = append(parts, fmt.Sprintf(`release:"%s"`, escapeLucene(albumTitle)))
	}
	artist := cleanTerm(query.AlbumArtist)
	if artist == "" {
		artist = cleanTerm(query.Artist)
	}
	if artist != "" {
		parts = append(parts, fmt.Sprintf(`artist:"%s"`, escapeLucene(artist)))
	}
	if len(parts) == 0 {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("query", strings.Join(parts, " AND "))
	params.Set("limit", "10")
	params.Set("fmt", "json")

	var resp struct {
		Releases []mbRelease `json:"releases"`
	}
	if err := p.getJSON(ctx, "/release", params, &resp); err != nil {
		return nil, err
	}
	candidates := make([]scraper.Candidate, 0, len(resp.Releases))
	for _, r := range resp.Releases {
		artistName := formatArtistCredit(r.ArtistCredit)
		subtitle := artistName
		if r.Country != "" {
			if subtitle != "" {
				subtitle += " · " + r.Country
			} else {
				subtitle = r.Country
			}
		}
		if r.TrackCount > 0 {
			tc := fmt.Sprintf("%d 首", r.TrackCount)
			if subtitle != "" {
				subtitle += " · " + tc
			} else {
				subtitle = tc
			}
		}
		candidates = append(candidates, scraper.Candidate{
			ProviderID:  ProviderID,
			ID:          r.ID,
			Kind:        scraper.KindAlbum,
			Title:       r.Title,
			Subtitle:    subtitle,
			Year:        extractYear(r.Date),
			PosterURL:   fmt.Sprintf("%s/release/%s/front-250", coverArtBaseURL, r.ID),
			ExternalIDs: scraper.ExternalIDs{ProviderID: r.ID},
			Score:       float64(r.Score) / 100.0,
		})
	}
	return candidates, nil
}

func (p *Provider) fetchTrack(ctx context.Context, mbid, preferredReleaseID string) (*scraper.MusicMetadata, error) {
	params := url.Values{}
	params.Set("inc", "artist-credits+releases+release-groups+tags")
	params.Set("fmt", "json")

	var rec mbRecording
	if err := p.getJSON(ctx, "/recording/"+url.PathEscape(mbid), params, &rec); err != nil {
		return nil, err
	}
	artist := formatArtistCredit(rec.ArtistCredit)
	rel := pickRelease(rec.Releases, preferredReleaseID)

	out := &scraper.MusicMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindTrack,
		Title:       rec.Title,
		Artist:      artist,
		DurationSec: rec.Length / 1000,
		Genres:      extractTags(rec.Tags),
		ExternalIDs: scraper.ExternalIDs{ProviderID: rec.ID},
	}
	if rel != nil {
		out.Album = rel.Title
		out.AlbumArtist = formatArtistCredit(rel.ArtistCredit)
		if out.AlbumArtist == "" {
			out.AlbumArtist = artist
		}
		out.ReleaseDate = rel.Date
		out.Year = extractYear(rel.Date)
		out.ExternalIDs["musicbrainz_release"] = rel.ID
		if len(rel.ArtistCredit) == 1 && rel.ArtistCredit[0].Artist.ID != "" {
			out.ExternalIDs["musicbrainz_artist"] = rel.ArtistCredit[0].Artist.ID
		} else if len(rec.ArtistCredit) == 1 && rec.ArtistCredit[0].Artist.ID != "" {
			out.ExternalIDs["musicbrainz_artist"] = rec.ArtistCredit[0].Artist.ID
		}
		out.Artworks = []scraper.Artwork{
			{
				ProviderID: ProviderID,
				Type:       scraper.ArtworkCover,
				URL:        fmt.Sprintf("%s/release/%s/front-500", coverArtBaseURL, rel.ID),
			},
		}
	} else if len(rec.ArtistCredit) == 1 && rec.ArtistCredit[0].Artist.ID != "" {
		out.ExternalIDs["musicbrainz_artist"] = rec.ArtistCredit[0].Artist.ID
	}
	return out, nil
}

func (p *Provider) fetchAlbum(ctx context.Context, mbid string) (*scraper.MusicMetadata, error) {
	params := url.Values{}
	params.Set("inc", "artist-credits+recordings+release-groups+tags")
	params.Set("fmt", "json")

	var rel mbRelease
	if err := p.getJSON(ctx, "/release/"+url.PathEscape(mbid), params, &rel); err != nil {
		return nil, err
	}
	albumArtist := formatArtistCredit(rel.ArtistCredit)
	genres := extractTags(rel.Tags)
	if len(genres) == 0 && rel.ReleaseGroup != nil {
		genres = extractTags(rel.ReleaseGroup.Tags)
	}
	var tracks []scraper.TrackEntry
	for _, medium := range rel.Media {
		disc := medium.Position
		if disc <= 0 {
			disc = 1
		}
		for _, tr := range medium.Tracks {
			num := tr.Position
			if num <= 0 {
				num, _ = strconv.Atoi(tr.Number)
			}
			trArtist := formatArtistCredit(tr.ArtistCredit)
			if trArtist == "" && tr.Recording != nil {
				trArtist = formatArtistCredit(tr.Recording.ArtistCredit)
			}
			if trArtist == "" {
				trArtist = albumArtist
			}
			trTitle := tr.Title
			if trTitle == "" && tr.Recording != nil {
				trTitle = tr.Recording.Title
			}
			length := tr.Length
			if length == 0 && tr.Recording != nil {
				length = tr.Recording.Length
			}
			extIDs := scraper.ExternalIDs{}
			if tr.Recording != nil && tr.Recording.ID != "" {
				extIDs[ProviderID] = tr.Recording.ID
			}
			tracks = append(tracks, scraper.TrackEntry{
				Disc:        disc,
				Number:      num,
				Title:       trTitle,
				Artist:      trArtist,
				DurationSec: length / 1000,
				ExternalIDs: extIDs,
			})
		}
	}
	extIDs := scraper.ExternalIDs{ProviderID: rel.ID}
	if len(rel.ArtistCredit) == 1 && rel.ArtistCredit[0].Artist.ID != "" {
		extIDs["musicbrainz_artist"] = rel.ArtistCredit[0].Artist.ID
	}
	out := &scraper.MusicMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindAlbum,
		Title:       rel.Title,
		Album:       rel.Title,
		AlbumArtist: albumArtist,
		Artist:      albumArtist,
		ReleaseDate: rel.Date,
		Year:        extractYear(rel.Date),
		Genres:      genres,
		DiscTotal:   len(rel.Media),
		TrackTotal:  len(tracks),
		Tracks:      tracks,
		ExternalIDs: extIDs,
		Artworks: []scraper.Artwork{
			{
				ProviderID: ProviderID,
				Type:       scraper.ArtworkCover,
				URL:        fmt.Sprintf("%s/release/%s/front-500", coverArtBaseURL, rel.ID),
			},
		},
	}
	return out, nil
}

type mbArtistAlias struct {
	Name    string `json:"name"`
	Locale  string `json:"locale"`
	Primary bool   `json:"primary"`
}

type mbArtistDetail struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Score   int             `json:"score"`
	Aliases []mbArtistAlias `json:"aliases"`
}

// LookupArtist fetches a MusicBrainz artist and its multi-language aliases by MBID.
func (p *Provider) LookupArtist(ctx context.Context, id string) (*scraper.ArtistInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("inc", "aliases")
	params.Set("fmt", "json")
	var art mbArtistDetail
	if err := p.getJSON(ctx, "/artist/"+url.PathEscape(id), params, &art); err != nil {
		return nil, err
	}
	info := &scraper.ArtistInfo{
		ID:      art.ID,
		Name:    strings.TrimSpace(art.Name),
		Aliases: make([]scraper.ArtistAlias, 0, len(art.Aliases)),
	}
	for _, a := range art.Aliases {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		info.Aliases = append(info.Aliases, scraper.ArtistAlias{
			Name:    name,
			Locale:  strings.TrimSpace(a.Locale),
			Primary: a.Primary,
		})
	}
	return info, nil
}

// SearchArtist finds a high-confidence MusicBrainz artist by name and returns its full alias list.
func (p *Provider) SearchArtist(ctx context.Context, name string) (*scraper.ArtistInfo, error) {
	name = cleanTerm(name)
	if name == "" {
		return nil, scraper.ErrNotFound
	}
	artists, err := p.searchArtists(ctx, fmt.Sprintf(`artist:"%s"`, escapeLucene(name)), "5")
	if err != nil {
		return nil, err
	}
	best := -1
	bestScore := -1
	for i, a := range artists {
		if a.Score < 90 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(a.Name), name) {
			best = i
			break
		}
		if a.Score > bestScore {
			best = i
			bestScore = a.Score
		}
	}
	if best < 0 {
		return nil, scraper.ErrNotFound
	}
	return p.LookupArtist(ctx, artists[best].ID)
}

func (p *Provider) searchArtists(ctx context.Context, query, limit string) ([]mbArtistDetail, error) {
	params := url.Values{"query": {query}, "limit": {limit}, "fmt": {"json"}}
	var resp struct {
		Artists []mbArtistDetail `json:"artists"`
	}
	err := p.getJSON(ctx, "/artist", params, &resp)
	return resp.Artists, err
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
	// Reserve the next slot while holding the lock so concurrent callers serialize cleanly.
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
	p.mu.Unlock()
	return p.getJSONAt(ctx, base+endpoint, params, dst)
}

func (p *Provider) getJSONAt(ctx context.Context, endpoint string, params url.Values, dst any) error {
	p.mu.Lock()
	ua := p.userAgent
	client := p.client
	p.mu.Unlock()

	reqURL := endpoint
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
	case http.StatusUnauthorized, http.StatusForbidden:
		return scraper.ErrUnauthorized
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		var retryAfter time.Duration
		if raw := resp.Header.Get("Retry-After"); raw != "" {
			if secs, convErr := strconv.Atoi(raw); convErr == nil && secs > 0 {
				retryAfter = time.Duration(secs) * time.Second
			}
		}
		return &scraper.RateLimitError{ProviderID: ProviderID, RetryAfter: retryAfter}
	default:
		return fmt.Errorf("musicbrainz: unexpected status %d", resp.StatusCode)
	}
}

type mbArtistCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
}

type mbTag struct {
	Count int    `json:"count"`
	Name  string `json:"name"`
}

type mbRecording struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Score        int              `json:"score"`
	Length       int              `json:"length"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	Releases     []mbRelease      `json:"releases"`
	Tags         []mbTag          `json:"tags"`
}

type mbTrack struct {
	Position     int              `json:"position"`
	Number       string           `json:"number"`
	Title        string           `json:"title"`
	Length       int              `json:"length"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	Recording    *mbRecording     `json:"recording"`
}

type mbMedium struct {
	Position int       `json:"position"`
	Tracks   []mbTrack `json:"tracks"`
}

type mbRelease struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Score        int              `json:"score"`
	Status       string           `json:"status"`
	Date         string           `json:"date"`
	Country      string           `json:"country"`
	TrackCount   int              `json:"track-count"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	Media        []mbMedium       `json:"media"`
	Tags         []mbTag          `json:"tags"`
	ReleaseGroup *struct {
		Tags []mbTag `json:"tags"`
	} `json:"release-group"`
}

func formatArtistCredit(credits []mbArtistCredit) string {
	var b strings.Builder
	for _, c := range credits {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = strings.TrimSpace(c.Artist.Name)
		}
		if name == "" {
			continue
		}
		b.WriteString(name)
		b.WriteString(c.JoinPhrase)
	}
	return strings.TrimSpace(b.String())
}

func pickRelease(releases []mbRelease, preferredID string) *mbRelease {
	if len(releases) == 0 {
		return nil
	}
	if preferredID != "" {
		for i := range releases {
			if releases[i].ID == preferredID {
				return &releases[i]
			}
		}
	}
	for i := range releases {
		if strings.EqualFold(releases[i].Status, "Official") {
			return &releases[i]
		}
	}
	return &releases[0]
}

func extractYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		return date[:4]
	}
	return date
}

func extractTags(tags []mbTag) []string {
	var out []string
	for _, t := range tags {
		name := strings.TrimSpace(t.Name)
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func cleanTerm(s string) string {
	return strings.TrimSpace(s)
}

var luceneReplacer = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
)

func escapeLucene(s string) string {
	return luceneReplacer.Replace(s)
}
