package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	AutoScrapeTask = "autoScrapeMedia"

	ScrapeStatusMatched   = "matched"
	ScrapeStatusAmbiguous = "ambiguous"
	ScrapeStatusUnmatched = "unmatched"
	ScrapeStatusFailed    = "failed"
	ScrapeStatusLocked    = "locked"

	maxAutoScrapeAttempts = 3
)

// ScrapeQueueSummary summarizes the media auto-scrape review queue.
type ScrapeQueueSummary struct {
	Ambiguous int  `json:"ambiguous"`
	Unmatched int  `json:"unmatched"`
	Failed    int  `json:"failed"`
	Matched   int  `json:"matched"`
	Running   bool `json:"running"`
	Enabled   bool `json:"enabled"`
}

// ScrapeQueueQuery controls filtering and pagination for GET /api/media/scrape/queue.
type ScrapeQueueQuery struct {
	Tab         string
	Query       string
	Limit       int
	Offset      int
	SummaryOnly bool
}

// ScrapeReviewItem represents a media item that needs user confirmation or retry.
type ScrapeReviewItem struct {
	Item        Item                `json:"item"`
	Show        *Item               `json:"show,omitempty"`
	Status      string              `json:"status"`
	Error       string              `json:"error,omitempty"`
	Attempts    int                 `json:"attempts,omitempty"`
	MaxAttempts int                 `json:"maxAttempts,omitempty"`
	RetryAfter  string              `json:"retryAfter,omitempty"`
	Candidates  []scraper.Candidate `json:"candidates,omitempty"`
	UpdatedAt   string              `json:"updatedAt,omitempty"`
}

// ScrapeQueueResponse is returned by GET /api/media/scrape/queue.
type ScrapeQueueResponse struct {
	Summary ScrapeQueueSummary `json:"summary"`
	Items   []ScrapeReviewItem `json:"items"`
	Total   int                `json:"total"`
	Offset  int                `json:"offset"`
	Limit   int                `json:"limit"`
}

// TriggerAutoScrapeRequest triggers an incremental or retry auto-scrape pass.
type TriggerAutoScrapeRequest struct {
	Mode string `json:"mode,omitempty"` // "missing" (default) or "retry"
}

// ConfirmScrapeCandidateRequest confirms a candidate from the ambiguous review queue.
type ConfirmScrapeCandidateRequest struct {
	ProviderID string `json:"providerId"`
	ID         string `json:"id"`
	Language   string `json:"language,omitempty"`
}

type scrapeStateRow struct {
	ItemID     string
	Status     string
	Fingerprint string
	Candidates string
	Error      string
	Attempts   int
	RetryAfter string
	UpdatedAt  string
}

// SetAutoScrape configures whether automatic incremental scraping is enabled for media.
func (s *Service) SetAutoScrape(enabled bool, language string) {
	s.mu.Lock()
	s.autoScrape = enabled
	if strings.TrimSpace(language) != "" {
		s.autoLanguage = strings.TrimSpace(language)
	}
	s.mu.Unlock()
	if enabled {
		s.wakeAutoScrape()
	}
}

func (s *Service) autoScrapeConfig() (enabled bool, language string, pace time.Duration) {
	s.mu.Lock()
	enabled = s.autoScrape
	language = s.autoLanguage
	pace = s.autoPace
	s.mu.Unlock()
	if language == "" {
		language = "zh-CN"
	}
	return enabled, language, pace
}

func (s *Service) wakeAutoScrape() {
	if s.autoWake == nil {
		return
	}
	select {
	case s.autoWake <- struct{}{}:
	default:
	}
}

