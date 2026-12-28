package tvmaze

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	ProviderID       = "tvmaze"
	defaultBaseURL   = "https://api.tvmaze.com"
	defaultUserAgent = "Fily/1.0 (https://github.com/jerry-tao/fily)"
	maxResponseBytes = 4 << 20
	maxActors        = 20
)

var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

// Options customizes the TVMaze provider.
type Options struct {
	BaseURL    string
	UserAgent  string
	HTTPClient *http.Client
}

// Provider implements scraper.Searcher and scraper.VideoMetadataProvider backed by the free TVMaze API.
type Provider struct {
	baseURL   string
	userAgent string
	client    *http.Client
}

// New creates a TVMaze provider (no API key required).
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
	_ scraper.Provider              = (*Provider)(nil)
	_ scraper.Searcher              = (*Provider)(nil)
	_ scraper.VideoMetadataProvider = (*Provider)(nil)
)

func (p *Provider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		Website:      "https://www.tvmaze.com/",
		ArtworkHosts: []string{"static.tvmaze.com"},
		ID:           ProviderID,
		Name:         "TVMaze",
		Description:  "TVMaze 剧集数据库（免 Key，欧美剧集、季与分集信息完整）",
		Kinds:        []scraper.Kind{scraper.KindShow, scraper.KindSeason, scraper.KindEpisode},
		Capabilities: []scraper.Capability{scraper.CapMetadata, scraper.CapArtwork},
		AuthRequired: false,
	}
}

func (p *Provider) Configure(cfg scraper.Config) error {
	return nil
}

func (p *Provider) Test(ctx context.Context) error {
	params := url.Values{}
	params.Set("q", "lost")
	var out []tvmazeSearchHit
	return p.getJSON(ctx, "/search/shows", params, &out)
}

func (p *Provider) Search(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	if query.Kind != scraper.KindShow {
		return nil, scraper.ErrUnsupported
	}
	title := strings.TrimSpace(query.Title)
	if title == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("q", title)
	var hits []tvmazeSearchHit
	if err := p.getJSON(ctx, "/search/shows", params, &hits); err != nil {
		return nil, err
	}
	out := make([]scraper.Candidate, 0, len(hits))
	for _, h := range hits {
		if h.Show.ID == 0 || h.Show.Name == "" {
			continue
		}
		idStr := strconv.Itoa(h.Show.ID)
		ids := buildExternalIDs(idStr, h.Show.Externals)
		out = append(out, scraper.Candidate{
			ProviderID:  ProviderID,
			ID:          idStr,
			Kind:        scraper.KindShow,
			Title:       h.Show.Name,
			Year:        extractYear(h.Show.Premiered),
			Overview:    stripHTML(h.Show.Summary),
			PosterURL:   firstNonEmpty(h.Show.Image.Medium, h.Show.Image.Original),
			ExternalIDs: ids,
			Score:       h.Score,
		})
	}
	return out, nil
}

func (p *Provider) FetchVideo(ctx context.Context, req scraper.LookupRequest) (*scraper.VideoMetadata, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = req.ExternalIDs.Get(ProviderID)
	}
	if id == "" {
		return nil, scraper.ErrNotFound
	}
	switch req.Kind {
	case scraper.KindShow:
		return p.fetchShow(ctx, id)
	case scraper.KindSeason:
		if req.Season == nil {
			return nil, fmt.Errorf("tvmaze: season number is required")
		}
		return p.fetchSeason(ctx, id, *req.Season)
	case scraper.KindEpisode:
		if req.Season == nil || req.Episode == nil {
			return nil, fmt.Errorf("tvmaze: season and episode numbers are required")
		}
		return p.fetchEpisode(ctx, id, *req.Season, *req.Episode)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) fetchShow(ctx context.Context, id string) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("embed", "cast")
	var show tvmazeShow
	if err := p.getJSON(ctx, "/shows/"+url.PathEscape(id), params, &show); err != nil {
		return nil, err
	}
	idStr := strconv.Itoa(show.ID)
	var actors []scraper.Actor
	for i, c := range show.Embedded.Cast {
		if i >= maxActors {
			break
		}
		name := strings.TrimSpace(c.Person.Name)
		if name == "" {
			continue
		}
		actors = append(actors, scraper.Actor{
			Name:     name,
			Role:     strings.TrimSpace(c.Character.Name),
			ThumbURL: firstNonEmpty(c.Person.Image.Medium, c.Person.Image.Original),
		})
	}
	var artworks []scraper.Artwork
	if img := firstNonEmpty(show.Image.Original, show.Image.Medium); img != "" {
		artworks = append(artworks, scraper.Artwork{
			ProviderID: ProviderID,
			Type:       scraper.ArtworkPoster,
			URL:        img,
		})
	}
	return &scraper.VideoMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindShow,
		Title:       strings.TrimSpace(show.Name),
		Year:        extractYear(show.Premiered),
		Plot:        stripHTML(show.Summary),
		Rating:      formatRating(show.Rating.Average),
		Aired:       strings.TrimSpace(show.Premiered),
		Genres:      show.Genres,
		Actors:      actors,
		ExternalIDs: buildExternalIDs(idStr, show.Externals),
		Artworks:    artworks,
	}, nil
}

