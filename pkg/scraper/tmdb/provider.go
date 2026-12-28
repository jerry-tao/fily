package tmdb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	ProviderID       = "tmdb"
	defaultBaseURL   = "https://api.themoviedb.org/3"
	defaultImageBase = "https://image.tmdb.org/t/p"
	defaultLanguage  = "zh-CN"
	defaultUserAgent = "Fily/1.0 (https://github.com/jerry-tao/fily)"
	maxResponseBytes = 8 << 20
	maxActors        = 20

	KeySourceNone    = "none"
	KeySourceBuiltin = "builtin"
	KeySourceCustom  = "custom"

	builtinKeyMask = "fily-tmdb-builtin-v1"
)

// Build-time injected default TMDB credentials (kept empty in source).
// Release builds inject builtinAPIKeyEncoded via -ldflags -X; local builds may
// also inject builtinAPIKey directly or pass FILY_TMDB_API_KEY in the environment.
var (
	builtinAPIKey        = ""
	builtinAPIKeyEncoded = ""
)

func decodeBuiltinAPIKey(encoded string) string {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return ""
	}
	mask := []byte(builtinKeyMask)
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = b ^ mask[i%len(mask)]
	}
	return strings.TrimSpace(string(out))
}

func resolveBuiltinAPIKey() string {
	if k := strings.TrimSpace(builtinAPIKey); k != "" {
		return k
	}
	if k := decodeBuiltinAPIKey(builtinAPIKeyEncoded); k != "" {
		return k
	}
	return strings.TrimSpace(os.Getenv("FILY_TMDB_API_KEY"))
}

// Options customizes the TMDB provider.
type Options struct {
	BaseURL    string
	ImageBase  string
	APIKey     string
	Language   string
	UserAgent  string
	HTTPClient *http.Client
}

// Provider implements scraper.Searcher, scraper.VideoMetadataProvider, and scraper.ArtworkProvider
// backed by The Movie Database (TMDB) v3 API.
type Provider struct {
	mu        sync.RWMutex
	baseURL   string
	imageBase string
	apiKey    string
	language  string
	userAgent string
	client    *http.Client
}

// New creates a TMDB provider. Call Configure with an api_key (v3 key or v4 Read Access Token) before use.
func New(opts ...Options) *Provider {
	p := &Provider{
		baseURL:   defaultBaseURL,
		imageBase: defaultImageBase,
		language:  defaultLanguage,
		userAgent: defaultUserAgent,
		client:    scraper.NewHTTPClient(15 * time.Second),
	}
	if len(opts) > 0 {
		o := opts[0]
		if o.BaseURL != "" {
			p.baseURL = strings.TrimRight(o.BaseURL, "/")
		}
		if o.ImageBase != "" {
			p.imageBase = strings.TrimRight(o.ImageBase, "/")
		}
		if o.APIKey != "" {
			p.apiKey = strings.TrimSpace(o.APIKey)
		}
		if o.Language != "" {
			p.language = strings.TrimSpace(o.Language)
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
	_ scraper.ArtworkProvider       = (*Provider)(nil)
)

func (p *Provider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		Website:      "https://www.themoviedb.org/",
		ArtworkHosts: []string{"image.tmdb.org"},
		ID:           ProviderID,
		Name:         "TMDB",
		Description:  "The Movie Database（支持电影、剧集、季与分集元数据及海报/背景图，支持中文，需配置免费 API Key）",
		Kinds:        []scraper.Kind{scraper.KindMovie, scraper.KindShow, scraper.KindSeason, scraper.KindEpisode},
		Capabilities: []scraper.Capability{scraper.CapMetadata, scraper.CapArtwork},
		AuthRequired: true,
		ConfigFields: []scraper.ConfigField{
			{
				Key:         "api_key",
				Label:       "TMDB API Key / Read Access Token",
				Description: "支持 v3 API Key 或 v4 Read Access Token，可在 themoviedb.org 免费申请",
				Secret:      true,
				Required:    true,
			},
			{
				Key:         "language",
				Label:       "默认刮削语言",
				Description: "例如 zh-CN、zh-TW、en-US、ja-JP",
				Default:     defaultLanguage,
			},
		},
	}
}

func (p *Provider) Configure(cfg scraper.Config) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if cfg != nil {
		if _, ok := cfg["api_key"]; ok {
			p.apiKey = cfg.String("api_key")
		}
		if lang := cfg.String("language"); lang != "" {
			p.language = lang
		}
	}
	return nil
}

