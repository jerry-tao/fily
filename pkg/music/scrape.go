package music

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	maxLyricsSize        = 2 << 20
	maxCoverSize         = 10 << 20
	lyricsDirName        = "lyrics"
	scrapeFetchCacheTTL  = 7 * 24 * time.Hour
	scrapeSearchCacheTTL = 24 * time.Hour
)

var invalidFileChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

func sanitizeFileName(name string) string {
	s := strings.TrimSpace(invalidFileChars.ReplaceAllString(name, " "))
	s = strings.Trim(s, ".")
	return strings.TrimSpace(s)
}

func cueLyricsRelPath(audioPath, trackTitle string) string {
	safe := sanitizeFileName(trackTitle)
	if safe == "" {
		return ""
	}
	return path.Join(path.Dir(audioPath), lyricsDirName, safe+".lrc")
}

func cueTrackDuration(t *editTarget) int {
	for i, c := range t.sheet.Tracks {
		if c.Number != t.number {
			continue
		}
		end := t.meta.Duration
		if i+1 < len(t.sheet.Tracks) {
			end = t.sheet.Tracks[i+1].Start
		}
		if end > c.Start {
			return int(math.Round(end - c.Start))
		}
	}
	return 0
}

func lyricsRelPath(audioPath string) string {
	stem := strings.TrimSuffix(path.Base(audioPath), path.Ext(audioPath))
	return path.Join(path.Dir(audioPath), lyricsDirName, stem+".lrc")
}

func legacyLyricsRelPath(audioPath string) string {
	return strings.TrimSuffix(audioPath, path.Ext(audioPath)) + ".lrc"
}

func findDiskLyrics(root, audioPath string) string {
	for _, rel := range []string{lyricsRelPath(audioPath), legacyLyricsRelPath(audioPath)} {
		if _, err := safePath(root, rel); err == nil {
			return rel
		}
	}
	return ""
}

func readLyricsSidecar(root string, paths ...string) string {
	for _, rel := range paths {
		if rel == "" {
			continue
		}
		if p, err := safePath(root, rel); err == nil {
			if lyrics, err := readText(p); err == nil && strings.TrimSpace(lyrics) != "" {
				return lyrics
			}
		}
	}
	return ""
}

func localLyrics(f sourceFile, tags map[string]string, cueTitle, indexedPath string) (string, bool) {
	root, audioPath := f.bucket.Location, f.row.Path
	if cueTitle != "" {
		var paths []string
		if path.Base(cueTitle) == cueTitle && !strings.ContainsAny(cueTitle, "/\\") {
			dir := path.Dir(audioPath)
			paths = append(paths, path.Join(dir, lyricsDirName, cueTitle+".lrc"), path.Join(dir, cueTitle+".lrc"))
		}
		if sanitizeFileName(cueTitle) != cueTitle {
			paths = append(paths, cueLyricsRelPath(audioPath, cueTitle))
		}
		if lyrics := readLyricsSidecar(root, paths...); lyrics != "" {
			return lyrics, true
		}
	}
	if lyrics := readLyricsSidecar(root, indexedPath, lyricsRelPath(audioPath), legacyLyricsRelPath(audioPath)); lyrics != "" {
		return lyrics, false
	}
	if lyrics := first(tags["syncedlyrics"], tags["lyrics"], tags["unsyncedlyrics"]); lyrics != "" {
		return lyrics, false
	}
	for key, value := range tags {
		if strings.HasPrefix(key, "lyrics-") && strings.TrimSpace(value) != "" {
			return value, false
		}
	}
	return "", false
}

var (
	leadingTrackNumPattern = regexp.MustCompile(`^\s*\d{1,3}\s*[-._)]\s*`)
	bracketTagPattern      = regexp.MustCompile(`(?i)\s*[\[(](?:flac|mp3|wav|ape|alac|hi-?res|24bit|16bit|lossless|320k)[\])]\s*`)
)

