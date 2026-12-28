package media

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/video"
)

const remuxSubtitleWindowSeconds = 60

var (
	subPlaylistPattern   = regexp.MustCompile(`^sub_([se][0-9a-f]{1,32})\.m3u8$`)
	subVTTPattern        = regexp.MustCompile(`^sub_([se][0-9a-f]{1,32})\.vtt$`)
	subSegmentVTTPattern = regexp.MustCompile(`^sub_([se][0-9a-f]{1,32})_([0-9]{1,7})\.vtt$`)
)

// ParseRemuxSubtitleFile identifies sub_<key>.m3u8, sub_<key>.vtt, or sub_<key>_<start>.vtt requests.
// kind is "playlist", "vtt", or "segment".
func ParseRemuxSubtitleFile(filename string) (trackKey, kind string, start int, ok bool) {
	if m := subPlaylistPattern.FindStringSubmatch(filename); len(m) == 2 {
		return m[1], "playlist", 0, true
	}
	if m := subVTTPattern.FindStringSubmatch(filename); len(m) == 2 {
		return m[1], "vtt", 0, true
	}
	if m := subSegmentVTTPattern.FindStringSubmatch(filename); len(m) == 3 {
		sec, err := strconv.Atoi(m[2])
		if err != nil || sec < 0 || sec > 7*86400 {
			return "", "", 0, false
		}
		return m[1], "segment", sec, true
	}
	return "", "", 0, false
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
	case "zh", "zho", "chi", "chs", "cht", "zh-cn", "zh-tw", "zh-hk", "zh-hans", "zh-hant", "ze":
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
	case "chi", "zho", "zh", "chs", "cht", "zh-cn", "zh-hans", "ze":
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

// buildRemuxMasterPlaylist generates an HLS master when alternate audio or WebVTT
// subtitles are available. stream.m3u8 is video-only when audio renditions are advertised.
func buildRemuxMasterPlaylist(info *video.ProbeInfo, tracks []Track, audioIdx int) ([]byte, bool) {
	subs := textSubtitleTracks(tracks)
	plan := video.RemuxAudioPlanFor(info, audioIdx)
	if len(subs) == 0 && !plan.Alternate {
		return nil, false
	}

	defaultIdx := pickDefaultSubtitleIndex(subs)
	usedNames := make(map[string]int, len(subs))

	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:7\n")
	buf.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")

	if plan.Alternate {
		lang := "und"
		for _, t := range tracks {
			if t.Kind == "audio" && t.ID == fmt.Sprintf("a%d", audioIdx) {
				lang = escapeHLSAttr(normalizeHLSLanguage(t.Language))
				break
			}
		}
		nativeName := strings.ToUpper(plan.Codec)
		nativeChannels := ""
		if plan.Channels > 0 {
			nativeChannels = fmt.Sprintf(",CHANNELS=\"%d\"", plan.Channels)
		}
		fmt.Fprintf(&buf, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",NAME=\"%s\",LANGUAGE=\"%s\",DEFAULT=YES,AUTOSELECT=YES%s,URI=\"native.m3u8\"\n", nativeName, lang, nativeChannels)
		fmt.Fprintf(&buf, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",NAME=\"AAC Stereo (Compatible)\",LANGUAGE=\"%s\",DEFAULT=NO,AUTOSELECT=YES,CHANNELS=\"2\",URI=\"aac.m3u8\"\n", lang)
	}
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
	fmt.Fprintf(&buf, "#EXT-X-STREAM-INF:BANDWIDTH=%d", bandwidth)
	if info != nil && info.Width > 0 && info.Height > 0 {
		fmt.Fprintf(&buf, ",RESOLUTION=%dx%d", info.Width, info.Height)
	}
	// Omit CODECS, as in the previous subtitle master, so players probe actual
	// video/Dolby Vision and audio formats rather than assume a single audio codec.
	if plan.Alternate {
		buf.WriteString(",AUDIO=\"audio\"")
	}
	if len(subs) > 0 {
		buf.WriteString(",SUBTITLES=\"subs\"")
	}
	buf.WriteByte('\n')
	buf.WriteString("stream.m3u8\n")
	return buf.Bytes(), true
}

func buildSubtitleMediaPlaylist(trackID string, duration float64) []byte {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		duration = 3600
	}

	// 内嵌文本字幕（s0, s1...）存在于大体积 MKV 中，全量抽取需扫描整部影片极易超时导致 AVPlayer 422 无法起播；
	// 改为按 60 秒分段按需抽取（-ss 跳转至对应时间簇），单段耗时 < 0.2s。
	// 外挂字幕（e<hash>）本身仅几十 KB，仍保留单段完整 WebVTT。
	if len(trackID) > 0 && trackID[0] == 's' {
		var buf bytes.Buffer
		buf.WriteString("#EXTM3U\n")
		buf.WriteString("#EXT-X-VERSION:3\n")
		fmt.Fprintf(&buf, "#EXT-X-TARGETDURATION:%d\n", remuxSubtitleWindowSeconds)
		buf.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
		buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
		totalSec := int(math.Ceil(duration))
		if totalSec < 1 {
			totalSec = remuxSubtitleWindowSeconds
		}
		for start := 0; start < totalSec; start += remuxSubtitleWindowSeconds {
			segDur := float64(remuxSubtitleWindowSeconds)
			if rem := duration - float64(start); rem > 0 && rem < segDur {
				segDur = rem
			}
			fmt.Fprintf(&buf, "#EXTINF:%.3f,\n", segDur)
			fmt.Fprintf(&buf, "sub_%s_%d.vtt\n", trackID, start)
		}
		buf.WriteString("#EXT-X-ENDLIST\n")
		return buf.Bytes()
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

// WindowedSubtitleVTT extracts a time-bounded window [start-5, start+window+2] of an embedded
// text subtitle track as WebVTT with Apple HLS timestamp mapping header, avoiding full-file scans
// of multi-gigabyte MKV files on playback startup.
func WindowedSubtitleVTT(ctx context.Context, f *os.File, key string, start, window int) ([]byte, error) {
	if !trackID.MatchString(key) || key[0] != 's' || start < 0 || start > 7*86400 {
		return nil, ErrTrack
	}
	if window <= 0 {
		window = remuxSubtitleWindowSeconds
	}
	ss := max(0, start-5)
	to := start + window + 2
	data, _, err := runTrackTool(
		ctx,
		f,
		"ffmpeg",
		[]string{"-nostdin", "-ss", strconv.Itoa(ss), "-copyts", "-start_at_zero"},
		[]string{"-map", "0:s:" + key[1:], "-vn", "-an", "-to", strconv.Itoa(to), "-c:s", "webvtt", "-f", "webvtt", "pipe:1"},
		4<<20,
	)
	if err != nil {
		return nil, err
	}
	return ensureHLSWebVTTHeader(data), nil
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
