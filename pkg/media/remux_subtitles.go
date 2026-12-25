package media

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jerry-tao/fily/pkg/video"
)

var (
	subPlaylistPattern = regexp.MustCompile(`^sub_([se][0-9a-f]{1,32})\.m3u8$`)
	subVTTPattern      = regexp.MustCompile(`^sub_([se][0-9a-f]{1,32})\.vtt$`)
)

// ParseRemuxSubtitleFile identifies sub_<key>.m3u8 or sub_<key>.vtt requests.
// kind is "playlist" or "vtt".
func ParseRemuxSubtitleFile(filename string) (trackKey, kind string, ok bool) {
	if m := subPlaylistPattern.FindStringSubmatch(filename); len(m) == 2 {
		return m[1], "playlist", true
	}
	if m := subVTTPattern.FindStringSubmatch(filename); len(m) == 2 {
		return m[1], "vtt", true
	}
	return "", "", false
}

func textSubtitleTracks(tracks []Track) []Track {
	out := make([]Track, 0, len(tracks))
	for _, t := range tracks {
		if t.Kind != "subtitle" || t.Bitmap {
			continue
		}
		if t.ID == "" || (t.ID[0] != 's' && t.ID[0] != 'e') {
			continue
		}
		out = append(out, t)
	}
	return out
}

func isChineseSubtitle(t Track) bool {
	lang := strings.ToLower(strings.TrimSpace(t.Language))
	switch lang {
	case "zh", "zho", "chi", "chs", "cht", "zh-cn", "zh-tw", "zh-hk", "zh-hans", "zh-hant":
		return true
	}
	title := strings.ToLower(t.Title)
	return strings.Contains(title, "中") ||
		strings.Contains(title, "简") ||
		strings.Contains(title, "繁") ||
		strings.Contains(title, "chinese") ||
		strings.Contains(title, ".chs.") ||
		strings.Contains(title, ".cht.") ||
		strings.Contains(title, ".zh.")
}