// ScrapeSearchRequest searches music metadata candidates for a track or album.
type ScrapeSearchRequest struct {
	TrackID     string       `json:"trackId,omitempty"`
	Kind        scraper.Kind `json:"kind,omitempty"`
	ProviderIDs []string     `json:"providerIds,omitempty"`
	Title       string       `json:"title,omitempty"`
	Artist      string       `json:"artist,omitempty"`
	Album       string       `json:"album,omitempty"`
	AlbumArtist string       `json:"albumArtist,omitempty"`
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
	ExternalIDs scraper.ExternalIDs `json:"externalIds,omitempty"`
}

// LyricsFetchRequest fetches (and optionally writes) lyrics for a track.
type LyricsFetchRequest struct {
	TrackID       string   `json:"trackId"`
	ProviderIDs   []string `json:"providerIds,omitempty"`
	Title         string   `json:"title,omitempty"`
	Artist        string   `json:"artist,omitempty"`
	Album         string   `json:"album,omitempty"`
	Save          bool     `json:"save,omitempty"`
	SaveIfMissing bool     `json:"saveIfMissing,omitempty"`
}

// LyricsFetchResult returns fetched lyrics and whether they were written to disk.
type LyricsFetchResult struct {
	TrackID string          `json:"trackId"`
	Path    string          `json:"path,omitempty"`
	Saved   bool            `json:"saved"`
	Lyrics  *scraper.Lyrics `json:"lyrics,omitempty"`
}

func (s *Service) scraperRegistry() *scraper.Registry {
	s.editMu.Lock()
	reg := s.scrapers
	s.editMu.Unlock()
	if reg == nil {
		return scraper.NewRegistry()
	}
	return reg
}

// ScraperProviders returns descriptors for all music-capable scraper providers.
func (s *Service) ScraperProviders() []scraper.ProviderInfo {
	all := s.scraperRegistry().List()
	out := make([]scraper.ProviderInfo, 0, len(all))
	for _, info := range all {
		for _, k := range info.Kinds {
			if k.IsMusic() {
				out = append(out, info)
				break
			}
		}
	}
	return out
}

// ProviderTestResult reports connectivity status and latency for a single scraper provider.
type ProviderTestResult struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}

// ScraperTestRequest tests all registered providers, optionally overriding the proxy URL.
type ScraperTestRequest struct {
	ProxyURL *string `json:"proxyUrl,omitempty"`
}

// ScraperTestResponse returns per-provider connectivity results.
type ScraperTestResponse struct {
	ProxyURL string               `json:"proxyUrl"`
	Results  []ProviderTestResult `json:"results"`
}

// TestScrapers concurrently checks reachability of every registered scraper provider.
func (s *Service) TestScrapers(ctx context.Context, req ScraperTestRequest) (ScraperTestResponse, error) {
	effectiveProxy := scraper.ProxyURL()
	testCtx := ctx
	if req.ProxyURL != nil {
		var err error
		testCtx, err = scraper.WithProxyOverride(ctx, *req.ProxyURL)
		if err != nil {
			return ScraperTestResponse{}, err
		}
		effectiveProxy = strings.TrimSpace(*req.ProxyURL)
	}

	reg := s.scraperRegistry()
	infos := reg.List()
	results := make([]ProviderTestResult, len(infos))
	var wg sync.WaitGroup
	for i, info := range infos {
		p, err := reg.Get(info.ID)
		if err != nil {
			continue
		}
		wg.Add(1)
		go func(idx int, prov scraper.Provider, pi scraper.ProviderInfo) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(testCtx, 10*time.Second)
			defer cancel()
			start := time.Now()
			err := prov.Test(pCtx)
			res := ProviderTestResult{
				ID:        pi.ID,
				Name:      pi.Name,
				OK:        err == nil,
				LatencyMs: time.Since(start).Milliseconds(),
			}
			if err != nil {
				res.Error = err.Error()
			}
			results[idx] = res
		}(i, p, info)
	}
	wg.Wait()
	return ScraperTestResponse{
		ProxyURL: effectiveProxy,
		Results:  results,
	}, nil
}

