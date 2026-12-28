package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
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

var (
	discSubdirPattern        = regexp.MustCompile(`(?i)^(?:disc|disk|cd)[\s\-_.]*\d*$`)
	trailingDiscTagPattern   = regexp.MustCompile(`(?i)[\s\-_]*[\[(]?(?:disc|disk|cd)[\s\-_.]*\d+[\])]?\s*$`)
	trailingYearTagPattern   = regexp.MustCompile(`\s*[\[(](?:19|20)\d{2}[^)\]]*[\])]\s*$`)
	trailingUnknownYearTag   = regexp.MustCompile(`\s*[\[(]年份不详[\])]\s*$`)
	cjkBracketTitlePattern   = regexp.MustCompile(`^\s*\d*\s*【([^】]+)】`)
	leadingFolderNumPattern  = regexp.MustCompile(`^\s*\d{1,3}[\s\-_.)]+`)
)

// ScrapeQueueSummary summarizes the music auto-scrape review queue.
type ScrapeQueueSummary struct {
	Ambiguous int  `json:"ambiguous"`
	Unmatched int  `json:"unmatched"`
	Failed    int  `json:"failed"`
	Matched   int  `json:"matched"`
	Running   bool `json:"running"`
	Enabled   bool `json:"enabled"`
}

// ScrapeQueueQuery controls filtering and pagination for GET /api/music/scrape/queue.
type ScrapeQueueQuery struct {
	Tab         string
	Query       string
	Limit       int
	Offset      int
	SummaryOnly bool
}

// ScrapeReviewItem represents a music album folder (or root loose track) in the review queue.
type ScrapeReviewItem struct {
	Track       Track               `json:"track"`
	Kind        string              `json:"kind,omitempty"`
	AlbumDir    string              `json:"albumDir,omitempty"`
	AlbumTitle  string              `json:"albumTitle,omitempty"`
	Artist      string              `json:"artist,omitempty"`
	TrackCount  int                 `json:"trackCount,omitempty"`
	Status      string              `json:"status"`
	Error       string              `json:"error,omitempty"`
	Attempts    int                 `json:"attempts,omitempty"`
	MaxAttempts int                 `json:"maxAttempts,omitempty"`
	RetryAfter  string              `json:"retryAfter,omitempty"`
	Candidates  []scraper.Candidate `json:"candidates,omitempty"`
	UpdatedAt   string              `json:"updatedAt,omitempty"`
}

// ScrapeQueueDetailResponse returns local tracks and applied album metadata for a review item.
type ScrapeQueueDetailResponse struct {
	TrackID     string  `json:"trackId"`
	Kind        string  `json:"kind"`
	AlbumDir    string  `json:"albumDir"`
	AlbumTitle  string  `json:"albumTitle"`
	Artist      string  `json:"artist"`
	Year        string  `json:"year,omitempty"`
	Genre       string  `json:"genre,omitempty"`
	CoverFileID int     `json:"coverFileId,omitempty"`
	TrackCount  int     `json:"trackCount"`
	Tracks      []Track `json:"tracks"`
}

// ScrapeQueueResponse is returned by GET /api/music/scrape/queue.
type ScrapeQueueResponse struct {
	Summary ScrapeQueueSummary `json:"summary"`
	Items   []ScrapeReviewItem `json:"items"`
	Total   int                `json:"total"`
	Offset  int                `json:"offset"`
	Limit   int                `json:"limit"`
}

// TriggerAutoScrapeRequest triggers an incremental ("missing") or retry ("retry") pass.
type TriggerAutoScrapeRequest struct {
	Mode string `json:"mode,omitempty"`
}

// ConfirmScrapeCandidateRequest confirms a cached candidate for an album or track.
type ConfirmScrapeCandidateRequest struct {
	ProviderID  string              `json:"providerId"`
	ID          string              `json:"id"`
	ExternalIDs scraper.ExternalIDs `json:"externalIds,omitempty"`
}

