package music

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
)

// LibrarySummary provides lightweight library counts, scan state, and filter facets
// without transferring the full track list.
type LibrarySummary struct {
	Sources       []db.MusicSource      `json:"sources"`
	Scanning      bool                  `json:"scanning"`
	Warnings      []string              `json:"warnings"`
	TotalTracks   int                   `json:"totalTracks"`
	TotalAlbums   int                   `json:"totalAlbums"`
	Genres        []string              `json:"genres"`
	Years         []string              `json:"years"`
	Buckets       []string              `json:"buckets"`
	ArtistAliases []db.MusicArtistAlias `json:"artistAliases,omitempty"`
}

// CatalogQuery specifies filtering, sorting, and pagination parameters for music views.
type CatalogQuery struct {
	Query       string
	Sort        string
	Genre       string
	Year        string
	Bucket      string
	Cover       string
	Group       string
	Dir         string
	ReviewOnly  bool
	TrackArtist bool
	Original    bool
	Limit       int
	Offset      int
}

// AlbumCard is a summary entry for paginated album and review lists.
type AlbumCard struct {
	Group            string `json:"group"`
	Title            string `json:"title"`
	Album            string `json:"album"`
	Artist           string `json:"artist"`
	RawArtist        string `json:"rawArtist,omitempty"`
	Year             string `json:"year,omitempty"`
	Bucket           string `json:"bucket"`
	SamplePath       string `json:"samplePath"`
	TrackCount       int    `json:"trackCount"`
	CoverFileID      int    `json:"coverFileId"`
	HasCover         bool   `json:"hasCover"`
	HasMissingAlbum  bool   `json:"hasMissingAlbum,omitempty"`
	HasMissingArtist bool   `json:"hasMissingArtist,omitempty"`
	Offline          bool   `json:"offline,omitempty"`
}

// AlbumPage is a paginated response of AlbumCard items.
type AlbumPage struct {
	Items  []AlbumCard `json:"items"`
	Total  int         `json:"total"`
	Offset int         `json:"offset"`
	Limit  int         `json:"limit"`
	More   bool        `json:"more"`
}

// ArtistCard is a summary entry for paginated artist lists.
type ArtistCard struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	MBID        string `json:"mbid,omitempty"`
	AlbumCount  int    `json:"albumCount"`
	TrackCount  int    `json:"trackCount"`
	CoverFileID int    `json:"coverFileId"`
	HasCover    bool   `json:"hasCover"`
	Offline     bool   `json:"offline,omitempty"`
}

