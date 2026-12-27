package media

import (
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ParsedMedia holds structured hints extracted from a media file path and folder hierarchy.
type ParsedMedia struct {
	Title          string            `json:"title,omitempty"`
	AlternateTitle string            `json:"alternateTitle,omitempty"`
	Year           int               `json:"year,omitempty"`
	Season         int               `json:"season"`
	Episode        int               `json:"episode"`
	EndEpisode     int               `json:"endEpisode,omitempty"`
	ExternalIDs    map[string]string `json:"externalIds,omitempty"`
}

var (
	// External provider IDs embedded in folder or file names (Emby / Jellyfin / Plex conventions):
	// [tmdbid=27205], {tmdb-27205}, (tmdb-27205), [imdbid=tt1375666], {imdb-tt1375666}, [tt1375666], [tvdbid=81189]
	extIDWrappedPattern = regexp.MustCompile(`(?i)[\[\(\{]\s*(?:(tmdb|tvdb)(?:id)?\s*[:=\-]\s*(\d+)|(imdb)(?:id)?\s*[:=\-]\s*(tt\d{5,10})|(tt\d{7,10}))\s*[\]\)\}]`)
	extIDDirectPattern  = regexp.MustCompile(`(?i)^(?:(tmdb|tvdb)(?:id)?\s*[:=\-]\s*(\d+)|(imdb)(?:id)?\s*[:=\-]\s*(tt\d{5,10})|(tt\d{7,10}))$`)
	tmdbURLPattern      = regexp.MustCompile(`(?i)themoviedb\.org/(movie|tv)/(\d+)`)
	imdbURLPattern      = regexp.MustCompile(`(?i)imdb\.com/title/(tt\d{5,10})`)

	// Dedicated season directory patterns (safe to use for showFolder detection).
	dedicatedSeasonEngPattern = regexp.MustCompile(`(?i)^(?:season|series)[ ._-]*(\d{1,3})(?:[ ._-]*(?:\((?:19|20)\d\d\)|\[[^\]]*\]|complete|full|part[ ._-]*\d+|[\-–—].*)?)?$`)
	dedicatedSeasonShortPat   = regexp.MustCompile(`(?i)^s(\d{1,2})(?:[ ._-]*(?:\((?:19|20)\d\d\)|\[[^\]]*\]|complete|full)?)?$`)
	dedicatedSeasonCNPattern  = regexp.MustCompile(`^第\s*([0-9零〇一二两三四五六七八九十百]{1,4})\s*[季部期](?:[ ._-]*(?:\((?:19|20)\d\d\)|\[[^\]]*\]|全集|完结)?)?$`)

	// Trailing season suffix inside a show/season directory name (used only to infer season number).
	embeddedSeasonEngPattern = regexp.MustCompile(`(?i)(?:^|[\s._(\[-])(?:season[ ._-]*(\d{1,3})|s(\d{1,2}))(?:$|[\s._)\]-])`)
	embeddedSeasonCNPattern  = regexp.MustCompile(`第\s*([0-9零〇一二两三四五六七八九十百]{1,4})\s*[季部期]`)

	// Episode patterns ordered from highest to lowest confidence.
	// 1. S01E02, S01.E02, S01_E02, S01 - E02, S01E02-E03, S01E02E03, S01E02-03, S01E02v2
	epSxxExxPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,3})(?:[ ._-]+|[ ._-]*-[ ._-]*)?e(\d{1,4})(?:v\d)?(?:(?:\s*-\s*e?|\s*e)(\d{1,4}))?(?:$|[^a-z0-9])`)
	// 2. Season 01 Episode 02
	epSeasonWordPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])season[ ._-]*(\d{1,3})[ ._-]+(?:episode|ep)[ ._-]*(\d{1,4})(?:(?:\s*-\s*(?:ep|e)?)(\d{1,4}))?(?:$|[^a-z0-9])`)
	// 3. 1x02, 01x02, 1x02-03, 1x02-1x03 (bounded to <=99 season so 1920x1080 never matches)
	epNxNNPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{1,4})(?:(?:\s*-\s*(?:\d{1,2}x)?)(\d{1,4}))?(?:$|[^a-z0-9])`)
	// 4. Chinese season + episode: 第1季第2集, 第一季第二话, S01第02集
	epCNSeasonEpPattern = regexp.MustCompile(`(?i)(?:第\s*([0-9零〇一二两三四五六七八九十百]{1,4})\s*[季部期]|s(\d{1,2}))[\s._-]*第\s*([0-9零〇一二两三四五六七八九十百]{1,4})(?:\s*[-~～到至]\s*([0-9零〇一二两三四五六七八九十百]{1,4}))?\s*[集话話回期]`)
	// 5. Specials: SP01, SP 01, OVA01, OAD01
	epSpecialPattern = regexp.MustCompile(`(?i)(?:^|[\s._(\[【\-])(?:sp|ova|oad)[ ._-]*(\d{1,3})(?:v\d)?(?:$|[\s._)\]】\-])`)
	// 6. Explicit episode-only: EP01, Ep.01, E01, Episode 01, EP01-EP02
	epExplicitPattern = regexp.MustCompile(`(?i)(?:^|[\s._(\[【\-])(?:episode|ep\.?|e)[ ._-]*(\d{1,4})(?:v\d)?(?:(?:\s*-\s*(?:ep\.?|e)?)(\d{1,4}))?(?:$|[\s._)\]】\-])`)
	// 7. Chinese episode-only: 第01集, 第1话, 第一集, 第1-2集 (caller guards against 全12集 / 共12集)
	epCNOnlyPattern = regexp.MustCompile(`第\s*([0-9零〇一二两三四五六七八九十百]{1,4})(?:\s*[-~～到至]\s*([0-9零〇一二两三四五六七八九十百]{1,4}))?\s*[集话話回期]`)
	// 8. Anime/fansub bracketed episode: [01], [01v2], [01-02], 【01】
	epBracketPattern = regexp.MustCompile(`[\[【]\s*(\d{1,3})(?:v\d)?(?:\s*-\s*(\d{1,3}))?\s*[\]】]`)
	// 9. Anime/fansub dashed episode: " - 01 ", " - 01v2 [1080p]", " - 01-02"
	epDashPattern = regexp.MustCompile(`(?i)\s+[-–—]\s+(\d{1,3})(?:v\d)?(?:\s*-\s*(\d{1,3}))?(?:$|[\s.\[_(【])`)
	// 10. Trailing or pre-tag standalone 2-3 digit episode number: Show.Name.01.1080p
	epStandalonePattern = regexp.MustCompile(`(?i)(?:^|[\s._\-])(\d{2,3})(?:v\d)?(?:$|[\s._(\[【\-])`)

	// Leading fansub/site bracket tags: [VCB-Studio], 【幻樱字幕组】, [电影天堂www.dy2018.com]
	leadingBracketPattern = regexp.MustCompile(`^\s*[\[【]([^\]】]+)[\]】]\s*`)
	// Remaining bracketed blocks: [1080p], (BDrip), 【双语】
	anyBracketPattern = regexp.MustCompile(`[\[\(【][^\]\)】]*[\]\)】]`)
	// CRC32 checksum in brackets: [A1B2C3D4]
	crcBracketPattern = regexp.MustCompile(`(?i)[\[\(][0-9a-f]{8}[\]\)]`)

	// Year candidate: 4-digit year 1900..2099 with optional surrounding parens/brackets.
	// Trailing boundary is checked in code so adjacent years like "1917.2019." both match.
	yearCandidatePattern = regexp.MustCompile(`(?:^|[\s._\-])([\(\[【])?((?:19|20)\d\d)([\)\]】])?`)

	// Comprehensive release / technical / Chinese tag truncation pattern.
	// Matches from the first technical token to the end of the string.
	techTagPattern = regexp.MustCompile(`(?i)(?:^|[\s._(\[【\-])(?:` +
		// Resolutions & dimensions
		`4320p|2160p|1440p|1080p|1080i|720p|576p|576i|480p|360p|4k|8k|uhd|fhd|hd|sd|1920x1080|3840x2160|1280x720|` +
		// Sources & streaming platforms
		`blu-?ray|bdremux|bdrip|brrip|bdmv|remux|web-?dl|webrip|hdtv|pdtv|dvdrip|dvdremux|dvd|hdrip|hdcam|cam|tc|ts|scr|screener|r5|` +
		`netflix|nf|amzn|amazon|dsnp|disney\+?|atvp|hmax|hulu|baha|bilibili|iqiyi|youku|wetv|myvideo|crunchyroll|` +
		// Video codecs, HDR & bit depth
		`x264|x265|h\.?264|h\.?265|avc|hevc|av1|vp9|xvid|divx|vc-?1|mpeg2|` +
		`hdr10\+|hdr10plus|hdr10|hdr|hlg|dovi|dv|dolby\.?vision|sdr|10bit|8bit|12bit|hi10p|ma10p|60fps|120fps|24fps|30fps|3d|hsbs|sbs|hou|` +
		// Audio codecs & channels
		`aac\d*(?:\.\d)?|ac3|eac3|ddp\d*(?:\.\d)?|dd\+|dd\d\.\d|dts(?:-?hd)?|dtshd|dts-?x|dtsx|truehd|atmos|flac|lpcm|pcm|opus|mp3|vorbis|2audio|3audio|dual-?audio|multi|` +
		// Editions & release flags
		`proper|repack|rerip|internal|limited|extended|unrated|uncut|uncensored|directors?\.?cut|theatrical|final\.?cut|ultimate\.?edition|special\.?edition|collectors?\.?edition|remastered|restored|criterion|imax|open\.?matte|hybrid|complete|` +
		// Fansub / language / subtitle tags
		`chs&cht|chs|cht|gb|big5|sub|subs|raw|raws|bd|` +
		// Chinese release tags
		`国语|粤语|国粤双语|国英双语|双语|多音轨|中字|中文字幕|简中|繁中|简繁|简繁英|内封|内嵌|硬字幕|特效字幕|无水印|未删减|加长版|导演剪辑版|修复版|高码版|高帧率|杜比视界|杜比全景声|全集|完结|全\d+集|共\d+集` +
		`)(?:$|[\s._)\]】\-].*$)`)

	// Attached Chinese/HD release suffixes without delimiter, e.g. 流浪地球2HD国语中字
	attachedReleaseTagPattern = regexp.MustCompile(`(?i)(?:HD|BD|4K|1080P|720P)?(?:国粤双语|国英双语|国语中字|粤语中字|双语中字|中英双字|中文字幕|国语|粤语|中字|未删减|加长版|修复版|无水印).*$`)

	// Trailing release group: "-SPARKS", "-QHstudIo", "@ADWeb" (only ASCII word after hyphen/at).
	trailingGroupPattern = regexp.MustCompile(`\s*[-@][A-Za-z0-9]{2,20}$`)

	// Generic video filenames that carry no title information; fall back to parent folder name.
	genericStemPattern = regexp.MustCompile(`(?i)^(?:movie|video|film|feature|main|index|disc\s*\d*|disk\s*\d*|cd\s*\d*|dvd\s*\d*|part\s*\d*|pt\s*\d*|\d{4,6})$`)

	// Non-title Latin suffix tokens that should not trigger bilingual splitting.
	romanOrTagOnlyPattern = regexp.MustCompile(`(?i)^(?:i|ii|iii|iv|v|vi|vii|viii|ix|x|tv|ova|oad|sp|s\d+|part\s*\d+|vol\.?\s*\d+|\d+)$`)

	// Season/part prefix before standalone number that disqualifies it as an episode number.
	nonEpisodePrefixPattern = regexp.MustCompile(`(?i)(?:part|pt|vol|volume|disc|disk|cd|ver|version|season|series|s|chapter|ch)[ ._-]*$`)
)

// ParseMediaPath extracts clean title, alternate title, year, season/episode numbers,
// and embedded external IDs from a media item's kind, relative path, and source root name.
func ParseMediaPath(kind, relPath, sourceRootName string) ParsedMedia {
	relPath = strings.TrimSpace(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(relPath, "\\", "/")), "/"))
	if relPath == "." {
		relPath = ""
	}

	switch kind {
	case "movie":
		return parseMoviePath(relPath, sourceRootName)
	case "show":
		name := path.Base(relPath)
		if relPath == "" || relPath == "." {
			name = sourceRootName
		}
		parsed := parseVideoName(name, "show")
		return parsed
	case "episode":
		return parseEpisodePath(relPath, sourceRootName)
	default:
		name := path.Base(relPath)
		if relPath == "" || relPath == "." {
			name = sourceRootName
		}
		return parseVideoName(name, kind)
	}
}

// ParseItemForScrape builds a ParsedMedia suggestion for an existing catalog Item
// (taking into account its parent Show and Source root name).
func ParseItemForScrape(item Item, show *Item, src Source) ParsedMedia {
	rootName := ""
	if src.Path != "" {
		rootName = filepath.Base(src.Path)
	}
	if rootName == "" || rootName == "." || rootName == "/" {
		rootName = src.Name
	}

	if item.Kind == "episode" {
		epParsed := ParseMediaPath("episode", item.Path, rootName)
		if item.Season >= 0 {
			epParsed.Season = item.Season
		}
		if item.Episode >= 0 {
			epParsed.Episode = item.Episode
		}
		if item.EndEpisode > epParsed.EndEpisode {
			epParsed.EndEpisode = item.EndEpisode
		}
		if show != nil {
			var showParsed ParsedMedia
			if show.Virtual {
				showParsed = parseVideoName(show.Title, "show")
			} else {
				showParsed = ParseMediaPath("show", show.Path, rootName)
			}
			// Prefer show's NFO title/year if it already has an NFO, otherwise parsed show folder.
			if show.NFO != "" && strings.TrimSpace(show.Title) != "" {
				epParsed.Title = first(show.Original, show.Title)
				if show.Original != "" && show.Title != "" && show.Original != show.Title {
					epParsed.AlternateTitle = show.Title
				}
				if y, err := strconv.Atoi(strings.TrimSpace(show.Year)); err == nil && y > 1800 {
					epParsed.Year = y
				}
			} else if showParsed.Title != "" {
				epParsed.Title = showParsed.Title
				epParsed.AlternateTitle = showParsed.AlternateTitle
				if showParsed.Year > 0 {
					epParsed.Year = showParsed.Year
				}
			}
			epParsed.ExternalIDs = mergeExternalIDs(showParsed.ExternalIDs, show.ExternalIDs, epParsed.ExternalIDs)
		}
		epParsed.ExternalIDs = mergeExternalIDs(epParsed.ExternalIDs, item.ExternalIDs)
		return epParsed
	}

	var parsed ParsedMedia
	if item.Kind == "show" && item.Virtual {
		parsed = parseVideoName(item.Title, "show")
	} else {
		parsed = ParseMediaPath(item.Kind, item.Path, rootName)
	}
	if parsed.Year == 0 && item.Year != "" {
		if y, err := strconv.Atoi(strings.TrimSpace(item.Year)); err == nil && y > 1800 {
			parsed.Year = y
		}
	}
	parsed.ExternalIDs = mergeExternalIDs(parsed.ExternalIDs, item.ExternalIDs)
	return parsed
}

func parseMoviePath(relPath, sourceRootName string) ParsedMedia {
	if relPath == "" {
		return parseVideoName(sourceRootName, "movie")
	}
	dir, name := path.Split(relPath)
	dir = path.Clean(dir)
	// BluRay structure: <disc>/BDMV/STREAM/00001.m2ts -> parse <disc>
	if strings.EqualFold(path.Base(dir), "STREAM") && strings.EqualFold(path.Base(path.Dir(dir)), "BDMV") {
		disc := path.Dir(path.Dir(dir))
		discName := path.Base(disc)
		if disc == "." || disc == "" {
			discName = sourceRootName
		}
		return parseVideoName(discName, "movie")
	}

	stem := stripVideoExt(name)
	fileParsed := parseVideoName(stem, "movie")

	// Also inspect parent directory if movie is inside a dedicated folder.
	if dir != "." && dir != "" {
		dirName := path.Base(dir)
		dirParsed := parseVideoName(dirName, "movie")
		fileParsed.ExternalIDs = mergeExternalIDs(dirParsed.ExternalIDs, fileParsed.ExternalIDs)
		if genericStemPattern.MatchString(strings.TrimSpace(stem)) || fileParsed.Title == "" {
			if dirParsed.Title != "" {
				fileParsed.Title = dirParsed.Title
				fileParsed.AlternateTitle = dirParsed.AlternateTitle
			}
		}
		if fileParsed.Year == 0 && dirParsed.Year > 0 {
			fileParsed.Year = dirParsed.Year
		}
		if fileParsed.AlternateTitle == "" && dirParsed.AlternateTitle != "" && strings.EqualFold(fileParsed.Title, dirParsed.Title) {
			fileParsed.AlternateTitle = dirParsed.AlternateTitle
		}
	}
	return fileParsed
}

func parseEpisodePath(relPath, sourceRootName string) ParsedMedia {
	out := ParsedMedia{Season: -1, Episode: -1}
	if relPath == "" {
		return out
	}
	dir, name := path.Split(relPath)
	dir = path.Clean(dir)
	stem := stripVideoExt(name)

	fileParsed := parseVideoName(stem, "episode")
	out = fileParsed

	// Infer season from parent directory if filename didn't specify one.
	if out.Season < 0 && dir != "." && dir != "" {
		if s, ok := extractSeasonFromDir(path.Base(dir)); ok {
			out.Season = s
		}
	}
	// Emby/Jellyfin convention: if episode number was found but no season anywhere, default to Season 1.
	if out.Episode >= 0 && out.Season < 0 {
		out.Season = 1
	}

	// Find show folder (skip dedicated season folder if present).
	showDir := dir
	if dir != "." && dir != "" {
		if _, ok := isDedicatedSeasonDir(path.Base(dir)); ok {
			showDir = path.Dir(dir)
		}
	}
	showName := ""
	if showDir != "." && showDir != "" {
		showName = path.Base(showDir)
	} else {
		showName = sourceRootName
	}
	if showName != "" {
		showParsed := parseVideoName(showName, "show")
		out.ExternalIDs = mergeExternalIDs(showParsed.ExternalIDs, out.ExternalIDs)
		if showParsed.Title != "" && (out.Title == "" || genericStemPattern.MatchString(out.Title)) {
			out.Title = showParsed.Title
			out.AlternateTitle = showParsed.AlternateTitle
		}
		if out.Year == 0 && showParsed.Year > 0 {
			out.Year = showParsed.Year
		}
	}
	return out
}

// parseVideoName parses a single file stem or directory name into ParsedMedia.
func parseVideoName(raw, kind string) ParsedMedia {
	out := ParsedMedia{Season: -1, Episode: -1}
	s := strings.TrimSpace(raw)
	if s == "" {
		return out
	}
	s = stripVideoExt(s)

	// 1. Extract and strip embedded external IDs ([tmdbid=123], {imdb-tt1234567}, etc.).
	s, out.ExternalIDs = extractExternalIDs(s)

	// 2. For episodes (or shows), detect episode numbers before stripping brackets
	// because anime releases often put episode numbers in brackets like [01].
	epCut := -1
	if kind == "episode" || kind == "show" {
		season, episode, endEp, matchStart := parseEpisodeNumbers(s)
		out.Season = season
		out.Episode = episode
		out.EndEpisode = endEp
		if matchStart >= 0 {
			epCut = matchStart
		}
	}

	// Truncate everything from the episode marker onward when extracting the title.
	titlePart := s
	if epCut > 0 {
		titlePart = s[:epCut]
	} else if epCut == 0 {
		titlePart = ""
	}

	// 3. Strip leading fansub / site brackets like [VCB-Studio] or 【幻樱字幕组】.
	// Guard: if stripping all leading brackets would leave nothing meaningful
	// (e.g. "【我推的孩子】"), unwrap the bracket instead of deleting it.
	titlePart = stripLeadingBrackets(titlePart)

	// 4. Strip CRC32 brackets like [A1B2C3D4].
	titlePart = crcBracketPattern.ReplaceAllString(titlePart, " ")

	// 5. Smart year detection: prefer parenthesized/bracketed year or the last valid year
	// after the start of the title (so "1917.2019.1080p" -> title "1917", year 2019;
	// "Blade.Runner.2049.2017.2160p" -> title "Blade Runner 2049", year 2017).
	titlePart, out.Year = extractAndCutYear(titlePart)

	// 6. Strip technical/release tags from the first tag onward.
	if loc := techTagPattern.FindStringIndex(titlePart); loc != nil && loc[0] > 0 {
		titlePart = titlePart[:loc[0]]
	}
	// Also strip attached Chinese release suffixes without spaces (e.g. 流浪地球2HD国语中字).
	if loc := attachedReleaseTagPattern.FindStringIndex(titlePart); loc != nil && loc[0] > 0 {
		titlePart = titlePart[:loc[0]]
	}

	// 7. Remove remaining bracketed noise like [4K HDR], (BDrip), 【双语】.
	cleaned := anyBracketPattern.ReplaceAllString(titlePart, " ")
	if strings.TrimSpace(cleaned) != "" {
		titlePart = cleaned
	} else {
		// Entire remaining title was inside brackets; unwrap them.
		titlePart = strings.NewReplacer("[", " ", "]", " ", "(", " ", ")", " ", "【", " ", "】", " ").Replace(titlePart)
	}

	// 8. For show folder names, also strip trailing season marker (e.g. "Breaking Bad Season 2").
	if kind == "show" {
		if loc := embeddedSeasonEngPattern.FindStringIndex(titlePart); loc != nil && loc[0] > 0 {
			titlePart = titlePart[:loc[0]]
		}
		if loc := embeddedSeasonCNPattern.FindStringIndex(titlePart); loc != nil && loc[0] > 0 {
			titlePart = titlePart[:loc[0]]
		}
	}

	// 9. Strip trailing release group suffix like "-SPARKS" if still present.
	titlePart = trailingGroupPattern.ReplaceAllString(titlePart, "")

	// 10. Normalize delimiters and whitespace.
	titlePart = normalizeTitleText(titlePart)

	// 11. Split bilingual titles (e.g. "流浪地球2 The Wandering Earth II") into primary + alternate.
	out.Title, out.AlternateTitle = splitBilingualTitle(titlePart)
	return out
}

// isDedicatedSeasonDir reports whether a folder name is strictly a season folder
// (e.g. "Season 01", "S02", "第一季", "Specials", "SP"), safe for showFolder hierarchy detection.
func isDedicatedSeasonDir(name string) (int, bool) {
	s := strings.TrimSpace(name)
	if s == "" {
		return -1, false
	}
	lower := strings.ToLower(s)
	switch lower {
	case "specials", "special", "sp", "sps", "ova", "ovas", "oad", "oads", "特别篇", "特典", "番外", "番外篇":
		return 0, true
	}
	if m := dedicatedSeasonEngPattern.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 {
			return n, true
		}
	}
	if m := dedicatedSeasonShortPat.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 {
			return n, true
		}
	}
	if m := dedicatedSeasonCNPattern.FindStringSubmatch(s); m != nil {
		if n, ok := parseChineseOrArabicInt(m[1]); ok && n >= 0 {
			return n, true
		}
	}
	return -1, false
}

// extractSeasonFromDir extracts a season number from either a dedicated season folder
// or a show folder with an embedded season suffix (e.g. "权力的游戏 第二季", "Show.S02.1080p").
func extractSeasonFromDir(name string) (int, bool) {
	if s, ok := isDedicatedSeasonDir(name); ok {
		return s, true
	}
	s := strings.TrimSpace(name)
	if s == "" {
		return -1, false
	}
	if m := embeddedSeasonEngPattern.FindStringSubmatch(s); m != nil {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return n, true
		}
	}
	if m := embeddedSeasonCNPattern.FindStringSubmatch(s); m != nil {
		if n, ok := parseChineseOrArabicInt(m[1]); ok && n >= 0 {
			return n, true
		}
	}
	return -1, false
}

// hasStrongEpisodeSignal reports whether a filename stem contains an explicit episode
// pattern (patterns 1-9, excluding bare trailing numbers) suitable for classifying files
// inside a mixed movie+show folder without misclassifying movies like "Ocean's 11".
func hasStrongEpisodeSignal(stem string) bool {
	_, ep, _, _ := parseEpisodeNumbersMode(stem, false)
	return ep >= 0
}

// normalizeShowGroupKey returns a stable lowercase alphanumeric/CJK key for grouping
// loose episodes from the same show inside a flat multi-show directory.
func normalizeShowGroupKey(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sanitizeSidecarPrefix converts a virtual show title into a safe filename prefix
// for per-show sidecar NFO and artwork inside a shared directory.
func sanitizeSidecarPrefix(title string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b.WriteByte(' ')
		default:
			if r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
	s := multiSpacePattern.ReplaceAllString(strings.TrimSpace(b.String()), " ")
	s = strings.Trim(s, ". ")
	if s == "" {
		return "show"
	}
	return s
}

// parseEpisodeNumbers extracts (season, episode, endEpisode, matchStart) from a filename stem.
// Season is -1 when only an episode number is present; Episode is -1 when no episode number is found.
func parseEpisodeNumbers(stem string) (season, episode, endEpisode, matchStart int) {
	return parseEpisodeNumbersMode(stem, true)
}

func parseEpisodeNumbersMode(stem string, allowStandalone bool) (season, episode, endEpisode, matchStart int) {
	season, episode, endEpisode, matchStart = -1, -1, 0, -1
	if strings.TrimSpace(stem) == "" {
		return
	}

	// 1. Standard S01E02 / S01.E02 / S01E02-E03 / S01E02E03
	if idx := epSxxExxPattern.FindStringSubmatchIndex(stem); idx != nil {
		ss, _ := strconv.Atoi(stem[idx[2]:idx[3]])
		ep, _ := strconv.Atoi(stem[idx[4]:idx[5]])
		end := 0
		if idx[6] >= 0 && idx[7] >= 0 {
			if v, err := strconv.Atoi(stem[idx[6]:idx[7]]); err == nil && v > ep {
				end = v
			}
		}
		return ss, ep, end, idx[0]
	}

	// 2. Season 01 Episode 02
	if idx := epSeasonWordPattern.FindStringSubmatchIndex(stem); idx != nil {
		ss, _ := strconv.Atoi(stem[idx[2]:idx[3]])
		ep, _ := strconv.Atoi(stem[idx[4]:idx[5]])
		end := 0
		if idx[6] >= 0 && idx[7] >= 0 {
			if v, err := strconv.Atoi(stem[idx[6]:idx[7]]); err == nil && v > ep {
				end = v
			}
		}
		return ss, ep, end, idx[0]
	}

	// 3. 1x02 / 01x02-03
	if idx := epNxNNPattern.FindStringSubmatchIndex(stem); idx != nil {
		ss, _ := strconv.Atoi(stem[idx[2]:idx[3]])
		ep, _ := strconv.Atoi(stem[idx[4]:idx[5]])
		end := 0
		if idx[6] >= 0 && idx[7] >= 0 {
			if v, err := strconv.Atoi(stem[idx[6]:idx[7]]); err == nil && v > ep {
				end = v
			}
		}
		return ss, ep, end, idx[0]
	}

	// 4. Chinese season + episode: 第1季第2集 / S01第02集
	if idx := epCNSeasonEpPattern.FindStringSubmatchIndex(stem); idx != nil {
		ss := -1
		if idx[2] >= 0 && idx[3] >= 0 {
			if v, ok := parseChineseOrArabicInt(stem[idx[2]:idx[3]]); ok {
				ss = v
			}
		} else if idx[4] >= 0 && idx[5] >= 0 {
			if v, err := strconv.Atoi(stem[idx[4]:idx[5]]); err == nil {
				ss = v
			}
		}
		ep, ok := parseChineseOrArabicInt(stem[idx[6]:idx[7]])
		if ok && ss >= 0 {
			end := 0
			if idx[8] >= 0 && idx[9] >= 0 {
				if v, ok2 := parseChineseOrArabicInt(stem[idx[8]:idx[9]]); ok2 && v > ep {
					end = v
				}
			}
			return ss, ep, end, idx[0]
		}
	}

	// 5. Specials: SP01, OVA01, OAD01 -> Season 0
	if idx := epSpecialPattern.FindStringSubmatchIndex(stem); idx != nil {
		ep, _ := strconv.Atoi(stem[idx[2]:idx[3]])
		return 0, ep, 0, idx[0]
	}

	// 6. Explicit episode-only: EP01, E01, Episode 01
	if idx := epExplicitPattern.FindStringSubmatchIndex(stem); idx != nil {
		ep, _ := strconv.Atoi(stem[idx[2]:idx[3]])
		end := 0
		if idx[4] >= 0 && idx[5] >= 0 {
			if v, err := strconv.Atoi(stem[idx[4]:idx[5]]); err == nil && v > ep {
				end = v
			}
		}
		return -1, ep, end, idx[0]
	}

	// 7. Chinese episode-only: 第01集, 第一话 (ignore 全12集 / 共12集)
	if idx := epCNOnlyPattern.FindStringSubmatchIndex(stem); idx != nil {
		prefix := stem[:idx[0]]
		if !strings.HasSuffix(prefix, "全") && !strings.HasSuffix(prefix, "共") {
			if ep, ok := parseChineseOrArabicInt(stem[idx[2]:idx[3]]); ok {
				end := 0
				if idx[4] >= 0 && idx[5] >= 0 {
					if v, ok2 := parseChineseOrArabicInt(stem[idx[4]:idx[5]]); ok2 && v > ep {
						end = v
					}
				}
				return -1, ep, end, idx[0]
			}
		}
	}

	// 8. Anime/fansub bracketed episode: [01], [01v2], [01-02], 【01】
	for _, idx := range epBracketPattern.FindAllStringSubmatchIndex(stem, -1) {
		ep, err := strconv.Atoi(stem[idx[2]:idx[3]])
		if err != nil || isNonEpisodeNumber(ep) {
			continue
		}
		end := 0
		if idx[4] >= 0 && idx[5] >= 0 {
			if v, err2 := strconv.Atoi(stem[idx[4]:idx[5]]); err2 == nil && v > ep && !isNonEpisodeNumber(v) {
				end = v
			}
		}
		return -1, ep, end, idx[0]
	}

	// 9. Anime/fansub dashed episode: "Title - 01 [1080p]"
	for _, idx := range epDashPattern.FindAllStringSubmatchIndex(stem, -1) {
		ep, err := strconv.Atoi(stem[idx[2]:idx[3]])
		if err != nil || isNonEpisodeNumber(ep) {
			continue
		}
		end := 0
		if idx[4] >= 0 && idx[5] >= 0 {
			if v, err2 := strconv.Atoi(stem[idx[4]:idx[5]]); err2 == nil && v > ep && !isNonEpisodeNumber(v) {
				end = v
			}
		}
		return -1, ep, end, idx[0]
	}

	if !allowStandalone {
		return -1, -1, 0, -1
	}

	// 10. Standalone 2-3 digit number after title (e.g. "Show.Name.01.1080p" or "Show Name 02")
	// Strip bracketed groups and years/tech tags from consideration via prefix/suffix checks.
	candidates := epStandalonePattern.FindAllStringSubmatchIndex(stem, -1)
	for i := len(candidates) - 1; i >= 0; i-- {
		idx := candidates[i]
		if idx[0] == 0 {
			// Don't treat a leading number like "01" as episode if there's title text after it?
			// Actually if the whole file is "01" or "01.1080p", it IS episode 1.
			rest := strings.TrimSpace(stem[idx[3]:])
			if rest != "" && !techTagPattern.MatchString(" "+rest) && !anyBracketPattern.MatchString(rest) {
				continue
			}
		}
		ep, err := strconv.Atoi(stem[idx[2]:idx[3]])
		if err != nil || isNonEpisodeNumber(ep) {
			continue
		}
		prefix := stem[:idx[2]]
		if nonEpisodePrefixPattern.MatchString(prefix) {
			continue
		}
		// Reject audio channels like 5.1 or 7.1 or 2.0 (number preceded by digit+dot or followed by dot+single digit)
		if idx[2] >= 2 && stem[idx[2]-1] == '.' && stem[idx[2]-2] >= '0' && stem[idx[2]-2] <= '9' {
			continue
		}
		return -1, ep, 0, idx[0]
	}

	return -1, -1, 0, -1
}

func isNonEpisodeNumber(n int) bool {
	if n < 0 || n > 1999 {
		return true
	}
	switch n {
	case 264, 265, 360, 480, 576, 720, 1080, 1440, 2160:
		return true
	}
	return false
}

// extractExternalIDs extracts Emby/Jellyfin/Plex provider IDs from a string and returns
// the cleaned string plus any found IDs.
func extractExternalIDs(s string) (string, map[string]string) {
	matches := extIDWrappedPattern.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return s, nil
	}
	ids := map[string]string{}
	for _, m := range matches {
		switch {
		case m[1] != "" && m[2] != "":
			ids[strings.ToLower(m[1])] = m[2]
		case m[3] != "" && m[4] != "":
			ids[strings.ToLower(m[3])] = strings.ToLower(m[4])
		case m[5] != "":
			ids["imdb"] = strings.ToLower(m[5])
		}
	}
	cleaned := extIDWrappedPattern.ReplaceAllString(s, " ")
	if len(ids) == 0 {
		return cleaned, nil
	}
	return cleaned, ids
}

// parseDirectExternalIDQuery detects if the user typed a direct provider ID or URL
// (e.g. "tt1375666", "tmdb:27205", "tmdbid=27205", or a TMDB/IMDb URL) into the search box.
func parseDirectExternalIDQuery(raw string) (map[string]string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, false
	}
	if m := extIDDirectPattern.FindStringSubmatch(s); m != nil {
		switch {
		case m[1] != "" && m[2] != "":
			return map[string]string{strings.ToLower(m[1]): m[2]}, true
		case m[3] != "" && m[4] != "":
			return map[string]string{strings.ToLower(m[3]): strings.ToLower(m[4])}, true
		case m[5] != "":
			return map[string]string{"imdb": strings.ToLower(m[5])}, true
		}
	}
	if m := tmdbURLPattern.FindStringSubmatch(s); m != nil {
		return map[string]string{"tmdb": m[2]}, true
	}
	if m := imdbURLPattern.FindStringSubmatch(s); m != nil {
		return map[string]string{"imdb": strings.ToLower(m[1])}, true
	}
	return nil, false
}

func stripLeadingBrackets(s string) string {
	orig := s
	for {
		loc := leadingBracketPattern.FindStringIndex(s)
		if loc == nil {
			break
		}
		rest := strings.TrimSpace(s[loc[1]:])
		if rest == "" {
			// Stripping this bracket would leave nothing (e.g. "【我推的孩子】").
			// Keep the inner text of this bracket.
			if m := leadingBracketPattern.FindStringSubmatch(s); m != nil {
				return strings.TrimSpace(m[1])
			}
			return orig
		}
		// If the remaining text starts with a release tag or is only noise, stop stripping.
		if techTagPattern.MatchString(" " + rest) {
			if locTag := techTagPattern.FindStringIndex(" " + rest); locTag != nil && locTag[0] == 0 {
				if m := leadingBracketPattern.FindStringSubmatch(s); m != nil {
					return strings.TrimSpace(m[1])
				}
			}
		}
		s = rest
	}
	return s
}

func extractAndCutYear(s string) (string, int) {
	maxYear := time.Now().Year() + 2
	matches := yearCandidatePattern.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s, 0
	}

	type yearHit struct {
		year     int
		cutStart int
		wrapped  bool
		atStart  bool
	}
	var hits []yearHit
	for _, idx := range matches {
		end := idx[1]
		if end < len(s) {
			next := s[end]
			if next != ' ' && next != '.' && next != '_' && next != '-' && next != '(' && next != '[' && next != ')' && next != ']' {
				// Allow UTF-8 CJK punctuation like 【】
				r := []rune(s[end:])[0]
				if r != '【' && r != '】' && r != '（' && r != '）' {
					continue
				}
			}
		}
		y, err := strconv.Atoi(s[idx[4]:idx[5]])
		if err != nil || y < 1900 || y > maxYear {
			continue
		}
		wrapped := idx[2] >= 0 && idx[6] >= 0
		cutStart := idx[0]
		atStart := strings.TrimSpace(s[:cutStart]) == ""
		hits = append(hits, yearHit{
			year:     y,
			cutStart: cutStart,
			wrapped:  wrapped,
			atStart:  atStart,
		})
	}
	if len(hits) == 0 {
		return s, 0
	}

	// Prefer the last wrapped year (e.g. "(2010)") that is not at the very start.
	chosen := -1
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].wrapped && !hits[i].atStart {
			chosen = i
			break
		}
	}
	// Otherwise prefer the last non-start year (e.g. "1917.2019.1080p" -> 2019, "Blade.Runner.2049.2017" -> 2017).
	if chosen < 0 {
		for i := len(hits) - 1; i >= 0; i-- {
			if !hits[i].atStart {
				chosen = i
				break
			}
		}
	}
	if chosen < 0 {
		// Only year is at the very beginning (e.g. "1917.1080p.BluRay") — it's the movie title itself!
		return s, 0
	}
	h := hits[chosen]
	return s[:h.cutStart], h.year
}

func normalizeTitleText(s string) string {
	// Replace dots and underscores with spaces.
	s = strings.NewReplacer(".", " ", "_", " ", "　", " ").Replace(s)
	s = multiSpacePattern.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	// Trim dangling separators on both ends.
	s = strings.Trim(s, "-–—:/|·• ")
	return strings.TrimSpace(s)
}

// splitBilingualTitle splits a space-separated bilingual title such as
// "流浪地球2 The Wandering Earth II" or "盗梦空间 Inception" into (primary, alternate).
func splitBilingualTitle(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	tokens := strings.Fields(s)
	if len(tokens) < 2 {
		return s, ""
	}

	// Look for a clean transition point where one side is predominantly CJK
	// and the other side is predominantly Latin (at least 3 Latin letters).
	cjkCount := 0
	latinStart := -1
	for i, tok := range tokens {
		hasCJK := containsCJK(tok)
		hasLatin := containsLatin(tok)
		if hasCJK {
			if latinStart >= 0 {
				// CJK reappeared after Latin; don't split mid-title.
				return s, ""
			}
			cjkCount += countCJK(tok)
		} else if hasLatin && cjkCount >= 2 && latinStart < 0 {
			latinStart = i
		}
	}
	if latinStart > 0 {
		cjkPart := strings.Trim(strings.Join(tokens[:latinStart], " "), "-–—:/|· ")
		latinPart := strings.Trim(strings.Join(tokens[latinStart:], " "), "-–—:/|· ")
		if countLatin(latinPart) >= 3 && !romanOrTagOnlyPattern.MatchString(latinPart) {
			return cjkPart, latinPart
		}
	}
	return s, ""
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func countCJK(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			n++
		}
	}
	return n
}

func containsLatin(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func countLatin(s string) int {
	n := 0
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			n++
		}
	}
	return n
}

func stripVideoExt(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".mkv", ".mp4", ".mov", ".webm", ".m4v", ".avi", ".ts", ".m2ts", ".wmv", ".mpg", ".mpeg", ".rmvb", ".iso", ".flv":
		return strings.TrimSuffix(name, path.Ext(name))
	}
	return name
}

func parseChineseOrArabicInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if v, err := strconv.Atoi(s); err == nil && v >= 0 {
		return v, true
	}
	digits := map[rune]int{
		'零': 0, '〇': 0,
		'一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
		'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	total := 0
	current := 0
	seen := false
	for _, r := range s {
		if d, ok := digits[r]; ok {
			current = d
			seen = true
			continue
		}
		switch r {
		case '十':
			if current == 0 {
				current = 1
			}
			total += current * 10
			current = 0
			seen = true
		case '百':
			if current == 0 {
				current = 1
			}
			total += current * 100
			current = 0
			seen = true
		default:
			return 0, false
		}
	}
	if !seen {
		return 0, false
	}
	return total + current, true
}

func mergeExternalIDs(maps ...map[string]string) map[string]string {
	var out map[string]string
	for _, m := range maps {
		for k, v := range m {
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			out[k] = v
		}
	}
	return out
}
