package music

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/scraper"
)

// ArtistAliasGroup groups all aliases mapped to a single canonical artist name.
type ArtistAliasGroup struct {
	CanonicalName string                `json:"canonicalName"`
	MBID          string                `json:"mbid,omitempty"`
	Source        string                `json:"source"`
	Aliases       []db.MusicArtistAlias `json:"aliases"`
}

// ArtistStat describes an artist name's track and album counts in the library.
type ArtistStat struct {
	Name       string `json:"name"`
	TrackCount int    `json:"trackCount"`
	AlbumCount int    `json:"albumCount"`
}

// ArtistMergeSuggestion represents a group of artist names likely referring to the same person/band.
type ArtistMergeSuggestion struct {
	SuggestedCanonical string       `json:"suggestedCanonical"`
	Reason             string       `json:"reason"` // "variant" | "folder" | "mbid"
	ReasonLabel        string       `json:"reasonLabel"`
	MBID               string       `json:"mbid,omitempty"`
	Artists            []ArtistStat `json:"artists"`
}

// MergeArtistsRequest merges multiple artist names under a single canonical name.
type MergeArtistsRequest struct {
	CanonicalName string   `json:"canonicalName"`
	Aliases       []string `json:"aliases"`
	MBID          string   `json:"mbid,omitempty"`
	SyncNFO       bool     `json:"syncNfo,omitempty"`
}

// MergeArtistsResult summarizes a merge operation.
type MergeArtistsResult struct {
	CanonicalName string `json:"canonicalName"`
	Merged        int    `json:"merged"`
	SyncedAlbums  int    `json:"syncedAlbums"`
}

// UnmergeArtistRequest removes a single alias or an entire merged artist group.
type UnmergeArtistRequest struct {
	CanonicalName string `json:"canonicalName,omitempty"`
	AliasKey      string `json:"aliasKey,omitempty"`
}

// EnrichArtistsMBRequest requests MusicBrainz alias lookup for specified or top library artists.
type EnrichArtistsMBRequest struct {
	Artists []string `json:"artists,omitempty"`
	Limit   int      `json:"limit,omitempty"`
}

// EnrichArtistsMBResult summarizes MusicBrainz multi-language alias enrichment.
type EnrichArtistsMBResult struct {
	Queried int                `json:"queried"`
	Matched int                `json:"matched"`
	Groups  []ArtistAliasGroup `json:"groups"`
	Errors  map[string]string  `json:"errors,omitempty"`
}

var genericArtistDirs = map[string]bool{
	"various artists": true,
	"various":         true,
	"va":              true,
	"ost":             true,
	"soundtrack":      true,
	"soundtracks":     true,
	"compilation":     true,
	"compilations":    true,
	"classical":       true,
	"flac":            true,
	"mp3":             true,
	"lossless":        true,
	"hi-res":          true,
	"hires":           true,
	"albums":          true,
	"album":           true,
	"music":           true,
	"singles":         true,
	"single":          true,
	"合集":              true,
	"群星":              true,
	"精选":              true,
	"精選":              true,
	"原声":              true,
	"原聲":              true,
	"电影原声":            true,
	"電影原聲":            true,
	"杂锦":              true,
	"雜錦":              true,
}

func isGenericArtistDir(name string) bool {
	return genericArtistDirs[strings.ToLower(strings.TrimSpace(name))]
}

// Semicolons preserve multiple credits in formats with a single album-artist field.
func splitAlbumArtists(value string) []string {
	var names []string
	seen := make(map[string]bool)
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == '；' }) {
		name := strings.TrimSpace(part)
		key := strings.ToLower(name)
		if name != "" && !seen[key] {
			names = append(names, name)
			seen[key] = true
		}
	}
	return names
}

func creditedArtistNames(t Track) []string {
	if names := splitAlbumArtists(t.AlbumArtist); len(names) > 0 {
		return names
	}
	if name := strings.TrimSpace(t.Artist); name != "" {
		return []string{name}
	}
	return nil
}

func isVariousArtists(name string) bool {
	return strings.EqualFold(name, "Various Artists") || name == "多位艺术家"
}