// Configured reports whether a TMDB API key or token is currently available
// (either custom-configured or built-in).
func (p *Provider) Configured() bool {
	return p.effectiveAPIKey() != ""
}

// HasBuiltinKey reports whether this binary or environment provides a built-in TMDB key.
func (p *Provider) HasBuiltinKey() bool {
	return resolveBuiltinAPIKey() != ""
}

// KeySource reports where the active TMDB API key comes from ("custom", "builtin", or "none").
func (p *Provider) KeySource() string {
	p.mu.RLock()
	custom := strings.TrimSpace(p.apiKey)
	p.mu.RUnlock()
	if custom != "" {
		return KeySourceCustom
	}
	if resolveBuiltinAPIKey() != "" {
		return KeySourceBuiltin
	}
	return KeySourceNone
}

func (p *Provider) effectiveAPIKey() string {
	p.mu.RLock()
	custom := strings.TrimSpace(p.apiKey)
	p.mu.RUnlock()
	if custom != "" {
		return custom
	}
	return resolveBuiltinAPIKey()
}

func (p *Provider) Test(ctx context.Context) error {
	var resp struct {
		Images struct {
			SecureBaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	return p.getJSON(ctx, "/configuration", nil, &resp)
}

func (p *Provider) Search(ctx context.Context, query scraper.SearchQuery) ([]scraper.Candidate, error) {
	lang := p.resolveLanguage(query.Language)
	switch query.Kind {
	case scraper.KindMovie:
		return p.searchMovies(ctx, query, lang)
	case scraper.KindShow:
		return p.searchShows(ctx, query, lang)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) FetchVideo(ctx context.Context, req scraper.LookupRequest) (*scraper.VideoMetadata, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = req.ExternalIDs.Get(ProviderID)
	}
	if id == "" {
		return nil, scraper.ErrNotFound
	}
	lang := p.resolveLanguage(req.Language)
	switch req.Kind {
	case scraper.KindMovie:
		return p.fetchMovie(ctx, id, lang)
	case scraper.KindShow:
		return p.fetchShow(ctx, id, lang)
	case scraper.KindSeason:
		if req.Season == nil {
			return nil, fmt.Errorf("tmdb: season number is required")
		}
		return p.fetchSeason(ctx, id, *req.Season, lang)
	case scraper.KindEpisode:
		if req.Season == nil || req.Episode == nil {
			return nil, fmt.Errorf("tmdb: season and episode numbers are required")
		}
		return p.fetchEpisode(ctx, id, *req.Season, *req.Episode, lang)
	default:
		return nil, scraper.ErrUnsupported
	}
}

func (p *Provider) FetchArtwork(ctx context.Context, req scraper.LookupRequest) ([]scraper.Artwork, error) {
	meta, err := p.FetchVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	return meta.Artworks, nil
}

func (p *Provider) resolveLanguage(override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return s
	}
	p.mu.RLock()
	lang := p.language
	p.mu.RUnlock()
	if lang == "" {
		return defaultLanguage
	}
	return lang
}

func (p *Provider) searchMovies(ctx context.Context, query scraper.SearchQuery, lang string) ([]scraper.Candidate, error) {
	if strings.TrimSpace(query.Title) == "" {
		if tmdbID := query.ExternalIDs.Get(ProviderID); tmdbID != "" {
			meta, err := p.fetchMovie(ctx, tmdbID, lang)
			if err != nil {
				return nil, err
			}
			return []scraper.Candidate{videoMetaToCandidate(meta, tmdbID)}, nil
		}
		if imdbID := query.ExternalIDs.Get("imdb"); imdbID != "" {
			return p.findByExternalID(ctx, imdbID, "imdb_id", scraper.KindMovie, lang)
		}
	}
	title := strings.TrimSpace(query.Title)
	if title == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("query", title)
	params.Set("language", lang)
	params.Set("include_adult", "false")
	if query.Year > 0 {
		params.Set("year", strconv.Itoa(query.Year))
	}
	var resp tmdbMovieSearchResponse
	if err := p.getJSON(ctx, "/search/movie", params, &resp); err != nil {
		return nil, err
	}
	out := make([]scraper.Candidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		if r.ID == 0 {
			continue
		}
		idStr := strconv.Itoa(r.ID)
		out = append(out, scraper.Candidate{
			ProviderID:    ProviderID,
			ID:            idStr,
			Kind:          scraper.KindMovie,
			Title:         firstNonEmpty(r.Title, r.OriginalTitle),
			OriginalTitle: r.OriginalTitle,
			Year:          extractYear(r.ReleaseDate),
			Overview:      strings.TrimSpace(r.Overview),
			PosterURL:     p.imageURL("w342", r.PosterPath),
			ExternalIDs:   scraper.ExternalIDs{ProviderID: idStr},
			Score:         r.VoteAverage,
		})
	}
	return out, nil
}

func (p *Provider) searchShows(ctx context.Context, query scraper.SearchQuery, lang string) ([]scraper.Candidate, error) {
	if strings.TrimSpace(query.Title) == "" {
		if tmdbID := query.ExternalIDs.Get(ProviderID); tmdbID != "" {
			meta, err := p.fetchShow(ctx, tmdbID, lang)
			if err != nil {
				return nil, err
			}
			return []scraper.Candidate{videoMetaToCandidate(meta, tmdbID)}, nil
		}
		if imdbID := query.ExternalIDs.Get("imdb"); imdbID != "" {
			return p.findByExternalID(ctx, imdbID, "imdb_id", scraper.KindShow, lang)
		}
		if tvdbID := query.ExternalIDs.Get("tvdb"); tvdbID != "" {
			return p.findByExternalID(ctx, tvdbID, "tvdb_id", scraper.KindShow, lang)
		}
	}
	title := strings.TrimSpace(query.Title)
	if title == "" {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{}
	params.Set("query", title)
	params.Set("language", lang)
	params.Set("include_adult", "false")
	if query.Year > 0 {
		params.Set("first_air_date_year", strconv.Itoa(query.Year))
	}
	var resp tmdbShowSearchResponse
	if err := p.getJSON(ctx, "/search/tv", params, &resp); err != nil {
		return nil, err
	}
	out := make([]scraper.Candidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		if r.ID == 0 {
			continue
		}
		idStr := strconv.Itoa(r.ID)
		out = append(out, scraper.Candidate{
			ProviderID:    ProviderID,
			ID:            idStr,
			Kind:          scraper.KindShow,
			Title:         firstNonEmpty(r.Name, r.OriginalName),
			OriginalTitle: r.OriginalName,
			Year:          extractYear(r.FirstAirDate),
			Overview:      strings.TrimSpace(r.Overview),
			PosterURL:     p.imageURL("w342", r.PosterPath),
			ExternalIDs:   scraper.ExternalIDs{ProviderID: idStr},
			Score:         r.VoteAverage,
		})
	}
	return out, nil
}

func (p *Provider) findByExternalID(ctx context.Context, externalID, source string, kind scraper.Kind, lang string) ([]scraper.Candidate, error) {
	params := url.Values{}
	params.Set("external_source", source)
	params.Set("language", lang)
	var resp struct {
		MovieResults []tmdbMovieSearchResult `json:"movie_results"`
		TVResults    []tmdbShowSearchResult  `json:"tv_results"`
	}
	if err := p.getJSON(ctx, "/find/"+url.PathEscape(externalID), params, &resp); err != nil {
		return nil, err
	}
	var out []scraper.Candidate
	switch kind {
	case scraper.KindMovie:
		for _, r := range resp.MovieResults {
			if r.ID == 0 {
				continue
			}
			idStr := strconv.Itoa(r.ID)
			out = append(out, scraper.Candidate{
				ProviderID:    ProviderID,
				ID:            idStr,
				Kind:          scraper.KindMovie,
				Title:         firstNonEmpty(r.Title, r.OriginalTitle),
				OriginalTitle: r.OriginalTitle,
				Year:          extractYear(r.ReleaseDate),
				Overview:      strings.TrimSpace(r.Overview),
				PosterURL:     p.imageURL("w342", r.PosterPath),
				ExternalIDs:   scraper.ExternalIDs{ProviderID: idStr},
				Score:         r.VoteAverage,
			})
		}
	case scraper.KindShow:
		for _, r := range resp.TVResults {
			if r.ID == 0 {
				continue
			}
			idStr := strconv.Itoa(r.ID)
			out = append(out, scraper.Candidate{
				ProviderID:    ProviderID,
				ID:            idStr,
				Kind:          scraper.KindShow,
				Title:         firstNonEmpty(r.Name, r.OriginalName),
				OriginalTitle: r.OriginalName,
				Year:          extractYear(r.FirstAirDate),
				Overview:      strings.TrimSpace(r.Overview),
				PosterURL:     p.imageURL("w342", r.PosterPath),
				ExternalIDs:   scraper.ExternalIDs{ProviderID: idStr},
				Score:         r.VoteAverage,
			})
		}
	}
	if len(out) == 0 {
		return nil, scraper.ErrNotFound
	}
	return out, nil
}

func (p *Provider) fetchMovie(ctx context.Context, id, lang string) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("language", lang)
	params.Set("append_to_response", "credits,external_ids")
	var m tmdbMovieDetail
	if err := p.getJSON(ctx, "/movie/"+url.PathEscape(id), params, &m); err != nil {
		return nil, err
	}
	idStr := strconv.Itoa(m.ID)
	ids := scraper.ExternalIDs{ProviderID: idStr}
	if imdb := firstNonEmpty(m.ExternalIDs.IMDBID, m.IMDBID); imdb != "" {
		ids["imdb"] = imdb
	}
	genres := make([]string, 0, len(m.Genres))
	for _, g := range m.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			genres = append(genres, name)
		}
	}
	directors := extractDirectors(m.Credits.Crew)
	actors := p.extractActors(m.Credits.Cast)
	artworks := p.buildArtworks(m.PosterPath, m.BackdropPath, "")

	return &scraper.VideoMetadata{
		ProviderID:    ProviderID,
		Kind:          scraper.KindMovie,
		Title:         firstNonEmpty(m.Title, m.OriginalTitle),
		OriginalTitle: strings.TrimSpace(m.OriginalTitle),
		Year:          extractYear(m.ReleaseDate),
		Plot:          strings.TrimSpace(m.Overview),
		Rating:        formatRating(m.VoteAverage),
		Aired:         strings.TrimSpace(m.ReleaseDate),
		Genres:        genres,
		Directors:     directors,
		Actors:        actors,
		ExternalIDs:   ids,
		Artworks:      artworks,
	}, nil
}

