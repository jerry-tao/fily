package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/executable"
)

type Track struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Codec    string `json:"codec"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Default  bool   `json:"default,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
	External bool   `json:"external,omitempty"`
	Bitmap   bool   `json:"bitmap,omitempty"`
}

var (
	ErrTrack     = errors.New("轨道或时间无效")
	ErrTrackRead = errors.New("无法读取轨道，请检查格式或媒体工具")
	trackJobs    = make(chan struct{}, 4)
	trackID      = regexp.MustCompile("^(?:[asp][0-9]{1,3}|e[0-9a-f]{32})$")
)

// Restrict the input to local, self-contained containers. Never accept an input
// path, stream specifier or filter expression from a playback request.
const containers = "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mpegts,mpeg,asf,ogg,flv,rm,srt,webvtt,ass"

type cappedOutput struct {
	buf      bytes.Buffer
	maxBytes int
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > b.maxBytes-b.buf.Len() {
		return 0, ErrTrackRead
	}
	return b.buf.Write(p)
}

func runTrackTool(ctx context.Context, file *os.File, tool string, before, after []string, limit int) ([]byte, []byte, error) {
	return runTrackToolWithTimeout(ctx, file, tool, before, after, limit, 35*time.Second)
}

func runTrackToolWithTimeout(ctx context.Context, file *os.File, tool string, before, after []string, limit int, timeout time.Duration) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case trackJobs <- struct{}{}:
		defer func() { <-trackJobs }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	binary := executable.Find(tool)
	if binary == "" {
		return nil, nil, ErrTrackRead
	}
	current, err := os.Stat(file.Name())
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, current) {
		return nil, nil, ErrOffline
	}
	args := append([]string{"-v", "error"}, before...)
	args = append(args, "-protocol_whitelist", "file", "-format_whitelist", containers, "-i", file.Name())
	cmd := executable.HideWindow(exec.CommandContext(ctx, binary, append(args, after...)...))
	out, log := cappedOutput{maxBytes: limit}, cappedOutput{maxBytes: 2 << 20}
	cmd.Stdout, cmd.Stderr = &out, &log
	if err = cmd.Run(); err != nil {
		return nil, nil, ErrTrackRead
	}
	return out.buf.Bytes(), log.buf.Bytes(), nil
}

// Match only sibling subtitle files with the video's stem and an optional
// language or edition suffix. Opaque IDs are resolved afresh at read time.
func sidecars(file *os.File) ([]Track, error) {
	return sidecarsByPath(file.Name())
}

func sidecarsByPath(filePath string) ([]Track, error) {
	dir, name := filepath.Split(filePath)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var tracks []Track
	for _, entry := range entries {
		name := entry.Name()
		ext := subtitleExtension(name)
		if !entry.Type().IsRegular() || ext == "" {
			continue
		}
		base := name[:len(name)-len(ext)]
		if len(base) < len(stem) || !strings.EqualFold(base[:len(stem)], stem) {
			continue
		}
		suffix := base[len(stem):]
		if suffix != "" && !strings.HasPrefix(suffix, ".") && !strings.HasPrefix(suffix, " - ") {
			continue
		}
		var language string
		if code, _, ok := strings.Cut(strings.TrimPrefix(suffix, "."), ".fily-"); ok && subtitleLanguage.MatchString(code) && code != "und" {
			language = code
		}
		tracks = append(tracks, externalSubtitleTrack(name, ext, language))
	}
	return tracks, nil
}

func externalSubtitleTrack(name, ext, language string) Track {
	sum := sha256.Sum256([]byte(name))
	return Track{ID: "e" + hex.EncodeToString(sum[:16]), Kind: "subtitle", Codec: ext[1:], Title: name, Language: language, External: true}
}

func (s *Service) Tracks(ctx context.Context, id string) ([]Track, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return TracksFromFile(ctx, f)
}

func TracksFromFile(ctx context.Context, f *os.File) ([]Track, error) {
	external, err := sidecars(f)
	if err != nil {
		return nil, err
	}
	data, _, err := runTrackTool(ctx, f, "ffprobe", nil, []string{"-show_entries", "stream=codec_type,codec_name,channels:stream_tags=language,title:stream_disposition=default,forced", "-of", "json"}, 2<<20)
	if err != nil {
		return nil, err
	}
	var probe struct {
		Streams []struct {
			Kind        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Channels    int
			Tags        struct{ Language, Title string }
			Disposition struct{ Default, Forced int }
		}
	}
	if json.Unmarshal(data, &probe) != nil {
		return nil, ErrTrackRead
	}
	tracks := []Track{}
	count := map[string]int{}
	for _, st := range probe.Streams {
		if st.Kind != "audio" && st.Kind != "subtitle" {
			continue
		}
		prefix := st.Kind[:1]
		bitmap := st.Kind == "subtitle" && (st.Codec == "hdmv_pgs_subtitle" || st.Codec == "dvd_subtitle" || st.Codec == "dvb_subtitle")
		if bitmap {
			prefix = "p"
		}
		idx := count[st.Kind]
		count[st.Kind]++
		tracks = append(tracks, Track{ID: prefix + strconv.Itoa(idx), Kind: st.Kind, Codec: st.Codec, Channels: st.Channels,
			Language: st.Tags.Language, Title: st.Tags.Title, Default: st.Disposition.Default == 1, Forced: st.Disposition.Forced == 1, Bitmap: bitmap})
	}
	return append(tracks, external...), nil
}