func renameAlbumArtist(value, performer, canonical string, aliasKeys map[string]bool) string {
	names := splitAlbumArtists(value)
	changed := false
	for i, name := range names {
		if name != canonical && aliasKeys[normalizeArtistKey(name)] && !isVariousArtists(name) {
			names[i] = canonical
			changed = true
		}
	}
	if len(names) <= 1 && aliasKeys[normalizeArtistKey(performer)] &&
		(len(names) == 0 || !isVariousArtists(names[0])) {
		return canonical
	}
	if !changed {
		return value
	}
	return strings.Join(splitAlbumArtists(strings.Join(names, "; ")), "; ")
}

func isCompoundArtistName(name string) bool {
	lower := strings.ToLower(name)
	for _, sep := range []string{" - ", " / ", " & ", " feat.", " feat ", " ft.", " ft ", " vs. ", " vs ", "、", "×"} {
		if strings.Contains(lower, sep) {
			return true
		}
	}
	return false
}

// normalizeArtistKey produces a script- and punctuation-insensitive lookup key
// so e.g. "鄧麗君", "邓丽君", "H.O.T.", "H.O.T" normalize to identical keys.
func normalizeArtistKey(name string) string {
	s := strings.TrimSpace(toSimplified(name))
	if s == "" {
		return ""
	}
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
		// Punctuation/symbols such as '.', '·', '\'', '’', '-', '_' are stripped.
	}
	return strings.TrimSpace(b.String())
}

func buildAliasMap(aliases []db.MusicArtistAlias) map[string]string {
	out := make(map[string]string, len(aliases))
	for _, a := range aliases {
		if a.AliasKey != "" && a.CanonicalName != "" {
			out[a.AliasKey] = a.CanonicalName
		}
	}
	return out
}

func resolveArtistWithAliases(raw string, aliasMap map[string]string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	key := normalizeArtistKey(raw)
	if key != "" {
		if c, ok := aliasMap[key]; ok {
			return c
		}
	}
	return raw
}

func (s *Service) artistLookupProvider() scraper.ArtistLookupProvider {
	reg := s.scraperRegistry()
	if p, err := reg.Get("musicbrainz"); err == nil {
		if lp, ok := p.(scraper.ArtistLookupProvider); ok {
			return lp
		}
	}
	for _, info := range reg.List() {
		if p, err := reg.Get(info.ID); err == nil {
			if lp, ok := p.(scraper.ArtistLookupProvider); ok {
				return lp
			}
		}
	}
	return nil
}

// ArtistAliasGroups returns all saved artist alias rules grouped by canonical name.
func (s *Service) ArtistAliasGroups(ctx context.Context) ([]ArtistAliasGroup, error) {
	rows, err := s.store.ListArtistAliases(ctx)
	if err != nil {
		return nil, err
	}
	byCanonical := make(map[string]*ArtistAliasGroup)
	order := make([]string, 0)
	for _, r := range rows {
		g, ok := byCanonical[r.CanonicalName]
		if !ok {
			g = &ArtistAliasGroup{
				CanonicalName: r.CanonicalName,
				MBID:          r.MBID,
				Source:        r.Source,
			}
			byCanonical[r.CanonicalName] = g
			order = append(order, r.CanonicalName)
		}
		if g.MBID == "" && r.MBID != "" {
			g.MBID = r.MBID
		}
		if r.Source == "manual" {
			g.Source = "manual"
		}
		g.Aliases = append(g.Aliases, r)
	}
	sort.Strings(order)
	out := make([]ArtistAliasGroup, 0, len(order))
	for _, k := range order {
		out = append(out, *byCanonical[k])
	}
	return out, nil
}

func pickPreferredCanonical(names []ArtistStat, folderHint string) string {
	// Prefer a name that is already Simplified Chinese (matches its toSimplified output)
	// and has the most tracks; if folderHint matches one of the simplified names, give it a boost.
	best := ""
	bestScore := -1
	folderKey := normalizeArtistKey(folderHint)
	for _, st := range names {
		score := st.TrackCount
		if st.Name == toSimplified(st.Name) {
			score += 10000
		}
		if folderKey != "" && normalizeArtistKey(st.Name) == folderKey {
			score += 1000
		}
		if score > bestScore || (score == bestScore && st.Name < best) {
			best = st.Name
			bestScore = score
		}
	}
	if best == "" && len(names) > 0 {
		return names[0].Name
	}
	return best
}