func (p *Provider) fetchShow(ctx context.Context, id, lang string) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("language", lang)
	params.Set("append_to_response", "credits,external_ids")
	var s tmdbShowDetail
	if err := p.getJSON(ctx, "/tv/"+url.PathEscape(id), params, &s); err != nil {
		return nil, err
	}
	idStr := strconv.Itoa(s.ID)
	ids := scraper.ExternalIDs{ProviderID: idStr}
	if s.ExternalIDs.IMDBID != "" {
		ids["imdb"] = s.ExternalIDs.IMDBID
	}
	if s.ExternalIDs.TVDBID > 0 {
		ids["tvdb"] = strconv.Itoa(s.ExternalIDs.TVDBID)
	}
	genres := make([]string, 0, len(s.Genres))
	for _, g := range s.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			genres = append(genres, name)
		}
	}
	directors := make([]string, 0, len(s.CreatedBy))
	for _, c := range s.CreatedBy {
		if name := strings.TrimSpace(c.Name); name != "" {
			directors = append(directors, name)
		}
	}
	if len(directors) == 0 {
		directors = extractDirectors(s.Credits.Crew)
	}
	actors := p.extractActors(s.Credits.Cast)
	artworks := p.buildArtworks(s.PosterPath, s.BackdropPath, "")

	return &scraper.VideoMetadata{
		ProviderID:    ProviderID,
		Kind:          scraper.KindShow,
		Title:         firstNonEmpty(s.Name, s.OriginalName),
		OriginalTitle: strings.TrimSpace(s.OriginalName),
		Year:          extractYear(s.FirstAirDate),
		Plot:          strings.TrimSpace(s.Overview),
		Rating:        formatRating(s.VoteAverage),
		Aired:         strings.TrimSpace(s.FirstAirDate),
		Genres:        genres,
		Directors:     directors,
		Actors:        actors,
		ExternalIDs:   ids,
		Artworks:      artworks,
	}, nil
}