// albumDirOf collapses multi-disc subdirectories (CD1, Disc 2, CD, etc.) into
// the owning album folder. Files directly in the bucket root return "/".
func albumDirOf(trackPath string) string {
	dir := path.Dir(trackPath)
	if dir == "" || dir == "." || dir == "/" {
		return "/"
	}
	parts := strings.Split(strings.Trim(dir, "/"), "/")
	for len(parts) > 1 {
		if discSubdirPattern.MatchString(strings.TrimSpace(parts[len(parts)-1])) {
			parts = parts[:len(parts)-1]
		} else {
			break
		}
	}
	if len(parts) == 0 {
		return "/"
	}
	return "/" + strings.Join(parts, "/")
}

func cleanAlbumTag(raw string) string {
	s := strings.TrimSpace(raw)
	s = trailingDiscTagPattern.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func cleanAlbumFolderName(folder, parentArtist string) string {
	raw := strings.TrimSpace(folder)
	if raw == "" {
		return ""
	}
	if m := cjkBracketTitlePattern.FindStringSubmatch(raw); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1])
	}
	s := bracketTagPattern.ReplaceAllString(raw, " ")
	s = trailingYearTagPattern.ReplaceAllString(s, "")
	s = trailingUnknownYearTag.ReplaceAllString(s, "")
	s = trailingDiscTagPattern.ReplaceAllString(s, "")
	s = leadingFolderNumPattern.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if parentArtist != "" {
		for _, sep := range []string{" - ", " – ", " — "} {
			if prefix, rest, ok := strings.Cut(s, sep); ok && strings.EqualFold(strings.TrimSpace(prefix), strings.TrimSpace(parentArtist)) {
				s = strings.TrimSpace(rest)
				break
			}
		}
	}
	if s == "" {
		return raw
	}
	return s
}

func mostCommonValue(values []string) string {
	counts := map[string]int{}
	best := ""
	bestCount := 0
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		counts[v]++
		if counts[v] > bestCount {
			bestCount = counts[v]
			best = v
		}
	}
	return best
}

type albumScrapeUnit struct {
	key        string
	albumDir   string
	isAlbum    bool
	rep        Track
	tracks     []Track
	albumTitle string
	artist     string
	year       string
}

func groupScrapeUnits(tracks []Track) []albumScrapeUnit {
	byFolder := make(map[string]*albumScrapeUnit)
	order := make([]string, 0)
	var singles []albumScrapeUnit

	for _, tr := range tracks {
		if tr.Offline {
			continue
		}
		dir := albumDirOf(tr.Path)
		if dir == "/" {
			singles = append(singles, albumScrapeUnit{
				key:        "track:" + tr.ID,
				albumDir:   "/",
				isAlbum:    false,
				rep:        tr,
				tracks:     []Track{tr},
				albumTitle: strings.TrimSpace(tr.Album),
				artist:     strings.TrimSpace(first(tr.Artist, tr.AlbumArtist)),
				year:       strings.TrimSpace(tr.Year),
			})
			continue
		}
		// Bucket + albumDir guarantees two different folders containing the same
		// album (e.g. FLAC vs MP3 or different buckets) are scraped independently.
		key := tr.Bucket + "\x00" + dir
		u, ok := byFolder[key]
		if !ok {
			u = &albumScrapeUnit{
				key:      key,
				albumDir: dir,
				isAlbum:  true,
				rep:      tr,
			}
			byFolder[key] = u
			order = append(order, key)
		}
		u.tracks = append(u.tracks, tr)
	}

	sort.Strings(order)
	units := make([]albumScrapeUnit, 0, len(order)+len(singles))
	for _, key := range order {
		u := byFolder[key]
		u.rep = u.tracks[0]
		albums := make([]string, 0, len(u.tracks))
		artists := make([]string, 0, len(u.tracks))
		years := make([]string, 0, len(u.tracks))
		for _, tr := range u.tracks {
			if a := cleanAlbumTag(tr.Album); a != "" {
				albums = append(albums, a)
			}
			if ar := strings.TrimSpace(first(tr.AlbumArtist, tr.Artist)); ar != "" {
				artists = append(artists, ar)
			}
			if y := strings.TrimSpace(tr.Year); y != "" {
				years = append(years, y)
			}
		}
		parentDir := path.Dir(u.albumDir)
		parentArtist := ""
		if parentDir != "/" && parentDir != "." {
			parentArtist = strings.TrimSpace(path.Base(parentDir))
		}
		u.artist = first(mostCommonValue(artists), parentArtist)
		u.albumTitle = first(mostCommonValue(albums), cleanAlbumFolderName(path.Base(u.albumDir), u.artist))
		u.year = mostCommonValue(years)
		units = append(units, *u)
	}
	units = append(units, singles...)
	return units
}