// ArtistMergeSuggestions detects likely duplicate artist names using:
// 1. Simplified/Traditional Chinese & punctuation-insensitive equivalence ("variant")
// 2. Shared top-level artist directory ("folder")
func (s *Service) ArtistMergeSuggestions(ctx context.Context) ([]ArtistMergeSuggestion, error) {
	lib, err := s.Library(ctx)
	if err != nil {
		return nil, err
	}
	aliases, err := s.store.ListArtistAliases(ctx)
	if err != nil {
		return nil, err
	}
	aliasMap := buildAliasMap(aliases)

	type stats struct {
		tracks int
		albums map[string]struct{}
	}
	artistStats := make(map[string]*stats)
	folderArtists := make(map[string]map[string]struct{})
	folderLabel := make(map[string]string)

	for _, tr := range lib.Tracks {
		if tr.Offline {
			continue
		}
		names := creditedArtistNames(tr)
		resolvedNames := make(map[string]bool, len(names))
		for _, name := range names {
			resolved := resolveArtistWithAliases(name, aliasMap)
			if resolvedNames[resolved] {
				continue
			}
			resolvedNames[resolved] = true
			st := artistStats[resolved]
			if st == nil {
				st = &stats{albums: make(map[string]struct{})}
				artistStats[resolved] = st
			}
			st.tracks++
			if tr.Group != "" {
				st.albums[tr.Group] = struct{}{}
			}
		}

		if len(names) != 1 || isVariousArtists(names[0]) {
			continue
		}
		resolved := resolveArtistWithAliases(names[0], aliasMap)
		dir := albumDirOf(tr.Path)
		if dir != "/" {
			parts := strings.Split(strings.Trim(dir, "/"), "/")
			if len(parts) >= 2 {
				top := strings.TrimSpace(parts[0])
				if top != "" && !isGenericArtistDir(top) {
					fkey := tr.Bucket + "\x00" + top
					if _, exists := folderArtists[fkey]; !exists {
						folderArtists[fkey] = make(map[string]struct{})
						folderLabel[fkey] = top
					}
					folderArtists[fkey][resolved] = struct{}{}
				}
			}
		}
	}

	makeStats := func(names []string) []ArtistStat {
		out := make([]ArtistStat, 0, len(names))
		for _, n := range names {
			st := artistStats[n]
			tc, ac := 0, 0
			if st != nil {
				tc = st.tracks
				ac = len(st.albums)
			}
			out = append(out, ArtistStat{Name: n, TrackCount: tc, AlbumCount: ac})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].TrackCount != out[j].TrackCount {
				return out[i].TrackCount > out[j].TrackCount
			}
			return out[i].Name < out[j].Name
		})
		return out
	}

	suggestions := make([]ArtistMergeSuggestion, 0)
	claimed := make(map[string]bool)

	// 1. Variant equivalence (Simplified/Traditional + punctuation/case).
	byKey := make(map[string][]string)
	for name := range artistStats {
		k := normalizeArtistKey(name)
		if k == "" {
			continue
		}
		byKey[k] = append(byKey[k], name)
	}
	for _, names := range byKey {
		if len(names) < 2 {
			continue
		}
		list := makeStats(names)
		suggestions = append(suggestions, ArtistMergeSuggestion{
			SuggestedCanonical: pickPreferredCanonical(list, ""),
			Reason:             "variant",
			ReasonLabel:        "繁简/格式一致",
			Artists:            list,
		})
		for _, st := range list {
			claimed[st.Name] = true
		}
	}

	// 2. Shared top-level artist directory (2..6 distinct resolved artists).
	folderKeys := make([]string, 0, len(folderArtists))
	for k := range folderArtists {
		folderKeys = append(folderKeys, k)
	}
	sort.Strings(folderKeys)
	for _, fkey := range folderKeys {
		set := folderArtists[fkey]
		if len(set) < 2 || len(set) > 6 {
			continue
		}
		names := make([]string, 0, len(set))
		allClaimed := true
		for n := range set {
			if isCompoundArtistName(n) {
				continue
			}
			names = append(names, n)
			if !claimed[n] {
				allClaimed = false
			}
		}
		if len(names) < 2 || allClaimed {
			continue
		}
		list := makeStats(names)
		suggestions = append(suggestions, ArtistMergeSuggestion{
			SuggestedCanonical: pickPreferredCanonical(list, folderLabel[fkey]),
			Reason:             "folder",
			ReasonLabel:        "同歌手目录：" + folderLabel[fkey],
			Artists:            list,
		})
		for _, st := range list {
			claimed[st.Name] = true
		}
	}

	sort.SliceStable(suggestions, func(i, j int) bool {
		if suggestions[i].Reason != suggestions[j].Reason {
			return suggestions[i].Reason == "variant"
		}
		total := func(sg ArtistMergeSuggestion) int {
			sum := 0
			for _, a := range sg.Artists {
				sum += a.TrackCount
			}
			return sum
		}
		return total(suggestions[i]) > total(suggestions[j])
	})
	return suggestions, nil
}