// ScrapeSearch queries configured music searchers and returns candidates for user selection.
func (s *Service) ScrapeSearch(ctx context.Context, req ScrapeSearchRequest) (ScrapeSearchResult, error) {
	kind := req.Kind
	if kind == "" {
		kind = scraper.KindTrack
	}
	if !kind.IsMusic() {
		return ScrapeSearchResult{}, errors.New("不支持的音乐刮削类型")
	}

	q := scraper.SearchQuery{
		Kind:        kind,
		Title:       strings.TrimSpace(req.Title),
		Artist:      strings.TrimSpace(req.Artist),
		Album:       strings.TrimSpace(req.Album),
		AlbumArtist: strings.TrimSpace(req.AlbumArtist),
	}
	if req.TrackID != "" {
		t, err := s.editTarget(ctx, req.TrackID, kind == scraper.KindAlbum)
		if err != nil {
			return ScrapeSearchResult{}, err
		}
		if q.Title == "" {
			q.Title = first(t.preview.Values["title"], cleanSearchTitle(t.preview.Fallback["title"]))
		}
		if q.Artist == "" {
			q.Artist = first(t.preview.Values["artist"], t.preview.Fallback["artist"])
		}
		if q.Album == "" {
			q.Album = first(t.preview.Values["album"], t.preview.Fallback["album"])
		}
		if q.AlbumArtist == "" {
			q.AlbumArtist = first(t.preview.Values["albumArtist"], t.preview.Fallback["albumArtist"])
		}
		if !t.preview.Cue && t.meta.Duration > 0 {
			q.DurationSec = int(math.Round(t.meta.Duration))
		}
	}
	if q.Title == "" && q.Album == "" {
		return ScrapeSearchResult{}, errors.New("请提供曲名或专辑名用于搜索")
	}

	searchers := s.scraperRegistry().Searchers(kind, req.ProviderIDs)
	if len(searchers) == 0 {
		return ScrapeSearchResult{}, errors.New("没有可用的音乐元数据刮削源")
	}

	res := ScrapeSearchResult{
		Query:      q,
		Candidates: []scraper.Candidate{},
	}
	now := time.Now().UTC()
	for _, p := range searchers {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		provID := p.Info().ID
		cacheKey := scrapeSearchCacheKey(provID, q)
		if s.store != nil {
			if raw, ok, err := s.store.GetScrapeCache(ctx, cacheKey, now); err == nil && ok {
				var cached []scraper.Candidate
				if json.Unmarshal(raw, &cached) == nil {
					res.Candidates = append(res.Candidates, cached...)
					continue
				}
			}
		}
		items, err := p.Search(ctx, q)
		if err != nil {
			if errors.Is(err, scraper.ErrNotFound) {
				continue
			}
			if res.Errors == nil {
				res.Errors = map[string]string{}
			}
			res.Errors[provID] = err.Error()
			continue
		}
		if s.store != nil && len(items) > 0 {
			if raw, err := json.Marshal(items); err == nil {
				_ = s.store.PutScrapeCache(ctx, cacheKey, "search", raw, now.Add(scrapeSearchCacheTTL))
			}
		}
		res.Candidates = append(res.Candidates, items...)
	}
	return res, nil
}

func scrapeSearchCacheKey(providerID string, q scraper.SearchQuery) string {
	raw := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%d",
		strings.ToLower(strings.TrimSpace(providerID)),
		q.Kind,
		strings.ToLower(strings.TrimSpace(q.Title)),
		strings.ToLower(strings.TrimSpace(q.Artist)),
		strings.ToLower(strings.TrimSpace(q.Album)),
		strings.ToLower(strings.TrimSpace(q.AlbumArtist)),
		q.DurationSec,
	)
	sum := sha256.Sum256([]byte(raw))
	return fmt.Sprintf("search:%s:%s:%s", strings.ToLower(strings.TrimSpace(providerID)), q.Kind, hex.EncodeToString(sum[:16]))
}

