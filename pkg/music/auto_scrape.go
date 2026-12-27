package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	AutoScrapeTask = "autoScrapeMusic"

	ScrapeStatusMatched   = "matched"
	ScrapeStatusAmbiguous = "ambiguous"
	ScrapeStatusUnmatched = "unmatched"
	ScrapeStatusFailed    = "failed"
	ScrapeStatusLocked    = "locked"

	maxAutoScrapeAttempts = 3
)

// ScrapeQueueSummary summarizes the music auto-scrape review queue.
type ScrapeQueueSummary struct {
	Ambiguous int  `json:"ambiguous"`
	Unmatched int  `json:"unmatched"`
	Failed    int  `json:"failed"`
	Running   bool `json:"running"`
	Enabled   bool `json:"enabled"`
}

// ScrapeReviewItem represents a music track waiting for user confirmation or retry.
type ScrapeReviewItem struct {
	Track      Track               `json:"track"`
	Status     string              `json:"status"`
	Error      string              `json:"error,omitempty"`
	Candidates []scraper.Candidate `json:"candidates,omitempty"`
	UpdatedAt  string              `json:"updatedAt,omitempty"`
}

// ScrapeQueueResponse is returned by GET /api/music/scrape/queue.
type ScrapeQueueResponse struct {
	Summary ScrapeQueueSummary `json:"summary"`
	Items   []ScrapeReviewItem `json:"items"`
}

// TriggerAutoScrapeRequest triggers an incremental ("missing") or retry ("retry") pass.
type TriggerAutoScrapeRequest struct {
	Mode string `json:"mode,omitempty"`
}

// ConfirmScrapeCandidateRequest confirms a cached candidate for a track.
type ConfirmScrapeCandidateRequest struct {
	ProviderID string `json:"providerId"`
	ID         string `json:"id"`
}

// SetAutoScrape configures whether automatic incremental scraping is enabled for music.
func (s *Service) SetAutoScrape(enabled bool) {
	s.autoMu.Lock()
	s.autoScrape = enabled
	s.autoMu.Unlock()
	if enabled {
		s.wakeAutoScrape()
	}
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
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-s.autoWake:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		s.runAutoScrapePass(ctx)
	}
}