func (s *Service) autoScrapeLoop(ctx context.Context) {
	defer close(s.autoDone)
	var retryTimer *time.Timer
	var retryC <-chan time.Time
	stopTimer := func() {
		if retryTimer != nil {
			if !retryTimer.Stop() {
				select {
				case <-retryTimer.C:
				default:
				}
			}
			retryTimer = nil
			retryC = nil
		}
	}
	defer stopTimer()

	scheduleNextRetry := func() {
		stopTimer()
		enabled, _, _ := s.autoScrapeConfig()
		if !enabled || s.db == nil {
			return
		}
		var raw string
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(retry_after),'') FROM scrape_state WHERE status='failed' AND attempts < ? AND retry_after <> ''`, maxAutoScrapeAttempts).Scan(&raw); err != nil || raw == "" {
			return
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return
		}
		wait := time.Until(t)
		if wait < 5*time.Second {
			wait = 5 * time.Second
		}
		retryTimer = time.NewTimer(wait)
		retryC = retryTimer.C
	}

	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-s.autoWake:
		case <-retryC:
		}
		stopTimer()
		// Small debounce so rapid scan commits coalesce into one pass.
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
		s.runAutoScrapePass(ctx)
		scheduleNextRetry()
	}
}

func (s *Service) hasVideoSearcher() bool {
	reg := s.scraperRegistry()
	for _, kind := range []scraper.Kind{scraper.KindMovie, scraper.KindShow} {
		for _, p := range reg.Searchers(kind, nil) {
			if cc, ok := p.(configurableCheck); ok && !cc.Configured() {
				continue
			}
			return true
		}
	}
	return false
}

func (s *Service) runAutoScrapePass(ctx context.Context) {
	enabled, language, pace := s.autoScrapeConfig()
	s.mu.Lock()
	forced := s.autoForced
	s.autoForced = false
	if !enabled && !forced {
		s.mu.Unlock()
		return
	}
	s.autoRunning = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.autoRunning = false
		s.mu.Unlock()
	}()

	if !s.hasVideoSearcher() {
		return
	}

	items, err := s.items(`SELECT data FROM items WHERE kind IN ('movie','show','episode') ORDER BY CASE kind WHEN 'show' THEN 0 WHEN 'movie' THEN 1 ELSE 2 END, added_at DESC, id`)
	if err != nil || len(items) == 0 {
		return
	}
	states, err := s.loadScrapeStates()
	if err != nil {
		return
	}
	sources := map[int]Source{}
	if srcs, sErr := s.Sources(); sErr == nil {
		for _, src := range srcs {
			sources[src.ID] = src
		}
	}
	showsByID := map[string]Item{}
	for _, it := range items {
		if it.Kind == "show" {
			showsByID[it.ID] = it
		}
	}

	now := time.Now().UTC()
	var matched, ambiguous, unmatched, failed, processed int
	var run *db.TaskRun

	ensureRun := func() {
		if run == nil {
			r := db.NewTaskRun(AutoScrapeTask)
			run = &r
		}
	}

	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		if it.NFO != "" {
			continue
		}
		src := sources[it.SourceID]
		if src.State == "offline" {
			continue
		}

		// Incremental episode fast-path: if parent show already has a provider ID, fetch episode directly.
		if it.Kind == "episode" {
			if it.Season < 0 || it.Episode < 0 || it.ShowID == "" {
				continue
			}
			show, ok := showsByID[it.ShowID]
			if !ok {
				continue
			}
			provID, provItemID := resolveShowProviderID(s.scraperRegistry(), show.ExternalIDs)
			if provID == "" || provItemID == "" {
				continue
			}
			fp := mediaFingerprint(it.Kind, it.Path, ParsedMedia{
				Title:       provID + ":" + provItemID,
				Season:      it.Season,
				Episode:     it.Episode,
				ExternalIDs: show.ExternalIDs,
			}, language)
			if !shouldAutoScrape(states[it.ID], fp, now) {
				continue
			}
			ensureRun()
			processed++
			if pace > 0 && processed > 1 {
				select {
				case <-ctx.Done():
					break
				case <-time.After(pace):
				}
			}
			if okEp, errEp := s.autoScrapeEpisode(ctx, it, provID, provItemID, language, fp, states[it.ID].Attempts); errEp != nil {
				failed++
			} else if okEp {
				matched++
			} else {
				unmatched++
			}
			continue
		}

		// Movie or Show
		parsed := ParseItemForScrape(it, nil, src)
		fp := mediaFingerprint(it.Kind, it.Path, parsed, language)
		if !shouldAutoScrape(states[it.ID], fp, now) {
			continue
		}
		if parsed.Title == "" && len(parsed.ExternalIDs) == 0 {
			_ = s.upsertScrapeState(ctx, it.ID, ScrapeStatusUnmatched, fp, nil, "无法从文件名识别标题", 0, "")
			continue
		}

		ensureRun()
		processed++
		if pace > 0 && processed > 1 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(pace):
			}
		}

		status, updatedShow := s.autoScrapeMovieOrShow(ctx, it, parsed, language, fp, states[it.ID].Attempts)
		switch status {
		case ScrapeStatusMatched:
			matched++
			if updatedShow != nil && updatedShow.Kind == "show" {
				showsByID[updatedShow.ID] = *updatedShow
			}
		case ScrapeStatusAmbiguous:
			ambiguous++
		case ScrapeStatusUnmatched:
			unmatched++
		case ScrapeStatusFailed:
			failed++
		}
	}

	if run != nil && s.buckets != nil {
		run.Summary = fmt.Sprintf("自动刮削完成：命中 %d，待确认 %d，未匹配 %d，失败 %d。", matched, ambiguous, unmatched, failed)
		if failed > 0 || ambiguous > 0 {
			run.Status = db.TaskWarning
		}
		s.buckets.FinishTask(*run, "")
	}
}

func (s *Service) autoScrapeMovieOrShow(
	ctx context.Context,
	it Item,
	parsed ParsedMedia,
	language, fp string,
	prevAttempts int,
) (string, *Item) {
	searchReq := ScrapeSearchRequest{
		ItemID:      it.ID,
		Kind:        scraper.Kind(it.Kind),
		Language:    language,
		ExternalIDs: scraper.ExternalIDs(parsed.ExternalIDs),
	}
	// If filename embeds a direct provider ID, prefer exact lookup.
	if len(parsed.ExternalIDs) == 0 {
		searchReq.Title = parsed.Title
		searchReq.Year = parsed.Year
	}

	searchRes, err := s.ScrapeSearch(ctx, searchReq)
	if err != nil {
		s.recordAutoScrapeFailure(ctx, it.ID, fp, prevAttempts, err.Error())
		return ScrapeStatusFailed, nil
	}
	if len(searchRes.Candidates) == 0 && len(searchRes.Errors) > 0 {
		// Transient provider error (e.g. network / rate limit).
		var firstErr string
		for _, msg := range searchRes.Errors {
			firstErr = msg
			break
		}
		s.recordAutoScrapeFailure(ctx, it.ID, fp, prevAttempts, firstErr)
		return ScrapeStatusFailed, nil
	}

	outcome := scraper.ScoreVideoCandidates(parsed.Title, parsed.AlternateTitle, parsed.Year, scraper.ExternalIDs(parsed.ExternalIDs), searchRes.Candidates)
	switch outcome.Decision {
	case scraper.MatchMatched:
		best := outcome.Best
		meta, fErr := s.ScrapeFetch(ctx, ScrapeFetchRequest{
			ProviderID:  best.ProviderID,
			ID:          best.ID,
			Kind:        scraper.Kind(it.Kind),
			Language:    language,
			ExternalIDs: best.ExternalIDs,
		})
		if fErr != nil {
			s.recordAutoScrapeFailure(ctx, it.ID, fp, prevAttempts, fErr.Error())
			return ScrapeStatusFailed, nil
		}
		applyReq := buildApplyRequestFromVideoMeta(meta, it, best.ProviderID, best.ID, language)
		applyRes, aErr := s.applyScrapeInternal(ctx, 0, it.ID, applyReq, ScrapeStatusMatched, fp)
		if aErr != nil {
			s.recordAutoScrapeFailure(ctx, it.ID, fp, prevAttempts, aErr.Error())
			return ScrapeStatusFailed, nil
		}
		return ScrapeStatusMatched, &applyRes.Detail.Item

	case scraper.MatchAmbiguous:
		_ = s.upsertScrapeState(ctx, it.ID, ScrapeStatusAmbiguous, fp, outcome.Candidates, "", 0, "")
		return ScrapeStatusAmbiguous, nil

	default:
		_ = s.upsertScrapeState(ctx, it.ID, ScrapeStatusUnmatched, fp, nil, "", 0, "")
		return ScrapeStatusUnmatched, nil
	}
}

func (s *Service) autoScrapeEpisode(
	ctx context.Context,
	ep Item,
	providerID, providerItemID, language, fp string,
	prevAttempts int,
) (bool, error) {
	sn, en := ep.Season, ep.Episode
	meta, err := s.ScrapeFetch(ctx, ScrapeFetchRequest{
		ProviderID: providerID,
		ID:         providerItemID,
		Kind:       scraper.KindEpisode,
		Language:   language,
		Season:     &sn,
		Episode:    &en,
	})
	if err != nil {
		if errors.Is(err, scraper.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "not found") {
			_ = s.upsertScrapeState(ctx, ep.ID, ScrapeStatusUnmatched, fp, nil, "", 0, "")
			return false, nil
		}
		s.recordAutoScrapeFailure(ctx, ep.ID, fp, prevAttempts, err.Error())
		return false, err
	}
	applyReq := buildApplyRequestFromVideoMeta(meta, ep, providerID, providerItemID, language)
	if _, aErr := s.applyScrapeInternal(ctx, 0, ep.ID, applyReq, ScrapeStatusMatched, fp); aErr != nil {
		s.recordAutoScrapeFailure(ctx, ep.ID, fp, prevAttempts, aErr.Error())
		return false, aErr
	}
	return true, nil
}

func buildApplyRequestFromVideoMeta(meta *scraper.VideoMetadata, it Item, providerID, providerItemID, language string) ApplyScrapeRequest {
	actors := make([]Actor, 0, len(meta.Actors))
	for _, a := range meta.Actors {
		actors = append(actors, Actor{Name: a.Name, Role: a.Role})
	}
	posterType := scraper.ArtworkPoster
	if it.Kind == "episode" {
		posterType = scraper.ArtworkThumb
	}
	posterURL := firstArtworkURL(meta.Artworks, posterType, scraper.ArtworkPoster)
	backdropURL := firstArtworkURL(meta.Artworks, scraper.ArtworkBackdrop)
	return ApplyScrapeRequest{
		Title:           first(meta.Title, it.Title),
		Original:        meta.OriginalTitle,
		Year:            meta.Year,
		Plot:            meta.Plot,
		Rating:          meta.Rating,
		Aired:           meta.Aired,
		Genres:          meta.Genres,
		Directors:       meta.Directors,
		Actors:          actors,
		ExternalIDs:     meta.ExternalIDs,
		PosterURL:       posterURL,
		BackdropURL:     backdropURL,
		DownloadArtwork: true,
		ScrapeEpisodes:  it.Kind == "show",
		ProviderID:      providerID,
		ProviderItemID:  providerItemID,
		Language:        language,
	}
}

func resolveShowProviderID(reg *scraper.Registry, extIDs map[string]string) (providerID, itemID string) {
	if len(extIDs) == 0 || reg == nil {
		return "", ""
	}
	for _, pid := range []string{"tmdb", "tvmaze"} {
		if id := strings.TrimSpace(extIDs[pid]); id != "" {
			if p, err := reg.Get(pid); err == nil {
				if cc, ok := p.(configurableCheck); !ok || cc.Configured() {
					return pid, id
				}
			}
		}
	}
	return "", ""
}

func shouldAutoScrape(st scrapeStateRow, fp string, now time.Time) bool {
	if st.ItemID == "" {
		return true
	}
	if st.Status == ScrapeStatusLocked {
		return false
	}
	if st.Fingerprint != fp {
		return true
	}
	switch st.Status {
	case ScrapeStatusMatched, ScrapeStatusAmbiguous, ScrapeStatusUnmatched:
		return false
	case ScrapeStatusFailed:
		if st.Attempts >= maxAutoScrapeAttempts {
			return false
		}
		if st.RetryAfter != "" {
			if t, err := time.Parse(time.RFC3339, st.RetryAfter); err == nil && now.Before(t) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func mediaFingerprint(kind, relPath string, parsed ParsedMedia, language string) string {
	var extParts []string
	for k, v := range parsed.ExternalIDs {
		extParts = append(extParts, k+"="+v)
	}
	sort.Strings(extParts)
	raw := fmt.Sprintf("%s|%s|%s|%s|%d|%d|%d|%s|%s",
		kind, relPath, parsed.Title, parsed.AlternateTitle, parsed.Year,
		parsed.Season, parsed.Episode, strings.Join(extParts, ","), language)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func (s *Service) recordAutoScrapeFailure(ctx context.Context, itemID, fp string, prevAttempts int, msg string) {
	attempts := prevAttempts + 1
	backoff := 5 * time.Minute
	if attempts == 2 {
		backoff = 30 * time.Minute
	} else if attempts >= 3 {
		backoff = 2 * time.Hour
	}
	retryAfter := time.Now().UTC().Add(backoff).Format(time.RFC3339)
	if err := s.upsertScrapeState(ctx, itemID, ScrapeStatusFailed, fp, nil, msg, attempts, retryAfter); err != nil {
		log.Error("save media scrape failure state: ", err)
	}
}

func (s *Service) upsertScrapeState(
	ctx context.Context,
	itemID, status, fp string,
	candidates []scraper.Candidate,
	errMsg string,
	attempts int,
	retryAfter string,
) error {
	var candJSON string
	if len(candidates) > 0 {
		if raw, err := json.Marshal(candidates); err == nil {
			candJSON = string(raw)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `INSERT INTO scrape_state(item_id,status,fingerprint,candidates,error,attempts,retry_after,updated_at)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(item_id) DO UPDATE SET status=excluded.status,fingerprint=excluded.fingerprint,
 candidates=excluded.candidates,error=excluded.error,attempts=excluded.attempts,retry_after=excluded.retry_after,updated_at=excluded.updated_at`,
		itemID, status, fp, candJSON, errMsg, attempts, retryAfter, now)
	return err
}

func (s *Service) loadScrapeStates() (map[string]scrapeStateRow, error) {
	rows, err := s.db.Query(`SELECT item_id,status,fingerprint,candidates,error,attempts,retry_after,updated_at FROM scrape_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]scrapeStateRow{}
	for rows.Next() {
		var r scrapeStateRow
		if err := rows.Scan(&r.ItemID, &r.Status, &r.Fingerprint, &r.Candidates, &r.Error, &r.Attempts, &r.RetryAfter, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out[r.ItemID] = r
	}
	return out, rows.Err()
}

