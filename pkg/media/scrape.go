package media

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	filfs "github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	maxArtworkSize = 15 << 20
)

var (
	multiSpacePattern = regexp.MustCompile(`\s+`)
)

// ScraperProviderStatus describes a video scraper provider and whether it is configured.
type ScraperProviderStatus struct {
	scraper.ProviderInfo
	Configured    bool   `json:"configured"`
	HasBuiltinKey bool   `json:"hasBuiltinKey,omitempty"`
	KeySource     string `json:"keySource,omitempty"`
}

// ScrapeSearchRequest searches movie or TV show metadata candidates.
type ScrapeSearchRequest struct {
	ItemID      string              `json:"itemId,omitempty"`
	Kind        scraper.Kind        `json:"kind,omitempty"`
	ProviderIDs []string            `json:"providerIds,omitempty"`
	Title       string              `json:"title,omitempty"`
	Year        int                 `json:"year,omitempty"`
	Language    string              `json:"language,omitempty"`
	ExternalIDs scraper.ExternalIDs `json:"externalIds,omitempty"`
}

// ScrapeSearchResult contains aggregated candidates and per-provider non-fatal errors.
type ScrapeSearchResult struct {
	Query      scraper.SearchQuery `json:"query"`
	Candidates []scraper.Candidate `json:"candidates"`
	Errors     map[string]string   `json:"errors,omitempty"`
}

// ScrapeFetchRequest fetches full metadata for a user-selected candidate.
type ScrapeFetchRequest struct {
	ProviderID  string              `json:"providerId"`
	ID          string              `json:"id"`
	Kind        scraper.Kind        `json:"kind,omitempty"`
	Language    string              `json:"language,omitempty"`
	Season      *int                `json:"season,omitempty"`
	Episode     *int                `json:"episode,omitempty"`
	ExternalIDs scraper.ExternalIDs `json:"externalIds,omitempty"`
}

// ApplyScrapeRequest saves scraped or manually edited metadata and optional artwork to disk.
type ApplyScrapeRequest struct {
	Title           string            `json:"title"`
	Original        string            `json:"original,omitempty"`
	Year            string            `json:"year,omitempty"`
	Plot            string            `json:"plot,omitempty"`
	Rating          string            `json:"rating,omitempty"`
	Aired           string            `json:"aired,omitempty"`
	Genres          []string          `json:"genres,omitempty"`
	Directors       []string          `json:"directors,omitempty"`
	Actors          []Actor           `json:"actors,omitempty"`
	ExternalIDs     map[string]string `json:"externalIds,omitempty"`
	PosterURL       string            `json:"posterUrl,omitempty"`
	BackdropURL     string            `json:"backdropUrl,omitempty"`
	DownloadArtwork bool              `json:"downloadArtwork,omitempty"`

	// Optional episode numbering overrides (useful when scraping an unrecognized episode).
	Season  *int `json:"season,omitempty"`
	Episode *int `json:"episode,omitempty"`

	// Optional TV show child scraping: when true on a show item, also scrape
	// existing seasons and episodes using ProviderID + ProviderItemID.
	ScrapeEpisodes bool   `json:"scrapeEpisodes,omitempty"`
	ProviderID     string `json:"providerId,omitempty"`
	ProviderItemID string `json:"providerItemId,omitempty"`
	Language       string `json:"language,omitempty"`
}