// MergeArtists persists a manual artist alias group and optionally writes canonical
// albumArtist back to matching album.nfo files.
func (s *Service) MergeArtists(ctx context.Context, account int, req MergeArtistsRequest) (MergeArtistsResult, error) {
	canonical := strings.TrimSpace(req.CanonicalName)
	if canonical == "" {
		return MergeArtistsResult{}, errors.New("请填写合并后的主艺术家名称")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	seenKeys := make(map[string]bool)
	oldCanonicals := make(map[string]bool)
	rows := make([]db.MusicArtistAlias, 0, len(req.Aliases)+1)
	addName := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		oldCanonicals[name] = true
		key := normalizeArtistKey(name)
		if key == "" || seenKeys[key] {
			return
		}
		seenKeys[key] = true
		rows = append(rows, db.MusicArtistAlias{
			AliasKey:      key,
			AliasName:     name,
			CanonicalName: canonical,
			MBID:          strings.TrimSpace(req.MBID),
			Source:        "manual",
			UpdatedAt:     now,
		})
	}
	addName(canonical)
	for _, a := range req.Aliases {
		addName(a)
	}
	if len(rows) == 0 {
		return MergeArtistsResult{}, errors.New("请至少选择一个要合并的艺术家")
	}

	// Flatten transitive merges: if any existing alias pointed to one of the merged names
	// as its canonical name, re-point it to the new canonical name.
	existing, err := s.store.ListArtistAliases(ctx)
	if err == nil {
		for _, ex := range existing {
			if ex.CanonicalName != canonical && oldCanonicals[ex.CanonicalName] && !seenKeys[ex.AliasKey] {
				seenKeys[ex.AliasKey] = true
				mbid := ex.MBID
				if mbid == "" {
					mbid = strings.TrimSpace(req.MBID)
				}
				rows = append(rows, db.MusicArtistAlias{
					AliasKey:      ex.AliasKey,
					AliasName:     ex.AliasName,
					CanonicalName: canonical,
					MBID:          mbid,
					Source:        "manual",
					UpdatedAt:     now,
				})
			}
		}
	}

	if err := s.store.UpsertArtistAliases(ctx, rows); err != nil {
		return MergeArtistsResult{}, err
	}

	res := MergeArtistsResult{CanonicalName: canonical, Merged: len(rows)}
	if req.SyncNFO {
		res.SyncedAlbums = s.syncCanonicalArtistToNFO(ctx, account, canonical, seenKeys)
	}
	return res, nil
}