func scrapeFetchCacheKey(providerID string, kind scraper.Kind, id string, extIDs scraper.ExternalIDs) string {
	base := fmt.Sprintf("fetch:%s:%s:%s",
		strings.ToLower(strings.TrimSpace(providerID)),
		kind,
		strings.TrimSpace(id),
	)
	if kind == scraper.KindTrack {
		if rel := strings.TrimSpace(extIDs.Get("musicbrainz_release")); rel != "" {
			return base + ":rel=" + rel
		}
	}
	return base
}

// ScrapeFetch retrieves full normalized music metadata for a selected candidate,
// serving from the persistent local cache when available (7-day TTL).
func (s *Service) ScrapeFetch(ctx context.Context, req ScrapeFetchRequest) (*scraper.MusicMetadata, error) {
	providerID := strings.TrimSpace(req.ProviderID)
	id := strings.TrimSpace(req.ID)
	if providerID == "" || id == "" {
		return nil, errors.New("缺少刮削源或条目 ID")
	}
	kind := req.Kind
	if kind == "" {
		kind = scraper.KindTrack
	}
	if !kind.IsMusic() {
		return nil, errors.New("不支持的音乐刮削类型")
	}
	p, err := s.scraperRegistry().Get(providerID)
	if err != nil {
		return nil, errors.New("未找到指定的刮削源")
	}
	mp, ok := p.(scraper.MusicMetadataProvider)
	if !ok {
		return nil, errors.New("该刮削源不支持拉取音乐详情")
	}

	now := time.Now().UTC()
	cacheKey := scrapeFetchCacheKey(providerID, kind, id, req.ExternalIDs)
	if s.store != nil {
		if raw, hit, err := s.store.GetScrapeCache(ctx, cacheKey, now); err == nil && hit {
			var cached scraper.MusicMetadata
			if json.Unmarshal(raw, &cached) == nil {
				return &cached, nil
			}
		}
	}

	meta, err := mp.FetchMusic(ctx, scraper.LookupRequest{
		Kind:        kind,
		ID:          id,
		ExternalIDs: req.ExternalIDs,
	})
	if err != nil {
		return nil, err
	}
	if s.store != nil && meta != nil {
		if raw, mErr := json.Marshal(meta); mErr == nil {
			exp := now.Add(scrapeFetchCacheTTL)
			_ = s.store.PutScrapeCache(ctx, cacheKey, "fetch", raw, exp)
			baseKey := scrapeFetchCacheKey(providerID, kind, id, nil)
			if baseKey != cacheKey {
				_ = s.store.PutScrapeCache(ctx, baseKey, "fetch", raw, exp)
			}
		}
	}
	return meta, nil
}