// All timestamps are in the original video's timeline. Subtitle windows
// overlap so a cue already visible during a seek is included.
func (s *Service) TrackData(ctx context.Context, id, key string, start int) ([]byte, string, error) {
	if !trackID.MatchString(key) || start < 0 || start > 7*86400 {
		return nil, "", ErrTrack
	}
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	return TrackDataFromFile(ctx, f, key, start)
}

func TrackDataFromFile(ctx context.Context, f *os.File, key string, start int) ([]byte, string, error) {
	if !trackID.MatchString(key) || start < 0 || start > 7*86400 {
		return nil, "", ErrTrack
	}
	if key[0] == 'a' {
		// A one-second lead-in keeps encoder priming outside the audible
		// interval at each boundary. TrackAudio skips this part on playback.
		lead := min(1, start)
		data, _, err := runTrackTool(ctx, f, "ffmpeg", []string{"-nostdin", "-ss", strconv.Itoa(start - lead)}, []string{
			"-map", "0:a:" + key[1:], "-t", strconv.Itoa(20 + lead), "-vn", "-sn", "-ac", "2", "-ar", "48000",
			"-c:a", "libmp3lame", "-b:a", "192k", "-f", "mp3", "pipe:1"}, 1<<20)
		return data, "audio/mpeg", err
	}
	input := f
	index := key[1:]
	if key[0] == 'e' {
		tracks, err := sidecars(f)
		if err != nil {
			return nil, "", err
		}
		var name string
		for _, t := range tracks {
			if t.ID == key {
				name = t.Title
				break
			}
		}
		if name == "" {
			return nil, "", os.ErrNotExist
		}
		dir, err := filepath.EvalSymlinks(filepath.Dir(f.Name()))
		if err != nil {
			return nil, "", err
		}
		input, err = openRelative(dir, name)
		if err != nil {
			return nil, "", err
		}
		defer input.Close()
		index = "0"
	}
	before := []string{"-nostdin", "-ss", strconv.Itoa(max(0, start-20)), "-copyts", "-start_at_zero"}
	end := strconv.Itoa(start + 75)
	if key[0] == 'p' {
		// FFmpeg's subtitle canvas supplies transparent frames at cue ends.
		// The tee muxer reports the packet size and PTS for each output PNG.
		data, times, err := runTrackTool(ctx, input, "ffmpeg", before, []string{
			"-filter_complex", "[0:s:" + index + "]scale=1280:-2,format=rgba[out]", "-map", "[out]", "-to", end,
			"-c:v", "png", "-threads", "1", "-fps_mode", "passthrough", "-enc_time_base", "1:1000",
			"-f", "tee", "[f=framecrc]pipe:2|[f=image2pipe]pipe:1"}, 16<<20)
		if err != nil {
			return nil, "", err
		}
		payload, err := bitmapFrames(data, times)
		return payload, "application/json", err
	}
	data, _, err := runTrackTool(ctx, input, "ffmpeg", before, []string{"-map", "0:s:" + index, "-to", end, "-c:s", "webvtt", "-f", "webvtt", "pipe:1"}, 2<<20)
	return data, "text/vtt; charset=utf-8", err
}

// FullBitmapSubtitle extracts all PGS/VOBSUB frames for the entire video as JSON
// so mobile clients can cache Blu-ray bitmap subtitles for offline AVPlayer overlay.
func (s *Service) FullBitmapSubtitle(ctx context.Context, id, key string) ([]byte, error) {
	if !trackID.MatchString(key) || len(key) < 2 || key[0] != 'p' {
		return nil, ErrTrack
	}
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return FullBitmapSubtitleFromFile(ctx, f, key)
}

func FullBitmapSubtitleFromFile(ctx context.Context, f *os.File, key string) ([]byte, error) {
	if !trackID.MatchString(key) || len(key) < 2 || key[0] != 'p' {
		return nil, ErrTrack
	}
	index := key[1:]
	data, times, err := runTrackToolWithTimeout(
		ctx,
		f,
		"ffmpeg",
		[]string{"-nostdin", "-copyts", "-start_at_zero"},
		[]string{
			"-filter_complex", "[0:s:" + index + "]scale=1280:-2,format=rgba[out]",
			"-map", "[out]",
			"-c:v", "png", "-threads", "1", "-fps_mode", "passthrough", "-enc_time_base", "1:1000",
			"-f", "tee", "[f=framecrc]pipe:2|[f=image2pipe]pipe:1",
		},
		64<<20,
		5*time.Minute,
	)
	if err != nil {
		return nil, err
	}
	return bitmapFramesWithLimit(data, times, 8192)
}

func bitmapFrames(data, times []byte) ([]byte, error) {
	return bitmapFramesWithLimit(data, times, 1024)
}

func bitmapFramesWithLimit(data, times []byte, maxFrames int) ([]byte, error) {
	type frame struct {
		At  float64 `json:"at"`
		PNG []byte  `json:"png"`
	}
	frames := []frame{}
	for _, line := range strings.Split(string(times), "\n") {
		if !strings.HasPrefix(line, "0,") {
			continue
		}
		var pts int64
		var size int
		if _, err := fmt.Sscanf(line, "0, %d, %d, %d, %d,", new(int64), &pts, new(int64), &size); err != nil || size <= 0 || size > len(data) || len(frames) >= maxFrames {
			return nil, ErrTrackRead
		}
		png := data[:size]
		data = data[size:]
		if len(frames) == 0 || !bytes.Equal(frames[len(frames)-1].PNG, png) {
			frames = append(frames, frame{At: float64(pts) / 1000, PNG: png})
		}
	}
	if len(data) > 0 {
		return nil, ErrTrackRead
	}
	return json.Marshal(frames)
}