func (p *Provider) fetchSeason(ctx context.Context, id string, season int, lang string) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("language", lang)
	var s tmdbSeasonDetail
	endpoint := fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(id), season)
	if err := p.getJSON(ctx, endpoint, params, &s); err != nil {
		return nil, err
	}
	sn := season
	artworks := p.buildArtworks(s.PosterPath, "", "")
	return &scraper.VideoMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindSeason,
		Title:       strings.TrimSpace(s.Name),
		Year:        extractYear(s.AirDate),
		Plot:        strings.TrimSpace(s.Overview),
		Aired:       strings.TrimSpace(s.AirDate),
		Season:      &sn,
		ExternalIDs: scraper.ExternalIDs{ProviderID: id},
		Artworks:    artworks,
	}, nil
}

func (p *Provider) fetchEpisode(ctx context.Context, id string, season, episode int, lang string) (*scraper.VideoMetadata, error) {
	params := url.Values{}
	params.Set("language", lang)
	var ep tmdbEpisodeDetail
	endpoint := fmt.Sprintf("/tv/%s/season/%d/episode/%d", url.PathEscape(id), season, episode)
	if err := p.getJSON(ctx, endpoint, params, &ep); err != nil {
		return nil, err
	}
	sn, en := season, episode
	artworks := p.buildArtworks("", "", ep.StillPath)
	return &scraper.VideoMetadata{
		ProviderID:  ProviderID,
		Kind:        scraper.KindEpisode,
		Title:       strings.TrimSpace(ep.Name),
		Year:        extractYear(ep.AirDate),
		Plot:        strings.TrimSpace(ep.Overview),
		Rating:      formatRating(ep.VoteAverage),
		Aired:       strings.TrimSpace(ep.AirDate),
		Directors:   extractDirectors(ep.Crew),
		Actors:      p.extractActors(ep.GuestStars),
		Season:      &sn,
		Episode:     &en,
		ExternalIDs: scraper.ExternalIDs{ProviderID: id},
		Artworks:    artworks,
	}, nil
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, params url.Values, dst any) error {
	p.mu.RLock()
	customKey := strings.TrimSpace(p.apiKey)
	baseURL := p.baseURL
	ua := p.userAgent
	p.mu.RUnlock()

	key := customKey
	if key == "" {
		key = resolveBuiltinAPIKey()
	}
	if key == "" {
		return scraper.ErrNotConfigured
	}

	u := baseURL + endpoint
	q := url.Values{}
	for k, vals := range params {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	useBearer := isBearerToken(key)
	if !useBearer {
		q.Set("api_key", key)
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", ua)
	if useBearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}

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
	case http.StatusUnauthorized:
		return scraper.ErrUnauthorized
	case http.StatusNotFound:
		return scraper.ErrNotFound
	case http.StatusTooManyRequests:
		var retry time.Duration
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if sec, convErr := strconv.Atoi(ra); convErr == nil && sec > 0 {
				retry = time.Duration(sec) * time.Second
			}
		}
		return &scraper.RateLimitError{ProviderID: ProviderID, RetryAfter: retry}
	default:
		var apiErr struct {
			StatusMessage string `json:"status_message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		if apiErr.StatusMessage != "" {
			return fmt.Errorf("tmdb: %s (HTTP %d)", apiErr.StatusMessage, resp.StatusCode)
		}
		return fmt.Errorf("tmdb: unexpected status %d", resp.StatusCode)
	}
}

func isBearerToken(key string) bool {
	return strings.HasPrefix(key, "eyJ") || len(key) > 40
}

func (p *Provider) imageURL(size, filePath string) string {
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return ""
	}
	if !strings.HasPrefix(filePath, "/") {
		filePath = "/" + filePath
	}
	return p.imageBase + "/" + size + filePath
}

func (p *Provider) buildArtworks(posterPath, backdropPath, thumbPath string) []scraper.Artwork {
	var out []scraper.Artwork
	if u := p.imageURL("original", posterPath); u != "" {
		out = append(out, scraper.Artwork{ProviderID: ProviderID, Type: scraper.ArtworkPoster, URL: u})
	}
	if u := p.imageURL("original", backdropPath); u != "" {
		out = append(out, scraper.Artwork{ProviderID: ProviderID, Type: scraper.ArtworkBackdrop, URL: u})
	}
	if u := p.imageURL("original", thumbPath); u != "" {
		out = append(out, scraper.Artwork{ProviderID: ProviderID, Type: scraper.ArtworkThumb, URL: u})
	}
	return out
}

func (p *Provider) extractActors(cast []tmdbCast) []scraper.Actor {
	limit := len(cast)
	if limit > maxActors {
		limit = maxActors
	}
	out := make([]scraper.Actor, 0, limit)
	for _, c := range cast[:limit] {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		out = append(out, scraper.Actor{
			Name:     name,
			Role:     strings.TrimSpace(c.Character),
			ThumbURL: p.imageURL("w185", c.ProfilePath),
		})
	}
	return out
}

func extractDirectors(crew []tmdbCrew) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range crew {
		if !strings.EqualFold(c.Job, "Director") {
			continue
		}
		name := strings.TrimSpace(c.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func videoMetaToCandidate(meta *scraper.VideoMetadata, id string) scraper.Candidate {
	var poster string
	for _, art := range meta.Artworks {
		if art.Type == scraper.ArtworkPoster {
			poster = art.URL
			break
		}
	}
	return scraper.Candidate{
		ProviderID:    ProviderID,
		ID:            id,
		Kind:          meta.Kind,
		Title:         meta.Title,
		OriginalTitle: meta.OriginalTitle,
		Year:          meta.Year,
		Overview:      meta.Plot,
		PosterURL:     poster,
		ExternalIDs:   meta.ExternalIDs,
	}
}

func extractYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		return date[:4]
	}
	return ""
}

func formatRating(v float64) string {
	if v <= 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

type tmdbMovieSearchResult struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	ReleaseDate   string  `json:"release_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	VoteAverage   float64 `json:"vote_average"`
}

type tmdbMovieSearchResponse struct {
	Results []tmdbMovieSearchResult `json:"results"`
}

type tmdbShowSearchResult struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	OriginalName string  `json:"original_name"`
	FirstAirDate string  `json:"first_air_date"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"poster_path"`
	VoteAverage  float64 `json:"vote_average"`
}