func (s *Service) syncCanonicalArtistToNFO(ctx context.Context, account int, canonical string, aliasKeys map[string]bool) int {
	lib, err := s.Library(ctx)
	if err != nil {
		return 0
	}
	seenDirs := make(map[string]bool)
	reps := make([]Track, 0)
	for _, tr := range lib.Tracks {
		if tr.Offline {
			continue
		}
		if renameAlbumArtist(tr.AlbumArtist, tr.Artist, canonical, aliasKeys) == tr.AlbumArtist {
			continue
		}
		dirKey := tr.Bucket + "\x00" + path.Dir(tr.Path)
		if seenDirs[dirKey] {
			continue
		}
		seenDirs[dirKey] = true
		reps = append(reps, tr)
	}

	synced := 0
	for _, rep := range reps {
		previews := s.PreviewMetadata(ctx, account, []string{rep.ID}, true)
		if len(previews) == 0 || previews[0].Error != "" {
			continue
		}
		preview := previews[0]
		if _, ok := preview.Values["albumArtist"]; !ok {
			continue
		}
		val := renameAlbumArtist(preview.Values["albumArtist"], rep.Artist, canonical, aliasKeys)
		if val == preview.Values["albumArtist"] || val == "" {
			continue
		}
		results := s.ApplyMetadata(ctx, account, []EditItem{{
			TrackID: rep.ID,
			Base:    preview.Base,
			Changes: tagChanges{"albumArtist": &val},
		}})
		if len(results) > 0 && results[0].Error == "" {
			synced++
			if f, fErr := s.file(rep.FileID); fErr == nil {
				s.BucketChanged(f.bucket.ID, []string{nfoRelPath(f.row.Path)}, fs.PathChanges{})
			}
		}
	}
	return synced
}

// UnmergeArtist deletes a single alias mapping or an entire canonical group.
func (s *Service) UnmergeArtist(ctx context.Context, req UnmergeArtistRequest) error {
	if key := strings.TrimSpace(req.AliasKey); key != "" {
		return s.store.DeleteArtistAlias(ctx, key)
	}
	if canonical := strings.TrimSpace(req.CanonicalName); canonical != "" {
		return s.store.DeleteArtistCanonical(ctx, canonical)
	}
	return errors.New("缺少要解除合并的艺术家信息")
}

func isRelevantArtistLocale(locale string) bool {
	l := strings.ToLower(strings.TrimSpace(locale))
	if l == "" {
		return true
	}
	for _, prefix := range []string{"zh", "en", "ja", "ko"} {
		if l == prefix || strings.HasPrefix(l, prefix+"-") || strings.HasPrefix(l, prefix+"_") {
			return true
		}
	}
	return false
}

func pickCanonicalFromArtistInfo(info *scraper.ArtistInfo, preferredLocal string) string {
	// 1. Primary Simplified Chinese alias.
	for _, a := range info.Aliases {
		l := strings.ToLower(a.Locale)
		if a.Primary && (l == "zh_hans" || l == "zh-hans" || l == "zh-cn" || l == "zh_cn") {
			return strings.TrimSpace(a.Name)
		}
	}
	// 2. Any Simplified Chinese alias.
	for _, a := range info.Aliases {
		l := strings.ToLower(a.Locale)
		if l == "zh_hans" || l == "zh-hans" || l == "zh-cn" || l == "zh_cn" {
			return strings.TrimSpace(a.Name)
		}
	}
	// 3. Any zh alias normalized to Simplified Chinese.
	for _, a := range info.Aliases {
		l := strings.ToLower(a.Locale)
		if l == "zh" || strings.HasPrefix(l, "zh_") || strings.HasPrefix(l, "zh-") {
			if simp := strings.TrimSpace(toSimplified(a.Name)); simp != "" {
				return simp
			}
		}
	}
	// 4. Local preferred name if already provided.
	if local := strings.TrimSpace(preferredLocal); local != "" {
		return local
	}
	return strings.TrimSpace(info.Name)
}

func (s *Service) saveArtistInfoAliases(ctx context.Context, info *scraper.ArtistInfo, preferredLocal string) (string, error) {
	if info == nil || info.ID == "" {
		return preferredLocal, nil
	}
	canonical, err := s.store.CanonicalByMBID(ctx, info.ID)
	if err != nil {
		return preferredLocal, err
	}
	if canonical == "" {
		canonical = pickCanonicalFromArtistInfo(info, preferredLocal)
	}
	if canonical == "" {
		return preferredLocal, nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	seenKeys := make(map[string]bool)
	rows := make([]db.MusicArtistAlias, 0, len(info.Aliases)+3)
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		key := normalizeArtistKey(name)
		if key == "" || seenKeys[key] {
			return
		}
		seenKeys[key] = true
		rows = append(rows, db.MusicArtistAlias{
			AliasKey:      key,
			AliasName:     name,
			CanonicalName: canonical,
			MBID:          info.ID,
			Source:        "musicbrainz",
			UpdatedAt:     now,
		})
	}
	add(canonical)
	add(info.Name)
	add(preferredLocal)
	for _, a := range info.Aliases {
		if isRelevantArtistLocale(a.Locale) {
			add(a.Name)
		}
	}
	if err := s.store.UpsertArtistAliases(ctx, rows); err != nil {
		return canonical, err
	}
	return canonical, nil
}