// FetchLyrics queries lyrics providers for a track and optionally writes a sidecar .lrc file.
func (s *Service) FetchLyrics(ctx context.Context, account int, req LyricsFetchRequest) (LyricsFetchResult, error) {
	if strings.TrimSpace(req.TrackID) == "" {
		return LyricsFetchResult{}, errors.New("缺少曲目编号")
	}
	t, err := s.editTarget(ctx, req.TrackID, false)
	if err != nil {
		return LyricsFetchResult{}, err
	}

	res := LyricsFetchResult{TrackID: req.TrackID}
	cueTitle := ""
	if t.preview.Cue {
		cueTitle = first(t.preview.Values["title"], t.preview.Fallback["title"], req.Title)
	}
	if req.SaveIfMissing {
		if lyrics, _ := localLyrics(t.audio, t.meta.Tags, cueTitle, ""); lyrics != "" {
			return res, nil
		}
	}

	lookup := scraper.LookupRequest{
		Kind:   scraper.KindTrack,
		Title:  first(req.Title, t.preview.Values["title"], cleanSearchTitle(t.preview.Fallback["title"])),
		Artist: first(req.Artist, t.preview.Values["artist"], t.preview.Fallback["artist"]),
		Album:  first(req.Album, t.preview.Values["album"], t.preview.Fallback["album"]),
	}
	if t.preview.Cue {
		if dur := cueTrackDuration(t); dur > 0 {
			lookup.DurationSec = dur
		}
	} else if t.meta.Duration > 0 {
		lookup.DurationSec = int(math.Round(t.meta.Duration))
	}
	if lookup.Title == "" {
		return LyricsFetchResult{}, errors.New("无法确定曲名，请手动输入后再获取歌词")
	}

	providers := s.scraperRegistry().LyricsProviders(req.ProviderIDs)
	if len(providers) == 0 {
		return LyricsFetchResult{}, errors.New("没有可用的歌词刮削源")
	}

	var lyrics *scraper.Lyrics
	var lastErr error
	for _, p := range providers {
		if ctx.Err() != nil {
			return LyricsFetchResult{}, ctx.Err()
		}
		got, err := p.FetchLyrics(ctx, lookup)
		if err == nil && got != nil {
			lyrics = got
			break
		}
		if err != nil && !errors.Is(err, scraper.ErrNotFound) {
			lastErr = err
		}
	}
	if lyrics == nil {
		if lastErr != nil {
			return LyricsFetchResult{}, lastErr
		}
		if req.SaveIfMissing {
			return res, nil
		}
		return LyricsFetchResult{}, scraper.ErrNotFound
	}

	lrcRel := lyricsRelPath(t.audio.row.Path)
	if t.preview.Cue {
		lrcRel = cueLyricsRelPath(t.audio.row.Path, cueTitle)
		if lrcRel == "" {
			return LyricsFetchResult{}, errors.New("无法根据当前分轨标题生成歌词文件名")
		}
	}
	res.Path = t.audio.bucket.Name + lrcRel
	res.Lyrics = lyrics
	if !req.Save && !req.SaveIfMissing {
		return res, nil
	}
	content := strings.TrimSpace(lyrics.Synced)
	if content == "" {
		content = strings.TrimSpace(lyrics.Plain)
	}
	if content == "" {
		if req.SaveIfMissing {
			return res, nil
		}
		return res, errors.New("该曲目为纯音乐或未返回可保存的歌词内容")
	}
	content += "\n"

	s.editMu.Lock()
	defer s.editMu.Unlock()
	if req.SaveIfMissing {
		if lyrics, _ := localLyrics(t.audio, t.meta.Tags, cueTitle, ""); lyrics != "" {
			return LyricsFetchResult{TrackID: req.TrackID}, nil
		}
	}
	err = s.writeLyrics(ctx, account, t, lrcRel, []byte(content), req.SaveIfMissing)
	if req.SaveIfMissing && errors.Is(err, os.ErrExist) {
		return LyricsFetchResult{TrackID: req.TrackID}, nil
	}
	if err != nil {
		return res, err
	}
	res.Saved = true
	return res, nil
}