// ArtistPage is a paginated response of ArtistCard items.
type ArtistPage struct {
	Items  []ArtistCard `json:"items"`
	Total  int          `json:"total"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
	More   bool         `json:"more"`
}

// ArtistDetail returns a single artist's albums and tracks.
type ArtistDetail struct {
	Key    string      `json:"key"`
	Name   string      `json:"name"`
	MBID   string      `json:"mbid,omitempty"`
	Albums []AlbumCard `json:"albums"`
	Tracks []Track     `json:"tracks"`
}

// TrackPage is a paginated response of Track items.
type TrackPage struct {
	Items  []Track `json:"items"`
	Total  int     `json:"total"`
	Offset int     `json:"offset"`
	Limit  int     `json:"limit"`
	More   bool    `json:"more"`
}

// FolderEntry summarizes a single directory containing music tracks.
type FolderEntry struct {
	Key         string `json:"key"`
	Bucket      string `json:"bucket"`
	Dir         string `json:"dir"`
	TrackCount  int    `json:"trackCount"`
	CoverFileID int    `json:"coverFileId"`
	HasCover    bool   `json:"hasCover"`
	Offline     bool   `json:"offline,omitempty"`
}

func trackFromRow(row db.MusicTrackRow, offline bool) Track {
	return Track{
		ID:             row.ID,
		FileID:         row.FileID,
		Bucket:         row.Bucket,
		Path:           row.Path,
		Title:          row.Title,
		GeneratedTitle: row.GeneratedTitle,
		Artist:         row.Artist,
		Album:          row.Album,
		AlbumArtist:    row.AlbumArtist,
		Year:           row.Year,
		Genre:          row.Genre,
		Group:          row.Group,
		Disc:           row.Disc,
		Number:         row.Number,
		Start:          row.Start,
		End:            row.End,
		Cover:          row.Cover,
		Offline:        offline,
	}
}

func clampLimit(limit, def, maxVal int) int {
	if limit <= 0 {
		return def
	}
	if limit > maxVal {
		return maxVal
	}
	return limit
}

func (s *Service) extraArtistSearchTerms(ctx context.Context, query string, original bool) []string {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" || original {
		return nil
	}
	aliases, err := s.store.ListArtistAliases(ctx)
	if err != nil || len(aliases) == 0 {
		return nil
	}
	qNorm := normalizeArtistKey(query)
	matchedCanonicals := map[string]bool{}
	for _, a := range aliases {
		if strings.Contains(strings.ToLower(a.AliasName), q) ||
			strings.Contains(strings.ToLower(a.CanonicalName), q) ||
			(qNorm != "" && (strings.Contains(a.AliasKey, qNorm) || strings.Contains(normalizeArtistKey(a.CanonicalName), qNorm))) {
			matchedCanonicals[a.CanonicalName] = true
		}
	}
	if len(matchedCanonicals) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var terms []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			terms = append(terms, v)
		}
	}
	for _, a := range aliases {
		if matchedCanonicals[a.CanonicalName] {
			add(a.AliasName)
			add(a.CanonicalName)
		}
	}
	return terms
}

// LibrarySummary returns counts, scan status, warnings, and filter facets.
func (s *Service) LibrarySummary(ctx context.Context) (LibrarySummary, error) {
	sources, err := s.store.Sources()
	out := LibrarySummary{
		Sources:  sources,
		Warnings: []string{},
		Genres:   []string{},
		Years:    []string{},
		Buckets:  []string{},
	}
	if err != nil || len(sources) == 0 {
		return out, err
	}
	reports, active := s.scans.snapshot()
	out.Scanning = active
	for i, src := range sources {
		if i == 0 || sources[i-1].BucketID != src.BucketID {
			for _, issue := range reports[src.BucketID].warnings {
				out.Warnings = append(out.Warnings, issue.Bucket+issue.Path+"："+issue.Reason)
			}
		}
	}
	facets, err := s.store.QueryMusicFacets(ctx)
	if err != nil {
		return out, err
	}
	out.TotalTracks = facets.TotalTracks
	out.TotalAlbums = facets.TotalAlbums
	out.Genres = facets.Genres
	out.Years = facets.Years
	out.Buckets = facets.Buckets
	if aliases, aErr := s.store.ListArtistAliases(ctx); aErr == nil && len(aliases) > 0 {
		out.ArtistAliases = aliases
	}
	return out, nil
}

func resolveAlbumDisplayArtist(rawAlbumArtists, rawArtist string, aliasMap map[string]string) string {
	credits := map[string]bool{}
	var ordered []string
	for _, chunk := range strings.Split(rawAlbumArtists, ",") {
		for _, name := range splitAlbumArtists(chunk) {
			var resolved string
			if isVariousArtists(name) {
				resolved = "Various Artists"
			} else if aliasMap != nil {
				resolved = resolveArtistWithAliases(name, aliasMap)
			} else {
				resolved = name
			}
			if !credits[resolved] {
				credits[resolved] = true
				ordered = append(ordered, resolved)
			}
		}
	}
	if len(ordered) > 1 || credits["Various Artists"] {
		return "Various Artists"
	}
	if len(ordered) == 1 {
		return ordered[0]
	}
	rawArtist = strings.TrimSpace(rawArtist)
	if rawArtist == "" {
		return ""
	}
	if aliasMap != nil {
		return resolveArtistWithAliases(rawArtist, aliasMap)
	}
	return rawArtist
}

func albumFolderFallback(samplePath string) string {
	dir := path.Dir(samplePath)
	base := path.Base(dir)
	lower := strings.ToLower(base)
	for _, prefix := range []string{"disc", "disk", "cd"} {
		if strings.HasPrefix(lower, prefix) {
			parent := path.Base(path.Dir(dir))
			if parent != "." && parent != "/" && parent != "" {
				return parent
			}
		}
	}
	if base == "." || base == "/" {
		return ""
	}
	return base
}

// AlbumsPage returns a paginated list of albums (or review-needed albums).
func (s *Service) AlbumsPage(ctx context.Context, q CatalogQuery) (AlbumPage, error) {
	limit := clampLimit(q.Limit, 60, 200)
	offset := max(0, q.Offset)
	reports, _ := s.scans.snapshot()

	extra := s.extraArtistSearchTerms(ctx, q.Query, q.Original)
	rows, total, err := s.store.QueryMusicAlbums(ctx, db.MusicTrackFilter{
		Query:           q.Query,
		ExtraArtistLike: extra,
		Genre:           q.Genre,
		Year:            q.Year,
		Bucket:          q.Bucket,
		Cover:           q.Cover,
		ReviewOnly:      q.ReviewOnly,
		Sort:            q.Sort,
		Limit:           limit,
		Offset:          offset,
	})
	if err != nil {
		return AlbumPage{}, err
	}

	var aliasMap map[string]string
	if !q.Original {
		if aliases, aErr := s.store.ListArtistAliases(ctx); aErr == nil && len(aliases) > 0 {
			aliasMap = buildAliasMap(aliases)
		}
	}

	items := make([]AlbumCard, 0, len(rows))
	for _, row := range rows {
		displayArtist := resolveAlbumDisplayArtist(row.AlbumArtists, row.Artist, aliasMap)
		title := row.Album
		if title == "" && q.ReviewOnly {
			title = albumFolderFallback(row.SamplePath)
		}
		items = append(items, AlbumCard{
			Group:            row.Group,
			Title:            title,
			Album:            row.Album,
			Artist:           displayArtist,
			RawArtist:        row.Artist,
			Year:             row.Year,
			Bucket:           row.Bucket,
			SamplePath:       row.SamplePath,
			TrackCount:       row.TrackCount,
			CoverFileID:      row.CoverFileID,
			HasCover:         row.CoverFileID > 0,
			HasMissingAlbum:  row.HasMissingAlbum,
			HasMissingArtist: row.HasMissingArtist,
			Offline:          reports[row.BucketID].offline,
		})
	}
	return AlbumPage{
		Items:  items,
		Total:  total,
		Offset: offset,
		Limit:  limit,
		More:   offset+len(items) < total,
	}, nil
}

// TracksPage returns a paginated list of tracks.
func (s *Service) TracksPage(ctx context.Context, q CatalogQuery) (TrackPage, error) {
	limit := clampLimit(q.Limit, 60, 500)
	offset := max(0, q.Offset)
	reports, _ := s.scans.snapshot()

	extra := s.extraArtistSearchTerms(ctx, q.Query, q.Original)
	filter := db.MusicTrackFilter{
		Query:           q.Query,
		ExtraArtistLike: extra,
		Genre:           q.Genre,
		Year:            q.Year,
		Bucket:          q.Bucket,
		Cover:           q.Cover,
		Group:           q.Group,
		ReviewOnly:      q.ReviewOnly,
		Sort:            q.Sort,
		Limit:           limit,
		Offset:          offset,
	}
	if q.Dir != "" {
		// Dir can be "bucket" or "bucket/sub/dir"
		bucketName, subDir, hasSlash := strings.Cut(q.Dir, "/")
		filter.BucketName = bucketName
		if hasSlash && subDir != "" {
			filter.DirPrefix = "/" + subDir
		} else {
			filter.DirPrefix = "/"
		}
		// Bucket filter is already applied via BucketName
		filter.Bucket = ""
	}

	rows, total, err := s.store.QueryMusicTracks(ctx, filter)
	if err != nil {
		return TrackPage{}, err
	}
	items := make([]Track, 0, len(rows))
	for _, row := range rows {
		items = append(items, trackFromRow(row, reports[row.BucketID].offline))
	}
	return TrackPage{
		Items:  items,
		Total:  total,
		Offset: offset,
		Limit:  limit,
		More:   offset+len(items) < total,
	}, nil
}

// TracksByIDs returns published tracks matching the given IDs.
func (s *Service) TracksByIDs(ctx context.Context, ids []string) ([]Track, error) {
	reports, _ := s.scans.snapshot()
	rows, err := s.store.MusicTracksByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Track, 0, len(rows))
	for _, row := range rows {
		out = append(out, trackFromRow(row, reports[row.BucketID].offline))
	}
	return out, nil
}

// Folders returns all directories containing published music tracks.
func (s *Service) Folders(ctx context.Context) ([]FolderEntry, error) {
	reports, _ := s.scans.snapshot()
	rows, err := s.store.QueryMusicFolders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FolderEntry, 0, len(rows))
	for _, row := range rows {
		dir := row.Dir
		if dir == "" || dir == "." {
			dir = "/"
		}
		key := row.Bucket
		if dir != "/" {
			key = row.Bucket + "/" + strings.TrimPrefix(dir, "/")
		}
		out = append(out, FolderEntry{
			Key:         key,
			Bucket:      row.Bucket,
			Dir:         dir,
			TrackCount:  row.TrackCount,
			CoverFileID: row.CoverFileID,
			HasCover:    row.CoverFileID > 0,
			Offline:     reports[row.BucketID].offline,
		})
	}
	return out, nil
}

// ArtistsPage returns a paginated list of artists aggregated from compact SQL rows
// with full alias and compilation-artist resolution.
func (s *Service) ArtistsPage(ctx context.Context, q CatalogQuery) (ArtistPage, error) {
	limit := clampLimit(q.Limit, 60, 200)
	offset := max(0, q.Offset)
	reports, _ := s.scans.snapshot()

	aggs, err := s.store.QueryMusicArtistAggs(ctx, db.MusicTrackFilter{
		Genre:  q.Genre,
		Year:   q.Year,
		Bucket: q.Bucket,
		Cover:  q.Cover,
	})
	if err != nil {
		return ArtistPage{}, err
	}

	var aliasMap map[string]string
	mbidByCanonical := map[string]string{}
	aliasesByCanonical := map[string][]string{}
	if !q.Original {
		if aliases, aErr := s.store.ListArtistAliases(ctx); aErr == nil && len(aliases) > 0 {
			aliasMap = buildAliasMap(aliases)
			for _, a := range aliases {
				aliasesByCanonical[a.CanonicalName] = append(aliasesByCanonical[a.CanonicalName], a.AliasName)
				if a.MBID != "" {
					if prev, ok := mbidByCanonical[a.CanonicalName]; !ok || prev == a.MBID {
						mbidByCanonical[a.CanonicalName] = a.MBID
					} else {
						mbidByCanonical[a.CanonicalName] = ""
					}
				}
			}
		}
	}

	resolve := func(raw string) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		if aliasMap != nil {
			return resolveArtistWithAliases(trimmed, aliasMap)
		}
		return trimmed
	}

	// Pass 1: album credits per album_group (matches Web library.tsx semantics).
	albumCredits := map[string]map[string]bool{}
	for _, r := range aggs {
		if r.AlbumArtist == "" {
			continue
		}
		set := albumCredits[r.Group]
		if set == nil {
			set = map[string]bool{}
			albumCredits[r.Group] = set
		}
		for _, part := range splitAlbumArtists(r.AlbumArtist) {
			if isVariousArtists(part) {
				set["Various Artists"] = true
			} else {
				set[resolve(part)] = true
			}
		}
	}

	// Pass 2: group into artist buckets.
	type artistBucket struct {
		key         string
		albums      map[string]bool
		trackCount  int
		coverFileID int
		offline     bool
	}
	buckets := map[string]*artistBucket{}
	addTo := func(key string, r db.MusicArtistAggRow) {
		b := buckets[key]
		if b == nil {
			b = &artistBucket{key: key, albums: map[string]bool{}, offline: true}
			buckets[key] = b
		}
		b.albums[r.Group] = true
		b.trackCount += r.TrackCount
		if b.coverFileID == 0 && r.CoverFileID > 0 {
			b.coverFileID = r.CoverFileID
		}
		if !reports[r.BucketID].offline {
			b.offline = false
		}
	}

	for _, r := range aggs {
		var keys []string
		if q.TrackArtist && strings.TrimSpace(r.Artist) != "" {
			keys = []string{resolve(r.Artist)}
		} else if credits := albumCredits[r.Group]; len(credits) > 0 {
			for k := range credits {
				keys = append(keys, k)
			}
			if credits["Various Artists"] && strings.TrimSpace(r.Artist) != "" {
				perf := resolve(r.Artist)
				if !credits[perf] {
					keys = append(keys, perf)
				}
			}
		} else {
			if name := resolve(r.Artist); name != "" {
				keys = []string{name}
			} else {
				keys = []string{"\x00"}
			}
		}
		for _, k := range keys {
			addTo(k, r)
		}
	}

	term := strings.TrimSpace(strings.ToLower(q.Query))
	termNorm := normalizeArtistKey(q.Query)
	cards := make([]ArtistCard, 0, len(buckets))
	for _, b := range buckets {
		if term != "" {
			matched := strings.Contains(strings.ToLower(b.key), term) ||
				(termNorm != "" && strings.Contains(normalizeArtistKey(b.key), termNorm))
			if !matched {
				for _, al := range aliasesByCanonical[b.key] {
					if strings.Contains(strings.ToLower(al), term) ||
						(termNorm != "" && strings.Contains(normalizeArtistKey(al), termNorm)) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		cards = append(cards, ArtistCard{
			Key:         b.key,
			Name:        b.key,
			MBID:        mbidByCanonical[b.key],
			AlbumCount:  len(b.albums),
			TrackCount:  b.trackCount,
			CoverFileID: b.coverFileID,
			HasCover:    b.coverFileID > 0,
			Offline:     b.offline,
		})
	}

	sort.Slice(cards, func(i, j int) bool {
		a, b := cards[i], cards[j]
		ua, ub := a.Key == "\x00", b.Key == "\x00"
		if ua != ub {
			return !ua
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		switch q.Sort {
		case "name_desc":
			return la > lb
		case "albums_desc":
			if a.AlbumCount != b.AlbumCount {
				return a.AlbumCount > b.AlbumCount
			}
			return la < lb
		case "tracks_desc":
			if a.TrackCount != b.TrackCount {
				return a.TrackCount > b.TrackCount
			}
			return la < lb
		default:
			return la < lb
		}
	})

	total := len(cards)
	if offset >= total {
		return ArtistPage{Items: []ArtistCard{}, Total: total, Offset: offset, Limit: limit, More: false}, nil
	}
	end := min(offset+limit, total)
	page := cards[offset:end]
	return ArtistPage{
		Items:  page,
		Total:  total,
		Offset: offset,
		Limit:  limit,
		More:   end < total,
	}, nil
}

// ArtistDetail returns all albums and tracks belonging to a single artist.
func (s *Service) ArtistDetail(ctx context.Context, name string, q CatalogQuery) (ArtistDetail, error) {
	reports, _ := s.scans.snapshot()

	var aliasMap map[string]string
	mbid := ""
	var searchTerms []string
	if !q.Original {
		if aliases, aErr := s.store.ListArtistAliases(ctx); aErr == nil && len(aliases) > 0 {
			aliasMap = buildAliasMap(aliases)
			canonical := name
			if name != "\x00" && !isVariousArtists(name) {
				canonical = resolveArtistWithAliases(name, aliasMap)
			}
			name = canonical
			for _, a := range aliases {
				if a.CanonicalName == canonical {
					searchTerms = append(searchTerms, a.AliasName)
					if a.MBID != "" {
						if mbid == "" {
							mbid = a.MBID
						} else if mbid != a.MBID {
							mbid = ""
						}
					}
				}
			}
		}
	}

	resolve := func(raw string) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		if aliasMap != nil {
			return resolveArtistWithAliases(trimmed, aliasMap)
		}
		return trimmed
	}

	filter := db.MusicTrackFilter{
		Genre:  q.Genre,
		Year:   q.Year,
		Bucket: q.Bucket,
		Cover:  q.Cover,
		Limit:  10000,
		Offset: 0,
	}
	if name != "\x00" && !isVariousArtists(name) {
		searchTerms = append(searchTerms, name)
		filter.ArtistTerms = searchTerms
	}

	rows, _, err := s.store.QueryMusicTracks(ctx, filter)
	if err != nil {
		return ArtistDetail{}, err
	}

	// Compute album credits for candidate groups.
	albumCredits := map[string]map[string]bool{}
	for _, r := range rows {
		if r.AlbumArtist == "" {
			continue
		}
		set := albumCredits[r.Group]
		if set == nil {
			set = map[string]bool{}
			albumCredits[r.Group] = set
		}
		for _, part := range splitAlbumArtists(r.AlbumArtist) {
			if isVariousArtists(part) {
				set["Various Artists"] = true
			} else {
				set[resolve(part)] = true
			}
		}
	}

	target := name
	if isVariousArtists(target) {
		target = "Various Artists"
	}

	var matched []Track
	byAlbum := map[string][]Track{}
	for _, r := range rows {
		var keys []string
		if q.TrackArtist && strings.TrimSpace(r.Artist) != "" {
			keys = []string{resolve(r.Artist)}
		} else if credits := albumCredits[r.Group]; len(credits) > 0 {
			for k := range credits {
				keys = append(keys, k)
			}
			if credits["Various Artists"] && strings.TrimSpace(r.Artist) != "" {
				perf := resolve(r.Artist)
				if !credits[perf] {
					keys = append(keys, perf)
				}
			}
		} else {
			if resolved := resolve(r.Artist); resolved != "" {
				keys = []string{resolved}
			} else {
				keys = []string{"\x00"}
			}
		}
		hit := false
		for _, k := range keys {
			if k == target {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		t := trackFromRow(r, reports[r.BucketID].offline)
		matched = append(matched, t)
		byAlbum[t.Group] = append(byAlbum[t.Group], t)
	}

	albums := make([]AlbumCard, 0, len(byAlbum))
	for groupKey, list := range byAlbum {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Disc != list[j].Disc {
				return list[i].Disc < list[j].Disc
			}
			if list[i].Number != list[j].Number {
				return list[i].Number < list[j].Number
			}
			return list[i].Path < list[j].Path
		})
		byAlbum[groupKey] = list
		first := list[0]
		coverID := 0
		year := ""
		offline := true
		for _, t := range list {
			if coverID == 0 && t.Cover {
				coverID = t.FileID
			}
			if year == "" && strings.TrimSpace(t.Year) != "" {
				year = strings.TrimSpace(t.Year)
			}
			if !t.Offline {
				offline = false
			}
		}
		albums = append(albums, AlbumCard{
			Group:       groupKey,
			Title:       first.Album,
			Album:       first.Album,
			Artist:      resolveAlbumDisplayArtist(first.AlbumArtist, first.Artist, aliasMap),
			RawArtist:   first.Artist,
			Year:        year,
			Bucket:      first.Bucket,
			SamplePath:  first.Path,
			TrackCount:  len(list),
			CoverFileID: coverID,
			HasCover:    coverID > 0,
			Offline:     offline,
		})
	}
	sort.Slice(albums, func(i, j int) bool {
		ha, hb := albums[i].Album != "", albums[j].Album != ""
		if ha != hb {
			return ha
		}
		return strings.ToLower(albums[i].Title) < strings.ToLower(albums[j].Title)
	})

	orderedTracks := make([]Track, 0, len(matched))
	for _, a := range albums {
		orderedTracks = append(orderedTracks, byAlbum[a.Group]...)
	}
	return ArtistDetail{
		Key:    target,
		Name:   target,
		MBID:   mbid,
		Albums: albums,
		Tracks: orderedTracks,
	}, nil
}