// ApplyScrapeResult returns the refreshed media Detail and summary of written files.
type ApplyScrapeResult struct {
	Detail          Detail   `json:"detail"`
	NFOPath         string   `json:"nfoPath,omitempty"`
	PosterPath      string   `json:"posterPath,omitempty"`
	BackdropPath    string   `json:"backdropPath,omitempty"`
	UpdatedSeasons  int      `json:"updatedSeasons,omitempty"`
	UpdatedEpisodes int      `json:"updatedEpisodes,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

type configurableCheck interface {
	Configured() bool
}

type keySourceReporter interface {
	HasBuiltinKey() bool
	KeySource() string
}

// SetScrapers replaces the video scraper registry (for shared registry or tests).
func (s *Service) SetScrapers(reg *scraper.Registry) {
	s.scrapeMu.Lock()
	defer s.scrapeMu.Unlock()
	if reg == nil {
		reg = scraper.NewRegistry()
	}
	s.scrapers = reg
}

func (s *Service) scraperRegistry() *scraper.Registry {
	s.scrapeMu.Lock()
	reg := s.scrapers
	s.scrapeMu.Unlock()
	if reg == nil {
		return scraper.NewRegistry()
	}
	return reg
}

// ScraperProviders returns descriptors for all video-capable scraper providers.
func (s *Service) ScraperProviders() []ScraperProviderStatus {
	reg := s.scraperRegistry()
	all := reg.List()
	out := make([]ScraperProviderStatus, 0, len(all))
	for _, info := range all {
		isVideo := false
		for _, k := range info.Kinds {
			if k.IsVideo() {
				isVideo = true
				break
			}
		}
		if !isVideo {
			continue
		}
		configured := !info.AuthRequired
		hasBuiltinKey := false
		keySource := ""
		if p, err := reg.Registered(info.ID); err == nil {
			if cc, ok := p.(configurableCheck); ok {
				configured = cc.Configured()
			}
			if kr, ok := p.(keySourceReporter); ok {
				hasBuiltinKey = kr.HasBuiltinKey()
				keySource = kr.KeySource()
			}
		}
		out = append(out, ScraperProviderStatus{
			ProviderInfo:  info,
			Configured:    configured,
			HasBuiltinKey: hasBuiltinKey,
			KeySource:     keySource,
		})
	}
	return out
}

// ScrapeSearch queries configured video searchers and returns candidates for user selection.
func (s *Service) ScrapeSearch(ctx context.Context, req ScrapeSearchRequest) (ScrapeSearchResult, error) {
	kind := req.Kind
	q := scraper.SearchQuery{
		Title:       strings.TrimSpace(req.Title),
		Year:        req.Year,
		Language:    strings.TrimSpace(req.Language),
		ExternalIDs: req.ExternalIDs,
	}

	// Support direct external ID or TMDB/IMDb URL input in the search box (e.g. "tt1375666", "tmdb:27205").
	directIDQuery := false
	if ids, ok := parseDirectExternalIDQuery(q.Title); ok {
		q.ExternalIDs = scraper.ExternalIDs(mergeExternalIDs(q.ExternalIDs, ids))
		q.Title = ""
		q.Year = 0
		directIDQuery = true
	}

	var altTitle string
	if req.ItemID != "" {
		item, err := s.item(req.ItemID)
		if err != nil {
			return ScrapeSearchResult{}, err
		}
		if kind == "" {
			kind = scraper.Kind(item.Kind)
		}
		// Searching for an episode or season resolves against its parent TV show.
		var showPtr *Item
		target := item
		if (item.Kind == "episode" || item.Kind == "season") && item.ShowID != "" {
			if show, showErr := s.item(item.ShowID); showErr == nil {
				target = show
				showPtr = &show
			}
		}
		src, _ := s.source(item.SourceID)
		parsed := ParseItemForScrape(item, showPtr, src)
		altTitle = parsed.AlternateTitle

		if !directIDQuery {
			if q.Title == "" {
				if target.NFO != "" && strings.TrimSpace(first(target.Original, target.Title)) != "" {
					q.Title = first(target.Original, target.Title)
				} else if parsed.Title != "" {
					q.Title = parsed.Title
				} else {
					cleaned, detectedYear := cleanVideoSearchTitle(first(target.Original, target.Title, path.Base(target.Path)))
					q.Title = cleaned
					if q.Year == 0 && detectedYear > 0 {
						q.Year = detectedYear
					}
				}
				if q.Year == 0 && parsed.Year > 0 {
					q.Year = parsed.Year
				}
			}
			if q.Year == 0 && target.Year != "" {
				if y, convErr := strconv.Atoi(strings.TrimSpace(target.Year)); convErr == nil && y > 1800 {
					q.Year = y
				}
			}
		}
		if len(q.ExternalIDs) == 0 {
			if len(target.ExternalIDs) > 0 {
				q.ExternalIDs = scraper.ExternalIDs(target.ExternalIDs)
			} else if len(parsed.ExternalIDs) > 0 {
				q.ExternalIDs = scraper.ExternalIDs(parsed.ExternalIDs)
			}
		}
	}

	if kind == "" {
		kind = scraper.KindMovie
	}
	searchKind := kind
	if searchKind == scraper.KindEpisode || searchKind == scraper.KindSeason {
		searchKind = scraper.KindShow
	}
	if searchKind != scraper.KindMovie && searchKind != scraper.KindShow {
		return ScrapeSearchResult{}, errors.New("不支持的影视刮削类型")
	}
	q.Kind = searchKind

	if q.Title == "" && len(q.ExternalIDs) == 0 {
		return ScrapeSearchResult{}, errors.New("请提供影片或剧集名称用于搜索")
	}

	queries := []scraper.SearchQuery{q}
	if q.Title != "" && q.Year > 0 {
		fallback := q
		fallback.Year = 0
		queries = append(queries, fallback)
	}
	if altTitle != "" && !strings.EqualFold(altTitle, q.Title) && !directIDQuery {
		fallback := q
		fallback.Title = altTitle
		queries = append(queries, fallback)
		if fallback.Year > 0 {
			fallback.Year = 0
			queries = append(queries, fallback)
		}
	}

	matchedQuery := q
	candidates, err := s.scraperRegistry().SearchFirst(ctx, searchKind, req.ProviderIDs, func(p scraper.Searcher) ([]scraper.Candidate, error) {
		for _, query := range queries {
			items, err := p.Search(ctx, query)
			if err != nil && !errors.Is(err, scraper.ErrNotFound) {
				return nil, err
			}
			if len(items) > 0 && err == nil {
				matchedQuery = query
				return items, nil
			}
		}
		return nil, nil
	})
	return ScrapeSearchResult{Query: matchedQuery, Candidates: candidates}, err
}

// ScrapeFetch retrieves full normalized video metadata for a selected candidate.
func (s *Service) ScrapeFetch(ctx context.Context, req ScrapeFetchRequest) (*scraper.VideoMetadata, error) {
	if strings.TrimSpace(req.ProviderID) == "" || strings.TrimSpace(req.ID) == "" {
		return nil, errors.New("缺少刮削源或条目 ID")
	}
	kind := req.Kind
	if kind == "" {
		kind = scraper.KindMovie
	}
	if !kind.IsVideo() {
		return nil, errors.New("不支持的影视刮削类型")
	}
	p, err := s.scraperRegistry().Get(req.ProviderID)
	if err != nil {
		return nil, errors.New("未找到指定的刮削源")
	}
	vp, ok := p.(scraper.VideoMetadataProvider)
	if !ok {
		return nil, errors.New("该刮削源不支持拉取影视详情")
	}
	meta, err := vp.FetchVideo(ctx, scraper.LookupRequest{
		Kind:        kind,
		ID:          req.ID,
		Language:    strings.TrimSpace(req.Language),
		Season:      req.Season,
		Episode:     req.Episode,
		ExternalIDs: req.ExternalIDs,
	})
	if err != nil {
		return nil, errors.New(friendlyScraperError(p.Info().Name, err))
	}
	return meta, nil
}

// ApplyScrape writes the item's NFO file and optional artwork to disk, updates media.db
// immediately, and optionally scrapes seasons/episodes for a TV show.
func (s *Service) ApplyScrape(ctx context.Context, account int, itemID string, req ApplyScrapeRequest) (ApplyScrapeResult, error) {
	return s.applyScrapeInternal(ctx, account, itemID, req, ScrapeStatusLocked, "")
}

func (s *Service) applyScrapeInternal(ctx context.Context, account int, itemID string, req ApplyScrapeRequest, stateStatus, stateFP string) (ApplyScrapeResult, error) {
	if strings.TrimSpace(itemID) == "" {
		return ApplyScrapeResult{}, errors.New("缺少媒体条目 ID")
	}
	if strings.TrimSpace(req.Title) == "" {
		return ApplyScrapeResult{}, errors.New("请填写标题")
	}

	s.scrapeMu.Lock()
	defer s.scrapeMu.Unlock()

	item, err := s.item(itemID)
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	src, err := s.source(item.SourceID)
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	root, err := s.root(src)
	if err != nil {
		return ApplyScrapeResult{}, err
	}

	var bucket *db.Bucket
	if src.BucketID > 0 {
		b, bErr := s.buckets.GetBucketConfig(src.BucketID)
		if bErr == nil {
			bucket = b
		}
	}

	meta := Metadata{
		Title:       strings.TrimSpace(req.Title),
		Original:    strings.TrimSpace(req.Original),
		Year:        strings.TrimSpace(req.Year),
		Plot:        strings.TrimSpace(req.Plot),
		Rating:      strings.TrimSpace(req.Rating),
		Aired:       strings.TrimSpace(req.Aired),
		Genres:      cleanStringSlice(req.Genres),
		Directors:   cleanStringSlice(req.Directors),
		Actors:      cleanActors(req.Actors),
		ExternalIDs: cleanExternalIDs(req.ExternalIDs),
	}

	var result ApplyScrapeResult

	// Download artwork first so we can link exact filenames in the NFO <art> block.
	var posterRel, backdropRel string
	if req.DownloadArtwork {
		if u := strings.TrimSpace(req.PosterURL); u != "" {
			raw, ext, dlErr := s.downloadArtwork(ctx, s.scrapers, u)
			if dlErr != nil {
				result.Warnings = append(result.Warnings, "海报下载失败："+dlErr.Error())
			} else {
				targetRel := artworkTargetPath(item, "poster", ext)
				if wErr := s.writeMediaFile(ctx, account, src, bucket, root, targetRel, raw); wErr != nil {
					result.Warnings = append(result.Warnings, "海报保存失败："+wErr.Error())
				} else {
					posterRel = targetRel
					item.Poster = targetRel
					result.PosterPath = targetRel
				}
			}
		}
		if u := strings.TrimSpace(req.BackdropURL); u != "" && (item.Kind == "movie" || item.Kind == "show") {
			raw, ext, dlErr := s.downloadArtwork(ctx, s.scrapers, u)
			if dlErr != nil {
				result.Warnings = append(result.Warnings, "背景图下载失败："+dlErr.Error())
			} else {
				targetRel := artworkTargetPath(item, "backdrop", ext)
				if wErr := s.writeMediaFile(ctx, account, src, bucket, root, targetRel, raw); wErr != nil {
					result.Warnings = append(result.Warnings, "背景图保存失败："+wErr.Error())
				} else {
					backdropRel = targetRel
					item.Backdrop = targetRel
					result.BackdropPath = targetRel
				}
			}
		}
	}

	if item.Kind == "episode" {
		if req.Season != nil && *req.Season >= 0 {
			item.Season = *req.Season
		}
		if req.Episode != nil && *req.Episode >= 0 {
			item.Episode = *req.Episode
		}
	}

	nfoRel := nfoTargetPath(item)
	if nfoRel == "" {
		return ApplyScrapeResult{}, errors.New("无法确定 NFO 保存路径")
	}
	nfoDir := path.Dir(nfoRel)
	nfoBytes, err := marshalNFO(item.Kind, meta, item.Season, item.Episode, item.EndEpisode, relFromDir(nfoDir, posterRel), relFromDir(nfoDir, backdropRel))
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	if err := s.writeMediaFile(ctx, account, src, bucket, root, nfoRel, nfoBytes); err != nil {
		return ApplyScrapeResult{}, err
	}

	item.Metadata = meta
	item.NFO = nfoRel
	item.GeneratedTitle = false
	if err := s.saveItem(ctx, item, posterRel != ""); err != nil {
		return ApplyScrapeResult{}, err
	}
	if stateStatus != "" {
		_ = s.upsertScrapeState(ctx, item.ID, stateStatus, stateFP, nil, "", 0, "")
	}
	result.NFOPath = nfoRel

	// Optionally scrape existing seasons and episodes for a TV show.
	if item.Kind == "show" && req.ScrapeEpisodes && strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderItemID) != "" {
		s.scrapeShowChildren(ctx, account, src, bucket, root, item, req, s.scrapers, &result)
	}

	if src.BucketID != 0 && s.requestBucketIndex != nil {
		_ = s.requestBucketIndex(src.BucketID)
	}

	detail, err := s.DetailForAccount(item.ID, account)
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	result.Detail = detail
	return result, nil
}

func (s *Service) scrapeShowChildren(
	ctx context.Context,
	account int,
	src Source,
	bucket *db.Bucket,
	root string,
	show Item,
	req ApplyScrapeRequest,
	reg *scraper.Registry,
	result *ApplyScrapeResult,
) {
	if reg == nil {
		result.Warnings = append(result.Warnings, "未能加载剧集刮削源以更新分集")
		return
	}
	p, err := reg.Get(req.ProviderID)
	if err != nil {
		result.Warnings = append(result.Warnings, "未能加载剧集刮削源以更新分集")
		return
	}
	vp, ok := p.(scraper.VideoMetadataProvider)
	if !ok {
		return
	}
	children, err := s.items(`SELECT data FROM items WHERE show_id=? ORDER BY json_extract(data,'$.season'),kind DESC,json_extract(data,'$.episode'),path`, show.ID)
	if err != nil {
		result.Warnings = append(result.Warnings, "读取剧集子条目失败："+err.Error())
		return
	}

	for _, child := range children {
		if ctx.Err() != nil {
			return
		}
		switch child.Kind {
		case "season":
			if child.Season < 0 {
				continue
			}
			sn := child.Season
			vm, fetchErr := vp.FetchVideo(ctx, scraper.LookupRequest{
				Kind:     scraper.KindSeason,
				ID:       req.ProviderItemID,
				Language: strings.TrimSpace(req.Language),
				Season:   &sn,
			})
			if fetchErr != nil {
				if !errors.Is(fetchErr, scraper.ErrNotFound) {
					result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 季刮削失败：%s", child.Season, fetchErr.Error()))
				}
				continue
			}
			meta := videoMetaToMetadata(vm, child.Title)
			var posterRel string
			if req.DownloadArtwork {
				if u := firstArtworkURL(vm.Artworks, scraper.ArtworkPoster); u != "" {
					if raw, ext, dlErr := s.downloadArtwork(ctx, reg, u); dlErr == nil {
						targetRel := seasonPosterPath(show, child.Path, child.Season, ext)
						if wErr := s.writeMediaFile(ctx, account, src, bucket, root, targetRel, raw); wErr == nil {
							posterRel = targetRel
							child.Poster = targetRel
						}
					}
				}
			}
			// Only write season.nfo when the season has its own directory distinct from the show root.
			if child.Path != show.Path && !show.Virtual {
				nfoRel := path.Join(child.Path, "season.nfo")
				if nfoBytes, mErr := marshalNFO("season", meta, child.Season, -1, 0, relFromDir(child.Path, posterRel), ""); mErr == nil {
					if wErr := s.writeMediaFile(ctx, account, src, bucket, root, nfoRel, nfoBytes); wErr == nil {
						child.NFO = nfoRel
					}
				}
			}
			child.Metadata = meta
			child.GeneratedTitle = false
			if saveErr := s.saveItem(ctx, child, posterRel != ""); saveErr == nil {
				result.UpdatedSeasons++
			}

		case "episode":
			if child.Season < 0 || child.Episode < 0 {
				continue
			}
			sn, en := child.Season, child.Episode
			vm, fetchErr := vp.FetchVideo(ctx, scraper.LookupRequest{
				Kind:     scraper.KindEpisode,
				ID:       req.ProviderItemID,
				Language: strings.TrimSpace(req.Language),
				Season:   &sn,
				Episode:  &en,
			})
			if fetchErr != nil {
				if !errors.Is(fetchErr, scraper.ErrNotFound) {
					result.Warnings = append(result.Warnings, fmt.Sprintf("S%02dE%02d 刮削失败：%s", child.Season, child.Episode, fetchErr.Error()))
				}
				continue
			}
			meta := videoMetaToMetadata(vm, child.Title)
			var thumbRel string
			if req.DownloadArtwork {
				if u := firstArtworkURL(vm.Artworks, scraper.ArtworkThumb, scraper.ArtworkPoster); u != "" {
					if raw, ext, dlErr := s.downloadArtwork(ctx, reg, u); dlErr == nil {
						targetRel := artworkTargetPath(child, "poster", ext)
						if wErr := s.writeMediaFile(ctx, account, src, bucket, root, targetRel, raw); wErr == nil {
							thumbRel = targetRel
							child.Poster = targetRel
						}
					}
				}
			}
			nfoRel := nfoTargetPath(child)
			if nfoRel != "" {
				nfoBytes, mErr := marshalNFO("episode", meta, child.Season, child.Episode, child.EndEpisode, relFromDir(path.Dir(nfoRel), thumbRel), "")
				if mErr == nil {
					if wErr := s.writeMediaFile(ctx, account, src, bucket, root, nfoRel, nfoBytes); wErr == nil {
						child.NFO = nfoRel
					}
				}
			}
			child.Metadata = meta
			child.GeneratedTitle = false
			if saveErr := s.saveItem(ctx, child, thumbRel != ""); saveErr == nil {
				result.UpdatedEpisodes++
			}
		}
	}
}

func (s *Service) saveItem(ctx context.Context, item Item, clearPosterCache bool) error {
	payload, err := json.Marshal(&item)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.ExecContext(ctx, `UPDATE items SET title=?,original=?,data=? WHERE id=?`,
		item.Title, item.Original, string(payload), item.ID); err != nil {
		return err
	}
	if clearPosterCache {
		if _, err = tx.ExecContext(ctx, `DELETE FROM posters WHERE item=?`, item.ID); err != nil {
			return err
		}
	}
	// Clear resolved missing-NFO issues for this item.
	if item.NFO != "" {
		if _, err = tx.ExecContext(ctx, `DELETE FROM issues WHERE source=? AND path=? AND reason='缺少 NFO'`, item.SourceID, item.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func isDisallowedOutboundIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		!addr.IsGlobalUnicast() {
		return true
	}
	// Reject Carrier-Grade NAT 100.64.0.0/10 (RFC 6598) and benchmark 198.18.0.0/15
	if addr.Is4() {
		b := addr.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return true
		}
		if b[0] == 198 && (b[1] == 18 || b[1] == 19) {
			return true
		}
	}
	return false
}

func validateOutboundArtworkURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("无效的图片链接")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("不允许访问本地或内网图片链接")
	}
	if ip := net.ParseIP(host); ip != nil && isDisallowedOutboundIP(ip) {
		return nil, errors.New("不允许访问内网或保留地址的图片链接")
	}
	return u, nil
}

func newSafeArtworkHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("无法解析图片服务器地址")
			}
			for _, ipAddr := range ips {
				if isDisallowedOutboundIP(ipAddr.IP) {
					return nil, errors.New("不允许访问内网或保留地址的图片链接")
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	return &http.Client{
		Timeout:   25 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("图片链接重定向次数过多")
			}
			_, err := validateOutboundArtworkURL(req.URL.String())
			return err
		},
	}
}

// PreviewScrapeArtwork loads an image from a registered and enabled provider.
func (s *Service) PreviewScrapeArtwork(ctx context.Context, rawURL string) ([]byte, error) {
	raw, _, err := s.fetchArtwork(ctx, s.scraperRegistry(), rawURL, true)
	return raw, err
}

func (s *Service) downloadArtwork(ctx context.Context, reg *scraper.Registry, rawURL string) ([]byte, string, error) {
	return s.fetchArtwork(ctx, reg, rawURL, false)
}

func (s *Service) fetchArtwork(ctx context.Context, reg *scraper.Registry, rawURL string, preview bool) ([]byte, string, error) {
	u, err := validateOutboundArtworkURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	if reg == nil {
		reg = scraper.NewRegistry()
	}
	if err := reg.CheckArtworkURL(u, preview); err != nil {
		return nil, "", err
	}
	known := reg.CheckArtworkURL(u, true) == nil
	client := s.downloadClient
	if client == nil {
		if known {
			client = scraper.NewHTTPClient(25 * time.Second)
		} else {
			client = newSafeArtworkHTTPClient()
		}
	}
	checkedClient := *client
	checkedClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := reg.CheckArtworkURL(req.URL, known || preview); err != nil {
			return err
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(req, via)
		}
		if len(via) >= 10 {
			return errors.New("图片链接重定向次数过多")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Fily/1.0")
	resp, err := checkedClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("远端返回 %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArtworkSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > maxArtworkSize {
		return nil, "", errors.New("图片为空或超过 15 MB 限制")
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg":
		return data, ".jpg", nil
	case "image/png":
		return data, ".png", nil
	case "image/webp":
		return data, ".webp", nil
	default:
		return nil, "", errors.New("仅支持 JPG、PNG 或 WebP 格式图片")
	}
}

func (s *Service) writeMediaFile(
	ctx context.Context,
	account int,
	src Source,
	bucket *db.Bucket,
	root string,
	rel string,
	content []byte,
) error {
	return s.publishMediaFile(ctx, account, src, bucket, root, rel, content, true)
}

func (s *Service) publishMediaFile(
	ctx context.Context,
	account int,
	src Source,
	bucket *db.Bucket,
	root string,
	rel string,
	content []byte,
	replace bool,
) error {
	rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
	local, err := filepath.Localize(rel)
	if err != nil || !filepath.IsLocal(local) || local == "." {
		return errors.New("无效的目标路径")
	}
	targetPath := filepath.Join(root, local)
	parentDir := filepath.Dir(targetPath)
	resolvedParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return err
	}
	if !within(root, resolvedParent) {
		return os.ErrPermission
	}
	targetPath = filepath.Join(resolvedParent, filepath.Base(targetPath))

	var exists bool
	var prevInfo os.FileInfo
	var prevChecksum []byte

	info, statErr := os.Lstat(targetPath)
	if errors.Is(statErr, os.ErrNotExist) {
		dirInfo, dErr := os.Stat(resolvedParent)
		if dErr != nil {
			return dErr
		}
		if dirInfo.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
	} else if statErr != nil {
		return statErr
	} else {
		if !replace {
			return ErrSubtitleExists
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("目标文件无效或为符号链接")
		}
		if info.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		f, openErr := filfs.OpenFileVersion(targetPath, info)
		if openErr != nil {
			return openErr
		}
		single := filfs.SingleLink(f)
		f.Close()
		if !single {
			return errors.New("无法安全替换有多个硬链接的文件")
		}
		prevChecksum, err = filfs.HashFileVersion(targetPath, info)
		if err != nil {
			return err
		}
		exists = true
		prevInfo = info
	}

	if !replace && bucket == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return createLocalSubtitle(root, targetPath, content)
	}

	var stage *os.File
	if bucket != nil {
		stage, err = filfs.StageEdit(bucket, filepath.Ext(targetPath))
	} else {
		stage, err = os.CreateTemp(resolvedParent, ".fily-scrape-*"+filepath.Ext(targetPath))
	}
	if err != nil {
		return err
	}
	temp := stage.Name()
	defer os.Remove(temp)
	defer stage.Close()

	if _, err = stage.Write(content); err != nil {
		return err
	}
	if exists {
		if err = filfs.CopyEditAttributes(targetPath, prevInfo, stage); err != nil {
			return err
		}
	} else {
		if err = stage.Chmod(0644); err != nil {
			return err
		}
	}
	if err = stage.Sync(); err != nil {
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}

	next, err := os.Lstat(temp)
	if err != nil {
		return err
	}
	sum, err := filfs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}

	if bucket != nil {
		check := func() error {
			return filfs.CheckFileVersion(temp, next)
		}
		if exists {
			err = filfs.PublishEdit(ctx, bucket, targetPath, prevInfo, prevChecksum, temp, check)
		} else {
			err = filfs.PublishNewEdit(ctx, bucket, targetPath, temp, check)
		}
	} else {
		err = os.Rename(temp, targetPath)
	}

	bucketRel := path.Join("/", src.Path, rel)
	if bucket != nil && audit.Enabled() {
		action := "modify"
		if !exists {
			action = "create"
		}
		event := audit.Event{
			Actor:    audit.Actor{Source: "media", AccountID: account},
			Action:   action,
			Bucket:   bucket.Name,
			BucketID: bucket.ID,
			Path:     bucketRel,
		}
		if prevInfo != nil {
			event.Before = audit.Snapshot(prevInfo)
		}
		if err == nil {
			event.After = audit.Snapshot(next)
			event.After.Checksum = hex.EncodeToString(sum)
		}
		event.Record(err)
	}
	if err != nil {
		return err
	}
	if bucket != nil {
		evType := db.FileEventModified
		if !exists {
			evType = db.FileEventCreated
		}
		modTime := next.ModTime().UTC()
		if recErr := s.buckets.RecordFileEvents(db.FileEvent{
			Type:     evType,
			Source:   db.FileEventSourceWeb,
			BucketID: bucket.ID,
			Bucket:   bucket.Name,
			Path:     bucketRel,
			Size:     next.Size(),
			ModTime:  &modTime,
			Checksum: hex.EncodeToString(sum),
		}); recErr != nil {
			log.Error("record media scrape file event: ", recErr)
		}
	}
	return nil
}

func nfoTargetPath(item Item) string {
	if item.NFO != "" {
		return item.NFO
	}
	switch item.Kind {
	case "show":
		fileName := "tvshow.nfo"
		if item.Virtual {
			fileName = sanitizeSidecarPrefix(item.Title) + ".tvshow.nfo"
		}
		if item.Path == "" || item.Path == "." {
			return fileName
		}
		return path.Join(item.Path, fileName)
	case "movie":
		dir, name := path.Split(item.Path)
		dir = path.Clean(dir)
		// BluRay structure: <disc>/BDMV/STREAM/00001.m2ts -> <disc>/<discName>.nfo
		if strings.EqualFold(path.Base(dir), "STREAM") && strings.EqualFold(path.Base(path.Dir(dir)), "BDMV") {
			disc := path.Dir(path.Dir(dir))
			if disc == "." {
				return "movie.nfo"
			}
			return path.Join(disc, path.Base(disc)+".nfo")
		}
		stem := strings.TrimSuffix(name, path.Ext(name))
		if dir == "." {
			return stem + ".nfo"
		}
		return path.Join(dir, stem+".nfo")
	case "episode":
		dir, name := path.Split(item.Path)
		dir = path.Clean(dir)
		stem := strings.TrimSuffix(name, path.Ext(name))
		if dir == "." {
			return stem + ".nfo"
		}
		return path.Join(dir, stem+".nfo")
	case "season":
		if item.Path == "" || item.Path == "." {
			return "season.nfo"
		}
		return path.Join(item.Path, "season.nfo")
	default:
		return ""
	}
}

func artworkTargetPath(item Item, role, ext string) string {
	switch item.Kind {
	case "show":
		name := "poster" + ext
		if role == "backdrop" {
			name = "fanart" + ext
		}
		if item.Virtual {
			prefix := sanitizeSidecarPrefix(item.Title)
			if role == "backdrop" {
				name = prefix + "-fanart" + ext
			} else {
				name = prefix + "-poster" + ext
			}
		}
		if item.Path == "" || item.Path == "." {
			return name
		}
		return path.Join(item.Path, name)
	case "movie":
		dir, name := path.Split(item.Path)
		dir = path.Clean(dir)
		if strings.EqualFold(path.Base(dir), "STREAM") && strings.EqualFold(path.Base(path.Dir(dir)), "BDMV") {
			disc := path.Dir(path.Dir(dir))
			suffix := "-poster" + ext
			if role == "backdrop" {
				suffix = "-fanart" + ext
			}
			if disc == "." {
				if role == "backdrop" {
					return "fanart" + ext
				}
				return "poster" + ext
			}
			return path.Join(disc, path.Base(disc)+suffix)
		}
		stem := strings.TrimSuffix(name, path.Ext(name))
		fileName := stem + "-poster" + ext
		if role == "backdrop" {
			fileName = stem + "-fanart" + ext
		}
		if item.NFO != "" && strings.EqualFold(path.Base(item.NFO), "movie.nfo") {
			if role == "backdrop" {
				fileName = "fanart" + ext
			} else {
				fileName = "poster" + ext
			}
		}
		if dir == "." {
			return fileName
		}
		return path.Join(dir, fileName)
	case "episode":
		dir, name := path.Split(item.Path)
		dir = path.Clean(dir)
		stem := strings.TrimSuffix(name, path.Ext(name))
		fileName := stem + "-thumb" + ext
		if dir == "." {
			return fileName
		}
		return path.Join(dir, fileName)
	default:
		return ""
	}
}

func seasonPosterPath(show Item, seasonPath string, season int, ext string) string {
	if !show.Virtual && seasonPath != "" && seasonPath != show.Path {
		return path.Join(seasonPath, "poster"+ext)
	}
	name := fmt.Sprintf("season%02d-poster%s", season, ext)
	if show.Virtual {
		name = fmt.Sprintf("%s-season%02d-poster%s", sanitizeSidecarPrefix(show.Title), season, ext)
	}
	if show.Path == "" || show.Path == "." {
		return name
	}
	return path.Join(show.Path, name)
}

func relFromDir(dir, target string) string {
	if target == "" {
		return ""
	}
	if dir == "" || dir == "." {
		return target
	}
	prefix := strings.TrimRight(dir, "/") + "/"
	if strings.HasPrefix(target, prefix) {
		return strings.TrimPrefix(target, prefix)
	}
	return ""
}

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoArt struct {
	Poster string `xml:"poster,omitempty"`
	Fanart string `xml:"fanart,omitempty"`
}

type nfoDocument struct {
	XMLName      xml.Name
	Title        string        `xml:"title,omitempty"`
	Original     string        `xml:"originaltitle,omitempty"`
	Year         string        `xml:"year,omitempty"`
	Rating       string        `xml:"rating,omitempty"`
	Plot         string        `xml:"plot,omitempty"`
	Aired        string        `xml:"aired,omitempty"`
	Premiered    string        `xml:"premiered,omitempty"`
	SeasonNumber *int          `xml:"seasonnumber,omitempty"`
	Season       *int          `xml:"season,omitempty"`
	Episode      *int          `xml:"episode,omitempty"`
	EndEpisode   *int          `xml:"episodeend,omitempty"`
	Genres       []string      `xml:"genre,omitempty"`
	Directors    []string      `xml:"director,omitempty"`
	Actors       []Actor       `xml:"actor,omitempty"`
	TMDBID       string        `xml:"tmdbid,omitempty"`
	IMDBID       string        `xml:"imdbid,omitempty"`
	TVDBID       string        `xml:"tvdbid,omitempty"`
	UniqueIDs    []nfoUniqueID `xml:"uniqueid,omitempty"`
	Art          *nfoArt       `xml:"art,omitempty"`
}

func marshalNFO(kind string, meta Metadata, season, episode, endEpisode int, posterFile, backdropFile string) ([]byte, error) {
	rootTag := "movie"
	switch kind {
	case "show":
		rootTag = "tvshow"
	case "season":
		rootTag = "season"
	case "episode":
		rootTag = "episodedetails"
	}

	doc := nfoDocument{
		XMLName:   xml.Name{Local: rootTag},
		Title:     meta.Title,
		Original:  meta.Original,
		Year:      meta.Year,
		Rating:    meta.Rating,
		Plot:      meta.Plot,
		Aired:     meta.Aired,
		Genres:    meta.Genres,
		Directors: meta.Directors,
		Actors:    meta.Actors,
	}
	if kind == "movie" || kind == "show" {
		doc.Premiered = meta.Aired
	}
	if kind == "season" && season >= 0 {
		s := season
		doc.SeasonNumber = &s
	}
	if kind == "episode" {
		if season >= 0 {
			s := season
			doc.Season = &s
		}
		if episode >= 0 {
			e := episode
			doc.Episode = &e
		}
		if endEpisode > episode && endEpisode > 0 {
			ee := endEpisode
			doc.EndEpisode = &ee
		}
	}

	if len(meta.ExternalIDs) > 0 {
		keys := make([]string, 0, len(meta.ExternalIDs))
		for k := range meta.ExternalIDs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := strings.TrimSpace(meta.ExternalIDs[k])
			if v == "" {
				continue
			}
			lk := strings.ToLower(k)
			switch lk {
			case "tmdb":
				doc.TMDBID = v
			case "imdb":
				doc.IMDBID = v
			case "tvdb":
				doc.TVDBID = v
			}
			doc.UniqueIDs = append(doc.UniqueIDs, nfoUniqueID{
				Type:    lk,
				Default: lk == "tmdb",
				Value:   v,
			})
		}
	}

	if posterFile != "" || backdropFile != "" {
		doc.Art = &nfoArt{
			Poster: posterFile,
			Fanart: backdropFile,
		}
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func cleanVideoSearchTitle(raw string) (string, int) {
	parsed := parseVideoName(raw, "movie")
	return parsed.Title, parsed.Year
}

func videoMetaToMetadata(vm *scraper.VideoMetadata, fallbackTitle string) Metadata {
	actors := make([]Actor, 0, len(vm.Actors))
	for _, a := range vm.Actors {
		if strings.TrimSpace(a.Name) == "" {
			continue
		}
		actors = append(actors, Actor{Name: a.Name, Role: a.Role})
	}
	ids := map[string]string{}
	for k, v := range vm.ExternalIDs {
		if strings.TrimSpace(v) != "" {
			ids[strings.ToLower(k)] = strings.TrimSpace(v)
		}
	}
	return Metadata{
		Title:       first(vm.Title, fallbackTitle),
		Original:    vm.OriginalTitle,
		Year:        vm.Year,
		Plot:        vm.Plot,
		Rating:      vm.Rating,
		Aired:       vm.Aired,
		Genres:      vm.Genres,
		Directors:   vm.Directors,
		Actors:      actors,
		ExternalIDs: ids,
	}
}

func firstArtworkURL(arts []scraper.Artwork, types ...scraper.ArtworkType) string {
	for _, want := range types {
		for _, a := range arts {
			if a.Type == want && strings.TrimSpace(a.URL) != "" {
				return strings.TrimSpace(a.URL)
			}
		}
	}
	return ""
}

func cleanStringSlice(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func cleanActors(in []Actor) []Actor {
	var out []Actor
	for _, a := range in {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		out = append(out, Actor{Name: name, Role: strings.TrimSpace(a.Role)})
	}
	return out
}

func cleanExternalIDs(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range in {
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func friendlyScraperError(name string, err error) string {
	switch {
	case errors.Is(err, scraper.ErrNotConfigured):
		return name + " 未配置 API Key，请前往「设置 → 网络代理」配置"
	case errors.Is(err, scraper.ErrUnauthorized):
		return name + " API Key 无效或已过期，请检查配置"
	case errors.Is(err, scraper.ErrRateLimited):
		return name + " 请求过于频繁，请稍后重试"
	default:
		return err.Error()
	}
}