func (u albumScrapeUnit) needsAutoScrape() bool {
	for _, tr := range u.tracks {
		if trackNeedsAutoScrape(tr) {
			return true
		}
	}
	return false
}

func (u albumScrapeUnit) fingerprint() string {
	if !u.isAlbum {
		return trackFingerprint(u.rep)
	}
	allCover := true
	allMeta := true
	for _, tr := range u.tracks {
		if !tr.Cover {
			allCover = false
		}
		if tr.GeneratedTitle || strings.TrimSpace(tr.Artist) == "" || strings.TrimSpace(tr.Album) == "" {
			allMeta = false
		}
	}
	raw := fmt.Sprintf("album|%s|%s|%s|%s|%s|%v|%v|%d",
		u.rep.Bucket, u.albumDir, u.albumTitle, u.artist, u.year, allCover, allMeta, len(u.tracks))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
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
		s.autoMu.Lock()
		enabled := s.autoScrape
		s.autoMu.Unlock()
		if !enabled || s.store == nil {
			return
		}
		raw, err := s.store.NextFailedRetryAfter(ctx, maxAutoScrapeAttempts)
		if err != nil || raw == "" {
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
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		s.runAutoScrapePass(ctx)
		scheduleNextRetry()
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

	if len(s.scraperRegistry().Searchers(scraper.KindAlbum, nil)) == 0 &&
		len(s.scraperRegistry().Searchers(scraper.KindTrack, nil)) == 0 {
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

	units := groupScrapeUnits(lib.Tracks)
	now := time.Now().UTC()
	if s.store != nil {
		_ = s.store.PruneExpiredScrapeCache(ctx, now)
	}
	var matched, ambiguous, unmatched, failed, processed int
	var run *db.TaskRun
	ensureRun := func() {
		if run == nil {
			r := db.NewTaskRun(AutoScrapeTask)
			run = &r
		}
	}

	for _, unit := range units {
		if ctx.Err() != nil {
			break
		}
		if !unit.needsAutoScrape() {
			continue
		}
		fp := unit.fingerprint()
		if !shouldAutoScrapeTrack(states[unit.rep.ID], fp, now) {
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

		var status string
		if unit.isAlbum {
			status = s.autoScrapeAlbum(ctx, unit, fp, states[unit.rep.ID].Attempts)
		} else {
			status = s.autoScrapeTrack(ctx, unit.rep, fp, states[unit.rep.ID].Attempts)
		}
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

func (s *Service) autoScrapeAlbum(ctx context.Context, unit albumScrapeUnit, fp string, prevAttempts int) string {
	albumTitle := strings.TrimSpace(unit.albumTitle)
	if albumTitle == "" {
		_ = s.saveMusicScrapeState(ctx, unit.rep.ID, ScrapeStatusUnmatched, fp, nil, "无法识别专辑名称", 0, "")
		return ScrapeStatusUnmatched
	}

	searchRes, err := s.ScrapeSearch(ctx, ScrapeSearchRequest{
		Kind:        scraper.KindAlbum,
		Title:       albumTitle,
		Album:       albumTitle,
		Artist:      unit.artist,
		AlbumArtist: unit.artist,
	})
	if err != nil {
		s.recordMusicScrapeFailure(ctx, unit.rep.ID, fp, prevAttempts, err.Error())
		return ScrapeStatusFailed
	}
	if len(searchRes.Candidates) == 0 && len(searchRes.Errors) > 0 {
		var firstErr string
		for _, msg := range searchRes.Errors {
			firstErr = msg
			break
		}
		s.recordMusicScrapeFailure(ctx, unit.rep.ID, fp, prevAttempts, firstErr)
		return ScrapeStatusFailed
	}

	outcome := scraper.ScoreMusicCandidates(albumTitle, unit.artist, "", searchRes.Candidates)
	switch outcome.Decision {
	case scraper.MatchMatched:
		best := outcome.Best
		if err := s.applyCandidateToAlbum(ctx, 0, unit, best.ProviderID, best.ID, best.ExternalIDs, ScrapeStatusMatched, fp); err != nil {
			s.recordMusicScrapeFailure(ctx, unit.rep.ID, fp, prevAttempts, err.Error())
			return ScrapeStatusFailed
		}
		return ScrapeStatusMatched

	case scraper.MatchAmbiguous:
		_ = s.saveMusicScrapeState(ctx, unit.rep.ID, ScrapeStatusAmbiguous, fp, outcome.Candidates, "", 0, "")
		return ScrapeStatusAmbiguous

	default:
		_ = s.saveMusicScrapeState(ctx, unit.rep.ID, ScrapeStatusUnmatched, fp, nil, "", 0, "")
		return ScrapeStatusUnmatched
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

func (s *Service) applyCandidateToAlbum(
	ctx context.Context,
	account int,
	unit albumScrapeUnit,
	providerID, candID string,
	extIDs scraper.ExternalIDs,
	stateStatus, fp string,
) error {
	meta, err := s.ScrapeFetch(ctx, ScrapeFetchRequest{
		ProviderID:  providerID,
		ID:          candID,
		Kind:        scraper.KindAlbum,
		ExternalIDs: extIDs,
	})
	if err != nil {
		return err
	}

	// Apply album.nfo & cover to each immediate audio directory inside this album
	// folder (usually 1, or 1 per disc subdirectory such as CD1/CD2).
	seenDirs := make(map[string]bool)
	dirReps := make([]Track, 0, 2)
	for _, tr := range unit.tracks {
		d := path.Dir(tr.Path)
		if !seenDirs[d] {
			seenDirs[d] = true
			dirReps = append(dirReps, tr)
		}
	}
	if len(dirReps) == 0 {
		dirReps = []Track{unit.rep}
	}

	albumVal := first(meta.Album, meta.Title)
	albumArtistVal := first(meta.AlbumArtist, meta.Artist)
	if mbid := meta.ExternalIDs.Get("musicbrainz_artist"); mbid != "" {
		if canonical, cErr := s.syncArtistAliasesFromMBID(ctx, mbid, albumArtistVal); cErr == nil && canonical != "" {
			albumArtistVal = canonical
		}
	}
	coverURL := ""
	for _, art := range meta.Artworks {
		if u := strings.TrimSpace(art.URL); u != "" {
			coverURL = u
			break
		}
	}

	for _, dirRep := range dirReps {
		previews := s.PreviewMetadata(ctx, account, []string{dirRep.ID}, true)
		if len(previews) == 0 {
			return errors.New("无法读取专辑编辑信息")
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
		setIfPresent("album", albumVal)
		setIfPresent("albumArtist", albumArtistVal)
		setIfPresent("year", meta.Year)
		if len(meta.Genres) > 0 {
			setIfPresent("genre", meta.Genres[0])
		}

		if len(changes) > 0 {
			results := s.ApplyMetadata(ctx, account, []EditItem{{
				TrackID: dirRep.ID,
				Base:    preview.Base,
				Changes: changes,
			}})
			if len(results) > 0 && results[0].Error != "" {
				return errors.New(results[0].Error)
			}
		}

		if coverURL != "" {
			_, _ = s.SaveAlbumCover(ctx, account, AlbumCoverRequest{
				TrackID: dirRep.ID,
				URL:     coverURL,
			})
		}

		// Refresh sibling audio files in the same directory so they pick up album.nfo & cover.
		if f, fErr := s.file(dirRep.FileID); fErr == nil {
			s.BucketChanged(f.bucket.ID, []string{nfoRelPath(f.row.Path)}, fs.PathChanges{})
		}
	}

	matchedSnap := []scraper.Candidate{{
		ProviderID: providerID,
		ID:         candID,
		Kind:       scraper.KindAlbum,
		Title:      albumVal,
		Subtitle:   albumArtistVal,
		Year:       meta.Year,
		PosterURL:  coverURL,
	}}
	if err := s.saveMusicScrapeState(ctx, unit.rep.ID, stateStatus, fp, matchedSnap, "", 0, ""); err != nil {
		return err
	}
	s.PrefetchScrapedArtistPhotos(ctx, albumArtistVal, "", meta.ExternalIDs.Get("musicbrainz_artist"))
	return nil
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
	artistVal := meta.Artist
	albumArtistVal := meta.AlbumArtist
	if mbid := meta.ExternalIDs.Get("musicbrainz_artist"); mbid != "" {
		if canonical, cErr := s.syncArtistAliasesFromMBID(ctx, mbid, first(albumArtistVal, artistVal)); cErr == nil && canonical != "" {
			if albumArtistVal != "" {
				albumArtistVal = canonical
			}
			if artistVal != "" {
				artistVal = canonical
			}
		}
	}
	setIfPresent("title", meta.Title)
	setIfPresent("artist", artistVal)
	setIfPresent("album", meta.Album)
	setIfPresent("albumArtist", albumArtistVal)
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
	coverURL := ""
	for _, art := range meta.Artworks {
		if u := strings.TrimSpace(art.URL); u != "" {
			coverURL = u
			_, _ = s.SaveAlbumCover(ctx, account, AlbumCoverRequest{
				TrackID: trackID,
				URL:     u,
			})
			break
		}
	}

	matchedSnap := []scraper.Candidate{{
		ProviderID: providerID,
		ID:         candID,
		Kind:       scraper.KindTrack,
		Title:      first(meta.Title, meta.Album),
		Subtitle:   first(meta.Artist, meta.AlbumArtist),
		Year:       meta.Year,
		PosterURL:  coverURL,
	}}
	if err := s.saveMusicScrapeState(ctx, trackID, stateStatus, fp, matchedSnap, "", 0, ""); err != nil {
		return err
	}
	s.PrefetchScrapedArtistPhotos(ctx, meta.AlbumArtist, meta.Artist, meta.ExternalIDs.Get("musicbrainz_artist"))
	return nil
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

// ScrapeQueue returns music items waiting for user confirmation or retry.
func (s *Service) ScrapeQueue(ctx context.Context) (ScrapeQueueResponse, error) {
	return s.ScrapeQueuePage(ctx, ScrapeQueueQuery{Limit: 200})
}

func scrapeTabStatuses(tab string) []string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "ambiguous":
		return []string{ScrapeStatusAmbiguous}
	case "unmatched":
		return []string{ScrapeStatusUnmatched, ScrapeStatusFailed}
	case "matched":
		return []string{ScrapeStatusMatched, ScrapeStatusLocked}
	default:
		return []string{ScrapeStatusAmbiguous, ScrapeStatusUnmatched, ScrapeStatusFailed}
	}
}

// ScrapeQueuePage returns summary counts and an optionally filtered, paginated slice of scrape queue items.
func (s *Service) ScrapeQueuePage(ctx context.Context, q ScrapeQueueQuery) (ScrapeQueueResponse, error) {
	s.autoMu.Lock()
	enabled := s.autoScrape
	running := s.autoRunning
	s.autoMu.Unlock()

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

	counts, err := s.store.ScrapeStateCounts(ctx)
	if err != nil {
		return res, err
	}
	res.Summary.Ambiguous = counts[ScrapeStatusAmbiguous]
	res.Summary.Unmatched = counts[ScrapeStatusUnmatched]
	res.Summary.Failed = counts[ScrapeStatusFailed]
	res.Summary.Matched = counts[ScrapeStatusMatched] + counts[ScrapeStatusLocked]

	if q.SummaryOnly {
		res.Limit = 0
		return res, nil
	}

	statuses := scrapeTabStatuses(q.Tab)
	states, total, err := s.store.LoadScrapeStatesPage(ctx, statuses, q.Query, limit, offset)
	if err != nil {
		return res, err
	}
	res.Total = total
	if len(states) == 0 {
		return res, nil
	}

	seenFiles := make(map[int]struct{}, len(states))
	fileIDs := make([]int, 0, len(states))
	for _, st := range states {
		if fid, err := trackFileID(st.TrackID); err == nil && fid > 0 {
			if _, dup := seenFiles[fid]; !dup {
				seenFiles[fid] = struct{}{}
				fileIDs = append(fileIDs, fid)
			}
		}
	}

	indexed, err := s.store.IndexedByFileIDs(ctx, fileIDs)
	if err != nil {
		return res, err
	}
	reports, _ := s.scans.snapshot()
	byID := make(map[string]Track, len(states))
	for _, row := range indexed {
		var tracks []Track
		if err := json.Unmarshal(row.Tracks, &tracks); err != nil {
			continue
		}
		for _, t := range tracks {
			t.Bucket = row.Bucket
			t.Offline = reports[row.BucketID].offline
			byID[t.ID] = t
		}
	}

	for _, st := range states {
		tr, ok := byID[st.TrackID]
		if !ok {
			continue
		}
		dir := albumDirOf(tr.Path)
		isAlbum := dir != "/"
		kind := "track"
		albumTitle := tr.Title
		artist := first(tr.Artist, tr.AlbumArtist)
		if isAlbum {
			kind = "album"
			parentDir := path.Dir(dir)
			parentArtist := ""
			if parentDir != "/" && parentDir != "." {
				parentArtist = strings.TrimSpace(path.Base(parentDir))
			}
			artist = first(strings.TrimSpace(tr.AlbumArtist), strings.TrimSpace(tr.Artist), parentArtist)
			albumTitle = first(cleanAlbumTag(tr.Album), cleanAlbumFolderName(path.Base(dir), artist), tr.Title)
		}
		entry := ScrapeReviewItem{
			Track:       tr,
			Kind:        kind,
			AlbumDir:    dir,
			AlbumTitle:  albumTitle,
			Artist:      artist,
			Status:      st.Status,
			Error:       st.Error,
			Attempts:    st.Attempts,
			MaxAttempts: maxAutoScrapeAttempts,
			RetryAfter:  st.RetryAfter,
			UpdatedAt:   st.UpdatedAt,
		}
		if st.Candidates != "" {
			var cands []scraper.Candidate
			if json.Unmarshal([]byte(st.Candidates), &cands) == nil {
				entry.Candidates = cands
			}
		}
		res.Items = append(res.Items, entry)
	}
	return res, nil
}

// ScrapeQueueDetail returns the local tracks and current metadata for a scrape review entry.
func (s *Service) ScrapeQueueDetail(ctx context.Context, trackID string) (ScrapeQueueDetailResponse, error) {
	if strings.TrimSpace(trackID) == "" {
		return ScrapeQueueDetailResponse{}, errors.New("缺少曲目编号")
	}
	fid, err := trackFileID(trackID)
	if err != nil {
		return ScrapeQueueDetailResponse{}, err
	}
	f, err := s.file(fid)
	if err != nil {
		return ScrapeQueueDetailResponse{}, err
	}
	dir := albumDirOf(f.row.Path)
	isAlbum := dir != "/"

	var indexed []db.IndexedMusic
	if isAlbum {
		indexed, err = s.store.IndexedByDirPrefix(ctx, f.bucket.ID, dir)
	} else {
		indexed, err = s.store.IndexedByFileIDs(ctx, []int{fid})
	}
	if err != nil {
		return ScrapeQueueDetailResponse{}, err
	}
	reports, _ := s.scans.snapshot()
	tracks := make([]Track, 0, len(indexed))
	for _, row := range indexed {
		var ts []Track
		if json.Unmarshal(row.Tracks, &ts) != nil {
			continue
		}
		for _, t := range ts {
			t.Bucket = row.Bucket
			t.Offline = reports[row.BucketID].offline
			if isAlbum {
				if albumDirOf(t.Path) == dir {
					tracks = append(tracks, t)
				}
			} else if t.ID == trackID {
				tracks = append(tracks, t)
			}
		}
	}
	sort.SliceStable(tracks, func(i, j int) bool {
		if tracks[i].Disc != tracks[j].Disc {
			return tracks[i].Disc < tracks[j].Disc
		}
		if tracks[i].Number != tracks[j].Number {
			return tracks[i].Number < tracks[j].Number
		}
		return tracks[i].Path < tracks[j].Path
	})

	res := ScrapeQueueDetailResponse{
		TrackID:    trackID,
		Kind:       "track",
		AlbumDir:   dir,
		TrackCount: len(tracks),
		Tracks:     tracks,
	}
	if isAlbum {
		res.Kind = "album"
		albums := make([]string, 0, len(tracks))
		artists := make([]string, 0, len(tracks))
		years := make([]string, 0, len(tracks))
		genres := make([]string, 0, len(tracks))
		for _, tr := range tracks {
			if a := cleanAlbumTag(tr.Album); a != "" {
				albums = append(albums, a)
			}
			if ar := strings.TrimSpace(first(tr.AlbumArtist, tr.Artist)); ar != "" {
				artists = append(artists, ar)
			}
			if y := strings.TrimSpace(tr.Year); y != "" {
				years = append(years, y)
			}
			if g := strings.TrimSpace(tr.Genre); g != "" {
				genres = append(genres, g)
			}
			if res.CoverFileID == 0 && tr.Cover {
				res.CoverFileID = tr.FileID
			}
		}
		parentDir := path.Dir(dir)
		parentArtist := ""
		if parentDir != "/" && parentDir != "." {
			parentArtist = strings.TrimSpace(path.Base(parentDir))
		}
		res.Artist = first(mostCommonValue(artists), parentArtist)
		res.AlbumTitle = first(mostCommonValue(albums), cleanAlbumFolderName(path.Base(dir), res.Artist))
		res.Year = mostCommonValue(years)
		res.Genre = mostCommonValue(genres)
	} else if len(tracks) > 0 {
		tr := tracks[0]
		res.AlbumTitle = tr.Title
		res.Artist = first(tr.Artist, tr.AlbumArtist)
		res.Year = tr.Year
		res.Genre = tr.Genre
		if tr.Cover {
			res.CoverFileID = tr.FileID
		}
	}
	return res, nil
}

// TriggerAutoScrape kicks off an incremental ("missing"), "failed", or full "retry" pass.
func (s *Service) TriggerAutoScrape(ctx context.Context, mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "retry":
		if err := s.store.ClearRetryableScrapeStates(ctx); err != nil {
			return err
		}
	case "failed":
		if err := s.store.ClearFailedScrapeStates(ctx); err != nil {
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
	fid, err := trackFileID(trackID)
	if err != nil {
		return err
	}
	f, err := s.file(fid)
	if err != nil {
		return err
	}
	dir := albumDirOf(f.row.Path)
	if dir != "/" {
		lib, lErr := s.Library(ctx)
		if lErr == nil {
			for _, u := range groupScrapeUnits(lib.Tracks) {
				if u.isAlbum && u.rep.Bucket == f.bucket.Name && u.albumDir == dir {
					u.rep.ID = trackID
					return s.applyCandidateToAlbum(ctx, account, u, req.ProviderID, req.ID, req.ExternalIDs, ScrapeStatusLocked, "")
				}
			}
		}
		return s.applyCandidateToAlbum(ctx, account, albumScrapeUnit{
			albumDir: dir,
			isAlbum:  true,
			rep:      Track{ID: trackID, FileID: fid, Bucket: f.bucket.Name, Path: f.row.Path},
			tracks:   []Track{{ID: trackID, FileID: fid, Bucket: f.bucket.Name, Path: f.row.Path}},
		}, req.ProviderID, req.ID, req.ExternalIDs, ScrapeStatusLocked, "")
	}
	return s.applyCandidateToTrack(ctx, account, trackID, req.ProviderID, req.ID, req.ExternalIDs, ScrapeStatusLocked, "")
}

// DismissScrapeReview removes an album or track from the review queue and locks it against auto-scraping.
func (s *Service) DismissScrapeReview(ctx context.Context, trackID string) error {
	if strings.TrimSpace(trackID) == "" {
		return errors.New("缺少曲目编号")
	}
	return s.saveMusicScrapeState(ctx, trackID, ScrapeStatusLocked, "", nil, "", 0, "")
}