func (s *Service) runAutoScrapePass(ctx context.Context) {
	s.autoMu.Lock()
	enabled := s.autoScrape
	forced := s.autoForced
	pace := s.autoPace
	s.autoForced = false
	if !enabled && !forced {
		s.autoMu.Unlock()
		return
	}
	s.autoRunning = true
	s.autoMu.Unlock()

	defer func() {
		s.autoMu.Lock()
		s.autoRunning = false
		s.autoMu.Unlock()
	}()

	if len(s.scraperRegistry().Searchers(scraper.KindTrack, nil)) == 0 {
		return
	}

	lib, err := s.Library(ctx)
	if err != nil || len(lib.Tracks) == 0 {
		return
	}
	states, err := s.store.LoadScrapeStates(ctx)
	if err != nil {
		return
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

	for _, tr := range lib.Tracks {
		if ctx.Err() != nil {
			break
		}
		if !trackNeedsAutoScrape(tr) {
			continue
		}
		fp := trackFingerprint(tr)
		if !shouldAutoScrapeTrack(states[tr.ID], fp, now) {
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

		status := s.autoScrapeTrack(ctx, tr, fp, states[tr.ID].Attempts)
		switch status {
		case ScrapeStatusMatched:
			matched++
		case ScrapeStatusAmbiguous:
			ambiguous++
		case ScrapeStatusUnmatched:
			unmatched++
		case ScrapeStatusFailed:
			failed++
		}
	}

	if run != nil && s.database != nil {
		run.Summary = fmt.Sprintf("音乐自动刮削完成：命中 %d，待确认 %d，未匹配 %d，失败 %d。", matched, ambiguous, unmatched, failed)
		if failed > 0 || ambiguous > 0 {
			run.Status = db.TaskWarning
		}
		s.database.FinishTask(*run, "")
	}
}

func trackNeedsAutoScrape(tr Track) bool {
	if tr.Offline {
		return false
	}
	return tr.GeneratedTitle || strings.TrimSpace(tr.Artist) == "" || strings.TrimSpace(tr.Album) == "" || !tr.Cover
}

func trackFingerprint(tr Track) string {
	raw := fmt.Sprintf("%s|%s|%s|%s|%s|%v",
		tr.Path, cleanSearchTitle(tr.Title), strings.TrimSpace(tr.Artist),
		strings.TrimSpace(tr.Album), strings.TrimSpace(tr.Year), tr.Cover)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func shouldAutoScrapeTrack(st db.MusicScrapeState, fp string, now time.Time) bool {
	if st.TrackID == "" {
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

func (s *Service) autoScrapeTrack(ctx context.Context, tr Track, fp string, prevAttempts int) string {
	cleanTitle := cleanSearchTitle(tr.Title)
	if cleanTitle == "" {
		_ = s.saveMusicScrapeState(ctx, tr.ID, ScrapeStatusUnmatched, fp, nil, "无法识别曲名", 0, "")
		return ScrapeStatusUnmatched
	}

	searchRes, err := s.ScrapeSearch(ctx, ScrapeSearchRequest{
		TrackID: tr.ID,
		Kind:    scraper.KindTrack,
		Title:   cleanTitle,
		Artist:  tr.Artist,
		Album:   tr.Album,
	})
	if err != nil {
		s.recordMusicScrapeFailure(ctx, tr.ID, fp, prevAttempts, err.Error())
		return ScrapeStatusFailed
	}
	if len(searchRes.Candidates) == 0 && len(searchRes.Errors) > 0 {
		var firstErr string
		for _, msg := range searchRes.Errors {
			firstErr = msg
			break
		}
		s.recordMusicScrapeFailure(ctx, tr.ID, fp, prevAttempts, firstErr)
		return ScrapeStatusFailed
	}

	outcome := scraper.ScoreMusicCandidates(cleanTitle, tr.Artist, tr.Album, searchRes.Candidates)
	switch outcome.Decision {
	case scraper.MatchMatched:
		best := outcome.Best
		if err := s.applyCandidateToTrack(ctx, 0, tr.ID, best.ProviderID, best.ID, best.ExternalIDs, ScrapeStatusMatched, fp); err != nil {
			s.recordMusicScrapeFailure(ctx, tr.ID, fp, prevAttempts, err.Error())
			return ScrapeStatusFailed
		}
		return ScrapeStatusMatched

	case scraper.MatchAmbiguous:
		_ = s.saveMusicScrapeState(ctx, tr.ID, ScrapeStatusAmbiguous, fp, outcome.Candidates, "", 0, "")
		return ScrapeStatusAmbiguous

	default:
		_ = s.saveMusicScrapeState(ctx, tr.ID, ScrapeStatusUnmatched, fp, nil, "", 0, "")
		return ScrapeStatusUnmatched
	}
}

func (s *Service) applyCandidateToTrack(
	ctx context.Context,
	account int,
	trackID, providerID, candID string,
	extIDs scraper.ExternalIDs,
	stateStatus, fp string,
) error {
	meta, err := s.ScrapeFetch(ctx, ScrapeFetchRequest{
		ProviderID:  providerID,
		ID:          candID,
		Kind:        scraper.KindTrack,
		ExternalIDs: extIDs,
	})
	if err != nil {
		return err
	}

	previews := s.PreviewMetadata(ctx, account, []string{trackID}, false)
	if len(previews) == 0 {
		return errors.New("无法读取曲目编辑信息")
	}
	if previews[0].Error != "" {
		return errors.New(previews[0].Error)
	}
	preview := previews[0]

	changes := tagChanges{}
	setIfPresent := func(field, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		if _, allowed := preview.Values[field]; !allowed {
			return
		}
		if preview.Values[field] != val {
			v := val
			changes[field] = &v
		}
	}
	setIfPresent("title", meta.Title)
	setIfPresent("artist", meta.Artist)
	setIfPresent("album", meta.Album)
	setIfPresent("albumArtist", meta.AlbumArtist)
	setIfPresent("year", meta.Year)
	if len(meta.Genres) > 0 {
		setIfPresent("genre", meta.Genres[0])
	}

	if len(changes) > 0 {
		results := s.ApplyMetadata(ctx, account, []EditItem{{
			TrackID: trackID,
			Base:    preview.Base,
			Changes: changes,
		}})
		if len(results) > 0 && results[0].Error != "" {
			return errors.New(results[0].Error)
		}
	}

	// Download cover artwork if available.
	for _, art := range meta.Artworks {
		if u := strings.TrimSpace(art.URL); u != "" {
			_, _ = s.SaveAlbumCover(ctx, account, AlbumCoverRequest{
				TrackID: trackID,
				URL:     u,
			})
			break
		}
	}

	return s.saveMusicScrapeState(ctx, trackID, stateStatus, fp, nil, "", 0, "")
}

func (s *Service) recordMusicScrapeFailure(ctx context.Context, trackID, fp string, prevAttempts int, msg string) {
	attempts := prevAttempts + 1
	backoff := 5 * time.Minute
	if attempts == 2 {
		backoff = 30 * time.Minute
	} else if attempts >= 3 {
		backoff = 2 * time.Hour
	}
	retryAfter := time.Now().UTC().Add(backoff).Format(time.RFC3339)
	if err := s.saveMusicScrapeState(ctx, trackID, ScrapeStatusFailed, fp, nil, msg, attempts, retryAfter); err != nil {
		log.Error("save music scrape failure state: ", err)
	}
}

func (s *Service) saveMusicScrapeState(
	ctx context.Context,
	trackID, status, fp string,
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
	return s.store.UpsertScrapeState(ctx, db.MusicScrapeState{
		TrackID:     trackID,
		Status:      status,
		Fingerprint: fp,
		Candidates:  candJSON,
		Error:       errMsg,
		Attempts:    attempts,
		RetryAfter:  retryAfter,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	})
}

// ScrapeQueue returns music tracks waiting for user confirmation or retry.
func (s *Service) ScrapeQueue(ctx context.Context) (ScrapeQueueResponse, error) {
	s.autoMu.Lock()
	enabled := s.autoScrape
	running := s.autoRunning
	s.autoMu.Unlock()

	res := ScrapeQueueResponse{
		Summary: ScrapeQueueSummary{Running: running, Enabled: enabled},
		Items:   []ScrapeReviewItem{},
	}

	states, err := s.store.LoadScrapeStates(ctx)
	if err != nil {
		return res, err
	}
	if len(states) == 0 {
		return res, nil
	}
	lib, err := s.Library(ctx)
	if err != nil {
		return res, err
	}
	byID := make(map[string]Track, len(lib.Tracks))
	for _, tr := range lib.Tracks {
		byID[tr.ID] = tr
	}

	for _, st := range states {
		if st.Status != ScrapeStatusAmbiguous && st.Status != ScrapeStatusUnmatched && st.Status != ScrapeStatusFailed {
			continue
		}
		tr, ok := byID[st.TrackID]
		if !ok {
			continue
		}
		entry := ScrapeReviewItem{
			Track:     tr,
			Status:    st.Status,
			Error:     st.Error,
			UpdatedAt: st.UpdatedAt,
		}
		if st.Candidates != "" {
			var cands []scraper.Candidate
			if json.Unmarshal([]byte(st.Candidates), &cands) == nil {
				entry.Candidates = cands
			}
		}
		switch st.Status {
		case ScrapeStatusAmbiguous:
			res.Summary.Ambiguous++
		case ScrapeStatusUnmatched:
			res.Summary.Unmatched++
		case ScrapeStatusFailed:
			res.Summary.Failed++
		}
		res.Items = append(res.Items, entry)
	}
	return res, nil
}

// TriggerAutoScrape kicks off an incremental ("missing") or retry ("retry") pass.
func (s *Service) TriggerAutoScrape(ctx context.Context, mode string) error {
	if strings.EqualFold(strings.TrimSpace(mode), "retry") {
		if err := s.store.ClearRetryableScrapeStates(ctx); err != nil {
			return err
		}
	}
	s.autoMu.Lock()
	s.autoForced = true
	s.autoMu.Unlock()
	s.wakeAutoScrape()
	return nil
}

// ConfirmScrapeCandidate applies a user-selected candidate from the ambiguous review queue.
func (s *Service) ConfirmScrapeCandidate(ctx context.Context, account int, trackID string, req ConfirmScrapeCandidateRequest) error {
	if strings.TrimSpace(trackID) == "" || strings.TrimSpace(req.ProviderID) == "" || strings.TrimSpace(req.ID) == "" {
		return errors.New("缺少曲目或候选条目信息")
	}
	return s.applyCandidateToTrack(ctx, account, trackID, req.ProviderID, req.ID, nil, ScrapeStatusLocked, "")
}

// DismissScrapeReview removes a track from the review queue and locks it against auto-scraping.
func (s *Service) DismissScrapeReview(ctx context.Context, trackID string) error {
	if strings.TrimSpace(trackID) == "" {
		return errors.New("缺少曲目编号")
	}
	return s.saveMusicScrapeState(ctx, trackID, ScrapeStatusLocked, "", nil, "", 0, "")
}