type tmdbShowSearchResponse struct {
	Results []tmdbShowSearchResult `json:"results"`
}

type tmdbGenre struct {
	Name string `json:"name"`
}

type tmdbCast struct {
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
}

type tmdbCrew struct {
	Name string `json:"name"`
	Job  string `json:"job"`
}

type tmdbCredits struct {
	Cast []tmdbCast `json:"cast"`
	Crew []tmdbCrew `json:"crew"`
}

type tmdbExternalIDs struct {
	IMDBID string `json:"imdb_id"`
	TVDBID int    `json:"tvdb_id"`
}

type tmdbMovieDetail struct {
	ID            int             `json:"id"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"original_title"`
	ReleaseDate   string          `json:"release_date"`
	Overview      string          `json:"overview"`
	VoteAverage   float64         `json:"vote_average"`
	PosterPath    string          `json:"poster_path"`
	BackdropPath  string          `json:"backdrop_path"`
	IMDBID        string          `json:"imdb_id"`
	Genres        []tmdbGenre     `json:"genres"`
	Credits       tmdbCredits     `json:"credits"`
	ExternalIDs   tmdbExternalIDs `json:"external_ids"`
}

type tmdbShowDetail struct {
	ID           int             `json:"id"`
	Name         string          `json:"name"`
	OriginalName string          `json:"original_name"`
	FirstAirDate string          `json:"first_air_date"`
	Overview     string          `json:"overview"`
	VoteAverage  float64         `json:"vote_average"`
	PosterPath   string          `json:"poster_path"`
	BackdropPath string          `json:"backdrop_path"`
	Genres       []tmdbGenre     `json:"genres"`
	CreatedBy    []struct {
		Name string `json:"name"`
	} `json:"created_by"`
	Credits     tmdbCredits     `json:"credits"`
	ExternalIDs tmdbExternalIDs `json:"external_ids"`
}

type tmdbSeasonDetail struct {
	Name       string `json:"name"`
	Overview   string `json:"overview"`
	AirDate    string `json:"air_date"`
	PosterPath string `json:"poster_path"`
}

type tmdbEpisodeDetail struct {
	Name        string     `json:"name"`
	Overview    string     `json:"overview"`
	AirDate     string     `json:"air_date"`
	VoteAverage float64    `json:"vote_average"`
	StillPath   string     `json:"still_path"`
	Crew        []tmdbCrew `json:"crew"`
	GuestStars  []tmdbCast `json:"guest_stars"`
}