func normalizeHLSLanguage(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "chi", "zho", "zh", "chs", "cht", "zh-cn", "zh-hans":
		return "zh"
	case "zh-tw", "zh-hk", "zh-hant":
		return "zh-Hant"
	case "eng", "en":
		return "en"
	case "jpn", "ja":
		return "ja"
	case "kor", "ko":
		return "ko"
	case "fra", "fre", "fr":
		return "fr"
	case "deu", "ger", "de":
		return "de"
	case "spa", "es":
		return "es"
	case "rus", "ru":
		return "ru"
	default:
		if raw == "" {
			return "und"
		}
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func escapeHLSAttr(s string) string {
	s = strings.ReplaceAll(s, "\"", "'")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func subtitleDisplayName(t Track, index int) string {
	if t.External {
		base := strings.TrimSuffix(t.Title, filepath.Ext(t.Title))
		if base != "" {
			return escapeHLSAttr(base)
		}
	}
	var parts []string
	if strings.TrimSpace(t.Title) != "" {
		parts = append(parts, strings.TrimSpace(t.Title))
	}
	if strings.TrimSpace(t.Language) != "" {
		lang := strings.ToUpper(strings.TrimSpace(t.Language))
		if len(parts) == 0 || !strings.Contains(strings.ToUpper(parts[0]), lang) {
			parts = append(parts, lang)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Subtitle %d", index+1)
	}
	return escapeHLSAttr(strings.Join(parts, " · "))
}

func pickDefaultSubtitleIndex(subs []Track) int {
	for i, t := range subs {
		if t.External && isChineseSubtitle(t) {
			return i
		}
	}
	for i, t := range subs {
		if t.External {
			return i
		}
	}
	for i, t := range subs {
		if isChineseSubtitle(t) {
			return i
		}
	}
	for i, t := range subs {
		if t.Default {
			return i
		}
	}
	return 0
}

// buildRemuxMasterPlaylist generates an HLS Master Playlist with WebVTT subtitle tracks
// pointing to sub_<id>.m3u8 and the main fMP4 video/audio stream at stream.m3u8.
func buildRemuxMasterPlaylist(info *video.ProbeInfo, tracks []Track) ([]byte, bool) {
	subs := textSubtitleTracks(tracks)
	if len(subs) == 0 {
		return nil, false
	}

	defaultIdx := pickDefaultSubtitleIndex(subs)
	usedNames := make(map[string]int, len(subs))

	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:7\n")
	buf.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")

	for i, t := range subs {
		name := subtitleDisplayName(t, i)
		if cnt := usedNames[name]; cnt > 0 {
			name = fmt.Sprintf("%s (%d)", name, cnt+1)
		}
		usedNames[subtitleDisplayName(t, i)]++

		lang := normalizeHLSLanguage(t.Language)
		isDefault := "NO"
		autoSelect := "NO"
		if i == defaultIdx {
			isDefault = "YES"
			autoSelect = "YES"
		}
		forced := "NO"
		if t.Forced {
			forced = "YES"
		}
		fmt.Fprintf(
			&buf,
			"#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"%s\",LANGUAGE=\"%s\",DEFAULT=%s,AUTOSELECT=%s,FORCED=%s,URI=\"sub_%s.m3u8\"\n",
			name, lang, isDefault, autoSelect, forced, t.ID,
		)
	}

	bandwidth := 8_000_000
	if info != nil {
		if info.Bitrate > 0 {
			bandwidth = info.Bitrate
		} else if info.VideoBitrate > 0 {
			bandwidth = info.VideoBitrate
		}
	}
	if info != nil && info.Width > 0 && info.Height > 0 {
		fmt.Fprintf(&buf, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,SUBTITLES=\"subs\"\n", bandwidth, info.Width, info.Height)
	} else {
		fmt.Fprintf(&buf, "#EXT-X-STREAM-INF:BANDWIDTH=%d,SUBTITLES=\"subs\"\n", bandwidth)
	}
	buf.WriteString("stream.m3u8\n")
	return buf.Bytes(), true
}

func buildSubtitleMediaPlaylist(trackID string, duration float64) []byte {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		duration = 3600
	}
	target := int(math.Ceil(duration))
	if target < 1 {
		target = 1
	}
	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:3\n")
	fmt.Fprintf(&buf, "#EXT-X-TARGETDURATION:%d\n", target)
	buf.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	fmt.Fprintf(&buf, "#EXTINF:%.3f,\n", duration)
	fmt.Fprintf(&buf, "sub_%s.vtt\n", trackID)
	buf.WriteString("#EXT-X-ENDLIST\n")
	return buf.Bytes()
}

// FullSubtitleVTT extracts the full text subtitle track (embedded or sidecar) as WebVTT
// with Apple HLS timestamp mapping header for AVPlayer & AirPlay sync.
func FullSubtitleVTT(ctx context.Context, f *os.File, key string) ([]byte, error) {
	if !trackID.MatchString(key) || (key[0] != 's' && key[0] != 'e') {
		return nil, ErrTrack
	}
	input := f
	streamSpec := "0:s:" + key[1:]
	if key[0] == 'e' {
		tracks, err := sidecars(f)
		if err != nil {
			return nil, err
		}
		var name string
		for _, t := range tracks {
			if t.ID == key {
				name = t.Title
				break
			}
		}
		if name == "" {
			return nil, os.ErrNotExist
		}
		dir, err := filepath.EvalSymlinks(filepath.Dir(f.Name()))
		if err != nil {
			return nil, err
		}
		input, err = openRelative(dir, name)
		if err != nil {
			return nil, err
		}
		defer input.Close()
		streamSpec = "0:0"
	}

	data, _, err := runTrackTool(
		ctx,
		input,
		"ffmpeg",
		[]string{"-nostdin"},
		[]string{"-map", streamSpec, "-vn", "-an", "-c:s", "webvtt", "-f", "webvtt", "pipe:1"},
		16<<20,
	)
	if err != nil {
		return nil, err
	}
	return ensureHLSWebVTTHeader(data), nil
}

func ensureHLSWebVTTHeader(data []byte) []byte {
	const mapHeader = "X-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\n"
	if bytes.Contains(data, []byte("X-TIMESTAMP-MAP")) {
		return data
	}
	trimmed := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(trimmed, []byte("WEBVTT\r\n")) {
		rest := trimmed[len("WEBVTT\r\n"):]
		var out bytes.Buffer
		out.WriteString("WEBVTT\n")
		out.WriteString(mapHeader)
		out.Write(rest)
		return out.Bytes()
	}
	if bytes.HasPrefix(trimmed, []byte("WEBVTT\n")) {
		rest := trimmed[len("WEBVTT\n"):]
		var out bytes.Buffer
		out.WriteString("WEBVTT\n")
		out.WriteString(mapHeader)
		out.Write(rest)
		return out.Bytes()
	}
	var out bytes.Buffer
	out.WriteString("WEBVTT\n")
	out.WriteString(mapHeader)
	out.WriteString("\n")
	out.Write(trimmed)
	return out.Bytes()
}