func (s *Service) writeLyrics(ctx context.Context, account int, t *editTarget, lrcRel string, content []byte, createOnly bool) error {
	a := t.audio
	albumDirDisk := filepath.Dir(a.path)
	lrcDirDisk := filepath.Join(albumDirDisk, lyricsDirName)
	lrcPath := filepath.Join(lrcDirDisk, path.Base(lrcRel))

	var exists bool
	var prevInfo os.FileInfo
	var prevChecksum []byte
	var prevRow *db.File

	dirInfo, dirErr := os.Lstat(lrcDirDisk)
	if errors.Is(dirErr, os.ErrNotExist) {
		parentInfo, statErr := os.Stat(albumDirDisk)
		if statErr != nil {
			return statErr
		}
		if parentInfo.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		if err := os.Mkdir(lrcDirDisk, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		dirInfo, dirErr = os.Lstat(lrcDirDisk)
	}
	if dirErr != nil {
		return dirErr
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("歌词目录无效或为符号链接")
	}

	info, err := os.Lstat(lrcPath)
	if errors.Is(err, os.ErrNotExist) {
		if dirInfo.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
	} else if err != nil {
		return err
	} else if createOnly {
		return os.ErrExist
	} else {
		if !info.Mode().IsRegular() || info.Size() > maxLyricsSize {
			return errors.New("歌词文件无效")
		}
		if info.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		resolved, e := safePath(a.bucket.Location, lrcRel)
		if e != nil || resolved != lrcPath {
			return errors.New("不支持符号链接来源")
		}
		f, e := fs.OpenFileVersion(lrcPath, info)
		if e != nil {
			return e
		}
		single := fs.SingleLink(f)
		f.Close()
		if !single {
			return errors.New("无法安全替换有多个硬链接的文件")
		}
		prevChecksum, e = fs.HashFileVersion(lrcPath, info)
		if e != nil {
			return e
		}
		exists = true
		prevInfo = info
		prevRow, _ = s.database.GetFile(a.bucket.ID, lrcRel)
	}

	stage, err := fs.StageEdit(a.bucket, ".lrc")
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
		if err = fs.CopyEditAttributes(lrcPath, prevInfo, stage); err != nil {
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
	if !next.Mode().IsRegular() {
		return fs.ErrFileChanging
	}
	sum, err := fs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}

	s.indexMu.Lock()
	check := func() error {
		if ok, e := s.store.InLibrary(a.row.ID); e != nil || !ok {
			return errors.New("音乐来源或文件已变化")
		}
		current, e := s.file(a.row.ID)
		if e != nil || current.path != a.path || current.version != a.version || !os.SameFile(current.info, a.info) {
			return fs.ErrFileChanging
		}
		return fs.CheckFileVersion(temp, next)
	}
	if exists {
		err = fs.PublishEdit(ctx, a.bucket, lrcPath, prevInfo, prevChecksum, temp, check)
	} else {
		err = fs.PublishNewEdit(ctx, a.bucket, lrcPath, temp, check)
	}
	s.indexMu.Unlock()

	if audit.Enabled() {
		action := "modify"
		if !exists {
			action = "create"
		}
		event := audit.Event{
			Actor:    audit.Actor{Source: "music", AccountID: account},
			Action:   action,
			Bucket:   a.bucket.Name,
			BucketID: a.bucket.ID,
			Path:     lrcRel,
		}
		if prevInfo != nil {
			event.Before = audit.Snapshot(prevInfo)
			if prevRow != nil {
				event.Before.FileID = prevRow.ID
			}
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
	evType := db.FileEventModified
	if !exists {
		evType = db.FileEventCreated
	}
	modTime := next.ModTime().UTC()
	if recErr := s.database.RecordFileEvents(db.FileEvent{
		Type:     evType,
		Source:   db.FileEventSourceMusic,
		BucketID: a.bucket.ID,
		Bucket:   a.bucket.Name,
		Path:     lrcRel,
		Size:     next.Size(),
		ModTime:  &modTime,
		Checksum: hex.EncodeToString(sum),
	}); recErr != nil {
		log.Error("record file event: ", recErr)
	}

	if _, refErr := s.refreshEdit(t); refErr != nil {
		s.BucketChanged(a.bucket.ID, []string{a.row.Path}, fs.PathChanges{})
	}
	return nil
}

func cleanSearchTitle(raw string) string {
	s := strings.TrimSpace(raw)
	s = leadingTrackNumPattern.ReplaceAllString(s, "")
	s = bracketTagPattern.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// AlbumCoverRequest updates an album's cover image from a remote URL or a data URL (base64).
type AlbumCoverRequest struct {
	TrackID string `json:"trackId"`
	URL     string `json:"url,omitempty"`
	DataURL string `json:"dataUrl,omitempty"`
}

// AlbumCoverResult describes the saved cover file.
type AlbumCoverResult struct {
	Path  string `json:"path"`
	Cover string `json:"cover"`
}

// SaveAlbumCover downloads or decodes a cover image, saves it into the album directory
// (cover.jpg / cover.png / cover.webp), and records <cover> in album.nfo.
func (s *Service) SaveAlbumCover(ctx context.Context, account int, req AlbumCoverRequest) (AlbumCoverResult, error) {
	if strings.TrimSpace(req.TrackID) == "" {
		return AlbumCoverResult{}, errors.New("缺少曲目编号")
	}
	t, err := s.editTarget(ctx, req.TrackID, true)
	if err != nil {
		return AlbumCoverResult{}, err
	}

	var raw []byte
	switch {
	case strings.TrimSpace(req.DataURL) != "":
		raw, err = decodeImageDataURL(req.DataURL)
	case strings.TrimSpace(req.URL) != "":
		raw, err = downloadCoverImage(ctx, req.URL)
	default:
		return AlbumCoverResult{}, errors.New("请提供封面图片链接或本地图片")
	}
	if err != nil {
		return AlbumCoverResult{}, err
	}
	if len(raw) == 0 || len(raw) > maxCoverSize {
		return AlbumCoverResult{}, errors.New("封面图片为空或超过 10 MB 限制")
	}

	mime := http.DetectContentType(raw)
	var ext string
	switch mime {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		return AlbumCoverResult{}, errors.New("仅支持 JPG、PNG 或 WebP 格式的封面图片")
	}

	coverFileName := "cover" + ext
	coverRel := path.Join(path.Dir(t.audio.row.Path), coverFileName)

	s.editMu.Lock()
	err = s.writeAlbumCover(ctx, account, t, coverRel, coverFileName, raw)
	s.editMu.Unlock()
	if err != nil {
		return AlbumCoverResult{}, err
	}
	return AlbumCoverResult{
		Path:  t.audio.bucket.Name + coverRel,
		Cover: coverFileName,
	}, nil
}

func decodeImageDataURL(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	idx := strings.Index(raw, ",")
	if idx <= 0 || !strings.HasPrefix(raw[:idx], "data:image/") || !strings.Contains(raw[:idx], ";base64") {
		return nil, errors.New("无效的图片数据格式")
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw[idx+1:]))
	if err != nil {
		return nil, errors.New("无法解码封面图片")
	}
	return decoded, nil
}

func downloadCoverImage(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("无效的封面图片链接")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Fily/1.0")
	client := scraper.NewHTTPClient(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("下载封面失败：" + err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("下载封面失败：远端返回 " + resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCoverSize {
		return nil, errors.New("封面图片超过 10 MB 限制")
	}
	return data, nil
}

func (s *Service) writeAlbumCover(ctx context.Context, account int, t *editTarget, coverRel, coverFileName string, content []byte) error {
	a := t.audio
	dirDisk := filepath.Dir(a.path)
	coverPath := filepath.Join(dirDisk, coverFileName)

	var exists bool
	var prevInfo os.FileInfo
	var prevChecksum []byte
	var prevRow *db.File

	info, err := os.Lstat(coverPath)
	if errors.Is(err, os.ErrNotExist) {
		dirInfo, statErr := os.Stat(dirDisk)
		if statErr != nil {
			return statErr
		}
		if dirInfo.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
	} else if err != nil {
		return err
	} else {
		if !info.Mode().IsRegular() || info.Size() > maxCoverSize {
			return errors.New("现有封面文件无效")
		}
		if info.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		resolved, e := safePath(a.bucket.Location, coverRel)
		if e != nil || resolved != coverPath {
			return errors.New("不支持符号链接来源")
		}
		f, e := fs.OpenFileVersion(coverPath, info)
		if e != nil {
			return e
		}
		single := fs.SingleLink(f)
		f.Close()
		if !single {
			return errors.New("无法安全替换有多个硬链接的文件")
		}
		prevChecksum, e = fs.HashFileVersion(coverPath, info)
		if e != nil {
			return e
		}
		exists = true
		prevInfo = info
		prevRow, _ = s.database.GetFile(a.bucket.ID, coverRel)
	}

	stage, err := fs.StageEdit(a.bucket, path.Ext(coverFileName))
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
		if err = fs.CopyEditAttributes(coverPath, prevInfo, stage); err != nil {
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
	if !next.Mode().IsRegular() {
		return fs.ErrFileChanging
	}
	sum, err := fs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}

	s.indexMu.Lock()
	check := func() error {
		if ok, e := s.store.InLibrary(a.row.ID); e != nil || !ok {
			return errors.New("音乐来源或文件已变化")
		}
		current, e := s.file(a.row.ID)
		if e != nil || current.path != a.path || current.version != a.version || !os.SameFile(current.info, a.info) {
			return fs.ErrFileChanging
		}
		return fs.CheckFileVersion(temp, next)
	}
	if exists {
		err = fs.PublishEdit(ctx, a.bucket, coverPath, prevInfo, prevChecksum, temp, check)
	} else {
		err = fs.PublishNewEdit(ctx, a.bucket, coverPath, temp, check)
	}
	s.indexMu.Unlock()

	if audit.Enabled() {
		action := "modify"
		if !exists {
			action = "create"
		}
		event := audit.Event{
			Actor:    audit.Actor{Source: "music", AccountID: account},
			Action:   action,
			Bucket:   a.bucket.Name,
			BucketID: a.bucket.ID,
			Path:     coverRel,
		}
		if prevInfo != nil {
			event.Before = audit.Snapshot(prevInfo)
			if prevRow != nil {
				event.Before.FileID = prevRow.ID
			}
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
	evType := db.FileEventModified
	if !exists {
		evType = db.FileEventCreated
	}
	modTime := next.ModTime().UTC()
	if recErr := s.database.RecordFileEvents(db.FileEvent{
		Type:     evType,
		Source:   db.FileEventSourceMusic,
		BucketID: a.bucket.ID,
		Bucket:   a.bucket.Name,
		Path:     coverRel,
		Size:     next.Size(),
		ModTime:  &modTime,
		Checksum: hex.EncodeToString(sum),
	}); recErr != nil {
		log.Error("record file event: ", recErr)
	}

	// Record <cover> in album.nfo so it takes precedence over embedded audio artwork.
	nextNFO := t.nfo.clone()
	nameCopy := coverFileName
	nextNFO.Cover = &nameCopy
	encoded, err := encodeMusicNFO(nextNFO)
	if err != nil {
		return err
	}
	nfoStage, err := fs.StageEdit(a.bucket, ".nfo")
	if err != nil {
		return err
	}
	nfoTemp := nfoStage.Name()
	defer os.Remove(nfoTemp)
	defer nfoStage.Close()
	if _, err = nfoStage.Write(encoded); err != nil {
		return err
	}
	if t.nfoExists {
		if err = fs.CopyEditAttributes(t.nfoPath, t.nfoInfo, nfoStage); err != nil {
			return err
		}
	} else {
		if err = nfoStage.Chmod(0644); err != nil {
			return err
		}
	}
	if err = nfoStage.Sync(); err != nil {
		return err
	}
	if err = nfoStage.Close(); err != nil {
		return err
	}
	nfoNext, err := os.Lstat(nfoTemp)
	if err != nil {
		return err
	}
	nfoSum, err := fs.HashFileVersion(nfoTemp, nfoNext)
	if err != nil {
		return err
	}
	s.indexMu.Lock()
	nfoCheck := func() error {
		return fs.CheckFileVersion(nfoTemp, nfoNext)
	}
	if t.nfoExists {
		err = fs.PublishEdit(ctx, a.bucket, t.nfoPath, t.nfoInfo, t.nfoChecksum, nfoTemp, nfoCheck)
	} else {
		err = fs.PublishNewEdit(ctx, a.bucket, t.nfoPath, nfoTemp, nfoCheck)
	}
	s.indexMu.Unlock()
	if err != nil {
		return err
	}
	t.nfoExists = true
	t.nfoInfo, t.nfoChecksum, t.nfo, t.nfoRaw = nfoNext, nfoSum, nextNFO, encoded
	if _, refErr := s.refreshEdit(t); refErr != nil {
		s.BucketChanged(a.bucket.ID, []string{a.row.Path}, fs.PathChanges{})
	}
	return nil
}