func (p *Provider) fetchSeason(ctx context.Context, id string, season int) (*scraper.VideoMetadata, error) {
	var seasons []tvmazeSeason
	if err := p.getJSON(ctx, "/shows/"+url.PathEscape(id)+"/seasons", nil, &seasons); err != nil {
		return nil, err
	}
	for _, s := range seasons {
		if s.Number != season {
			continue
		}
		sn := season
		var artworks []scraper.Artwork
		if img := firstNonEmpty(s.Image.Original, s.Image.Medium); img != "" {
			artworks = append(artworks, scraper.Artwork{
				ProviderID: ProviderID,
				Type:       scraper.ArtworkPoster,
				URL:        img,
			})
		}
		return &scraper.VideoMetadata{
			ProviderID:  ProviderID,
			Kind:        scraper.KindSeason,
			Title:       strings.TrimSpace(s.Name),
			Year:        extractYear(s.PremiereDate),
			Plot:        stripHTML(s.Summary),
			Aired:       strings.TrimSpace(s.PremiereDate),
			Season:      &sn,
			ExternalIDs: scraper.ExternalIDs{ProviderID: id},
			Artworks:    artworks,
		}, nil
	}
	return nil, scraper.ErrNotFound
}

func (p *Provider) fetchEpisode(ctx context.Context, id string, season, episode int) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("season", strconv.Itoa(season))
	params.Set("number", strconv.Itoa(episode))
	var ep tvmazeEpisode
	if err := p.getJSON(ctx, "/shows/"+url.PathEscape(id)+"/episodebynumber", params, &ep); err != nil {
		return nil, err
	}
	sn, en := season, episode
	var artworks []scraper.Artwork
	if img := firstNonEmpty(ep.Image.Original, ep.Image.Medium); img != "" {
		artworks = append(artworks, scraper.Artwork{
			ProviderID: ProviderID,
			Type:       scraper.ArtworkThumb,
			URL:        img,
		})
	}
	return &scraper.VideoMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindEpisode,
		Title:       strings.TrimSpace(ep.Name),
		Year:        extractYear(ep.Airdate),
		Plot:        stripHTML(ep.Summary),
		Rating:      formatRating(ep.Rating.Average),
		Aired:       strings.TrimSpace(ep.Airdate),
		Season:      &sn,
		Episode:     &en,
		ExternalIDs: scraper.ExternalIDs{ProviderID: id},
		Artworks:    artworks,
	}, nil
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, params url.Values, dst any) error {
	u := p.baseURL + endpoint
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return json.Unmarshal(body, dst)
	case http.StatusNotFound:
		return scraper.ErrNotFound
	case http.StatusTooManyRequests:
		return &scraper.RateLimitError{ProviderID: ProviderID}
	default:
		return fmt.Errorf("tvmaze: unexpected status %d", resp.StatusCode)
	}
}

func stripHTML(raw string) string {
	s := htmlTagPattern.ReplaceAllString(raw, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

func extractYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		return date[:4]
	}
	return ""
}

func formatRating(v *float64) string {
	if v == nil || *v <= 0 {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 1, 64)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func buildExternalIDs(idStr string, ext tvmazeExternals) scraper.ExternalIDs {
	ids := scraper.ExternalIDs{ProviderID: idStr}
	if strings.TrimSpace(ext.IMDB) != "" {
		ids["imdb"] = strings.TrimSpace(ext.IMDB)
	}
	if ext.TheTVDB > 0 {
		ids["tvdb"] = strconv.Itoa(ext.TheTVDB)
	}
	return ids
}

type tvmazeImage struct {
	Medium   string `json:"medium"`
	Original string `json:"original"`
}

type tvmazeExternals struct {
	TheTVDB int    `json:"thetvdb"`
	IMDB    string `json:"imdb"`
}

type tvmazeRating struct {
	Average *float64 `json:"average"`
}

type tvmazeShow struct {
	ID        int             `json:"id"`
	Name      string          `json:"name"`
	Premiered string          `json:"premiered"`
	Summary   string          `json:"summary"`
	Genres    []string        `json:"genres"`
	Rating    tvmazeRating    `json:"rating"`
	Image     tvmazeImage     `json:"image"`
	Externals tvmazeExternals `json:"externals"`
	Embedded  struct {
		Cast []struct {
			Person struct {
				Name  string      `json:"name"`
				Image tvmazeImage `json:"image"`
			} `json:"person"`
			Character struct {
				Name string `json:"name"`
			} `json:"character"`
		} `json:"cast"`
	} `json:"_embedded"`
}

type tvmazeSearchHit struct {
	Score float64    `json:"score"`
	Show  tvmazeShow `json:"show"`
}

type tvmazeSeason struct {
	Number       int         `json:"number"`
	Name         string      `json:"name"`
	PremiereDate string      `json:"premiereDate"`
	Summary      string      `json:"summary"`
	Image        tvmazeImage `json:"image"`
}

type tvmazeEpisode struct {
	Name    string       `json:"name"`
	Airdate string       `json:"airdate"`
	Summary string       `json:"summary"`
	Rating  tvmazeRating `json:"rating"`
	Image   tvmazeImage  `json:"image"`
}