func (s *Service) syncArtistAliasesFromMBID(ctx context.Context, mbid, preferredLocal string) (string, error) {
	mbid = strings.TrimSpace(mbid)
	if mbid == "" {
		return preferredLocal, nil
	}
	if existing, err := s.store.CanonicalByMBID(ctx, mbid); err == nil && existing != "" {
		return existing, nil
	}
	provider := s.artistLookupProvider()
	if provider == nil {
		return preferredLocal, nil
	}
	info, err := provider.LookupArtist(ctx, mbid)
	if err != nil {
		return preferredLocal, err
	}
	return s.saveArtistInfoAliases(ctx, info, preferredLocal)
}

// EnrichArtistsFromMusicBrainz queries MusicBrainz for multi-language aliases
// of the requested artists (or top unmatched artists in the library).
func (s *Service) EnrichArtistsFromMusicBrainz(ctx context.Context, req EnrichArtistsMBRequest) (EnrichArtistsMBResult, error) {
	provider := s.artistLookupProvider()
	if provider == nil {
		return EnrichArtistsMBResult{}, errors.New("未启用支持艺术家别名查询的刮削源（MusicBrainz）")
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 30 {
		limit = 30
	}

	targets := make([]string, 0, len(req.Artists))
	if len(req.Artists) > 0 {
		seen := make(map[string]bool)
		for _, raw := range req.Artists {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			key := normalizeArtistKey(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, name)
			if len(targets) >= limit {
				break
			}
		}
	} else {
		lib, err := s.Library(ctx)
		if err != nil {
			return EnrichArtistsMBResult{}, err
		}
		existing, err := s.store.ListArtistAliases(ctx)
		if err != nil {
			return EnrichArtistsMBResult{}, err
		}
		hasMBID := make(map[string]bool, len(existing))
		for _, a := range existing {
			if a.MBID != "" {
				hasMBID[a.AliasKey] = true
			}
		}
		albumCounts := make(map[string]map[string]struct{})
		for _, tr := range lib.Tracks {
			if tr.Offline {
				continue
			}
			for _, name := range creditedArtistNames(tr) {
				if isCompoundArtistName(name) || isGenericArtistDir(name) || isVariousArtists(name) || hasMBID[normalizeArtistKey(name)] {
					continue
				}
				if albumCounts[name] == nil {
					albumCounts[name] = make(map[string]struct{})
				}
				albumCounts[name][tr.Group] = struct{}{}
			}
		}
		type cand struct {
			name   string
			albums int
		}
		cands := make([]cand, 0, len(albumCounts))
		for n, set := range albumCounts {
			cands = append(cands, cand{name: n, albums: len(set)})
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].albums != cands[j].albums {
				return cands[i].albums > cands[j].albums
			}
			return cands[i].name < cands[j].name
		})
		seenKey := make(map[string]bool)
		for _, c := range cands {
			key := normalizeArtistKey(c.name)
			if seenKey[key] {
				continue
			}
			seenKey[key] = true
			targets = append(targets, c.name)
			if len(targets) >= limit {
				break
			}
		}
	}

	res := EnrichArtistsMBResult{Queried: len(targets)}
	for _, name := range targets {
		if ctx.Err() != nil {
			break
		}
		info, err := provider.SearchArtist(ctx, name)
		if err != nil {
			if !errors.Is(err, scraper.ErrNotFound) {
				if res.Errors == nil {
					res.Errors = map[string]string{}
				}
				res.Errors[name] = err.Error()
			}
			continue
		}
		if _, err := s.saveArtistInfoAliases(ctx, info, name); err != nil {
			if res.Errors == nil {
				res.Errors = map[string]string{}
			}
			res.Errors[name] = err.Error()
			continue
		}
		res.Matched++
	}

	groups, _ := s.ArtistAliasGroups(ctx)
	res.Groups = groups
	return res, nil
}