// ScrapeQueue returns media items waiting for user confirmation or retry.
func (s *Service) ScrapeQueue(ctx context.Context) (ScrapeQueueResponse, error) {
	return s.ScrapeQueuePage(ctx, ScrapeQueueQuery{Limit: 200})
}

func mediaScrapeTabClause(tab string) (clause string, isMatched bool) {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "ambiguous":
		return `st.status = 'ambiguous' AND coalesce(json_extract(i.data,'$.nfo'),'') = ''`, false
	case "unmatched":
		return `st.status IN ('unmatched','failed') AND coalesce(json_extract(i.data,'$.nfo'),'') = ''`, false
	case "matched":
		return `st.status IN ('matched','locked')`, true
	default:
		return `st.status IN ('ambiguous','unmatched','failed') AND coalesce(json_extract(i.data,'$.nfo'),'') = ''`, false
	}
}

// ScrapeQueuePage returns summary counts and an optionally filtered, paginated slice of scrape queue items.
func (s *Service) ScrapeQueuePage(ctx context.Context, q ScrapeQueueQuery) (ScrapeQueueResponse, error) {
	enabled, _, _ := s.autoScrapeConfig()
	s.mu.Lock()
	running := s.autoRunning
	s.mu.Unlock()

	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	res := ScrapeQueueResponse{
		Summary: ScrapeQueueSummary{Running: running, Enabled: enabled},
		Items:   []ScrapeReviewItem{},
		Offset:  offset,
		Limit:   limit,
	}

	cRows, err := s.db.QueryContext(ctx, `SELECT st.status, COUNT(*)
 FROM scrape_state st
 JOIN items i ON i.id=st.item_id
 WHERE st.status IN ('matched','locked')
    OR coalesce(json_extract(i.data,'$.nfo'),'') = ''
 GROUP BY st.status`)
	if err != nil {
		return res, err
	}
	for cRows.Next() {
		var st string
		var cnt int
		if err := cRows.Scan(&st, &cnt); err != nil {
			cRows.Close()
			return res, err
		}
		switch st {
		case ScrapeStatusAmbiguous:
			res.Summary.Ambiguous += cnt
		case ScrapeStatusUnmatched:
			res.Summary.Unmatched += cnt
		case ScrapeStatusFailed:
			res.Summary.Failed += cnt
		case ScrapeStatusMatched, ScrapeStatusLocked:
			res.Summary.Matched += cnt
		}
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return res, err
	}
	cRows.Close()

	if q.SummaryOnly {
		res.Limit = 0
		return res, nil
	}

	where, _ := mediaScrapeTabClause(q.Tab)
	args := []any{}
	if search := strings.TrimSpace(strings.ToLower(q.Query)); search != "" {
		where += ` AND lower(i.data) LIKE ?`
		args = append(args, "%"+search+"%")
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scrape_state st JOIN items i ON i.id=st.item_id WHERE `+where, args...).Scan(&res.Total); err != nil {
		return res, err
	}
	if res.Total == 0 {
		return res, nil
	}

	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT st.status,st.candidates,st.error,st.attempts,st.retry_after,st.updated_at,i.data,COALESCE(sh.data,'')
 FROM scrape_state st
 JOIN items i ON i.id=st.item_id
 LEFT JOIN items sh ON sh.id=i.show_id AND i.show_id<>''
 WHERE `+where+`
 ORDER BY CASE st.status WHEN 'ambiguous' THEN 0 WHEN 'failed' THEN 1 ELSE 2 END, st.updated_at DESC, i.id
 LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return res, err
	}
	defer rows.Close()

	for rows.Next() {
		var status, candRaw, errMsg, retryAfter, updatedAt, itemData, showData string
		var attempts int
		if err := rows.Scan(&status, &candRaw, &errMsg, &attempts, &retryAfter, &updatedAt, &itemData, &showData); err != nil {
			return res, err
		}
		var it Item
		if err := json.Unmarshal([]byte(itemData), &it); err != nil {
			continue
		}
		entry := ScrapeReviewItem{
			Item:        it,
			Status:      status,
			Error:       errMsg,
			Attempts:    attempts,
			MaxAttempts: maxAutoScrapeAttempts,
			RetryAfter:  retryAfter,
			UpdatedAt:   updatedAt,
		}
		if showData != "" {
			var show Item
			if json.Unmarshal([]byte(showData), &show) == nil {
				entry.Show = &show
			}
		}
		if candRaw != "" {
			var cands []scraper.Candidate
			if json.Unmarshal([]byte(candRaw), &cands) == nil {
				entry.Candidates = cands
			}
		}
		res.Items = append(res.Items, entry)
	}
	return res, rows.Err()
}

// TriggerAutoScrape kicks off an incremental ("missing"), "failed", or full "retry" auto-scrape pass.
func (s *Service) TriggerAutoScrape(ctx context.Context, mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "retry":
		if _, err := s.db.ExecContext(ctx, `DELETE FROM scrape_state WHERE status IN ('failed','unmatched','ambiguous')`); err != nil {
			return err
		}
	case "failed":
		if _, err := s.db.ExecContext(ctx, `DELETE FROM scrape_state WHERE status = 'failed'`); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.autoForced = true
	s.mu.Unlock()
	s.wakeAutoScrape()
	return nil
}

// ConfirmScrapeCandidate applies a user-selected candidate from the ambiguous review queue.
func (s *Service) ConfirmScrapeCandidate(ctx context.Context, account int, itemID string, req ConfirmScrapeCandidateRequest) (ApplyScrapeResult, error) {
	item, err := s.item(itemID)
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	_, defaultLang, _ := s.autoScrapeConfig()
	lang := first(req.Language, defaultLang, "zh-CN")
	fetchReq := ScrapeFetchRequest{
		ProviderID: req.ProviderID,
		ID:         req.ID,
		Kind:       scraper.Kind(item.Kind),
		Language:   lang,
	}
	if item.Kind == "episode" && item.Season >= 0 && item.Episode >= 0 {
		sn, en := item.Season, item.Episode
		fetchReq.Season = &sn
		fetchReq.Episode = &en
	}
	meta, err := s.ScrapeFetch(ctx, fetchReq)
	if err != nil {
		return ApplyScrapeResult{}, err
	}
	applyReq := buildApplyRequestFromVideoMeta(meta, item, req.ProviderID, req.ID, lang)
	return s.applyScrapeInternal(ctx, account, itemID, applyReq, ScrapeStatusLocked, "")
}

// DismissScrapeReview removes an item from the review queue and locks it against auto-scraping.
func (s *Service) DismissScrapeReview(ctx context.Context, itemID string) error {
	if _, err := s.item(itemID); err != nil {
		return err
	}
	return s.upsertScrapeState(ctx, itemID, ScrapeStatusLocked, "", nil, "", 0, "")
}
