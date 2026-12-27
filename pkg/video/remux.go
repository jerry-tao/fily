package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/log"
)

var (
	ErrRemuxUnsupported = errors.New("当前视频编码不支持无损 fMP4 Remux")
	ErrRemuxSegment     = errors.New("无效的 Remux 分片文件")
	ErrRemuxAudioTrack  = errors.New("无效的 Remux 音轨")

	remuxSegmentPattern = regexp.MustCompile(`^seg_[0-9]{5}\.m4s$`)
)

// RemuxManager manages on-demand lossless fMP4 HLS remux sessions so Apple AVPlayer
// and AirPlay receivers can play MKV / DTS / TrueHD media with HDR/Dolby Vision preserved.
type RemuxManager struct {
	vs          *Service
	tmpRoot     string
	idleTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*remuxSession
	stopCh   chan struct{}
	stopped  bool
}

const (
	remuxSegmentDuration = 4
	remuxLookaheadWindow = 8
)

type remuxSession struct {
	key        string
	dir        string
	inputPath  string
	audioIdx   int
	ffmpegPath string
	info       *ProbeInfo

	procMu   sync.Mutex
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	done     chan struct{}
	startIdx int

	errMu         sync.Mutex
	err           error
	lastAccess    atomic.Int64
	renderedAudio atomic.Uint32
}

func NewRemuxManager(vs *Service, tmpRoot string) *RemuxManager {
	if tmpRoot == "" {
		tmpRoot = filepath.Join(os.TempDir(), "fily-remux")
	}
	// Clean up orphaned remux-* directories left behind by previous server restarts or crashes.
	if entries, err := os.ReadDir(tmpRoot); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "remux-") {
				_ = os.RemoveAll(filepath.Join(tmpRoot, e.Name()))
			}
		}
	}
	m := &RemuxManager{
		vs:          vs,
		tmpRoot:     tmpRoot,
		idleTimeout: 5 * time.Minute,
		sessions:    make(map[string]*remuxSession),
		stopCh:      make(chan struct{}),
	}
	go m.reapLoop()
	return m
}

func (m *RemuxManager) Close() error {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return nil
	}
	m.stopped = true
	close(m.stopCh)
	sessions := make([]*remuxSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = make(map[string]*remuxSession)
	m.mu.Unlock()

	for _, s := range sessions {
		s.stop()
	}
	return nil
}

func (m *RemuxManager) reapLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-m.idleTimeout).Unix()
			var expired []*remuxSession
			m.mu.Lock()
			for k, s := range m.sessions {
				if s.lastAccess.Load() < cutoff {
					expired = append(expired, s)
					delete(m.sessions, k)
				}
			}
			m.mu.Unlock()
			for _, s := range expired {
				s.stop()
			}
		}
	}
}

func (m *RemuxManager) getOrStart(path string, audioIdx int) (*remuxSession, error) {
	if audioIdx < 0 {
		audioIdx = 0
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s|%d|%d|a%d", filepath.Clean(path), st.ModTime().UnixNano(), st.Size(), audioIdx)

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return nil, errors.New("remux manager closed")
	}
	if existing, ok := m.sessions[key]; ok {
		if existing.failed() == nil {
			existing.touch()
			m.mu.Unlock()
			return existing, nil
		}
		delete(m.sessions, key)
		existing.stop()
	}
	m.mu.Unlock()

	info, err := m.vs.Probe(path)
	if err != nil {
		return nil, err
	}
	if !SupportsAppleFMP4Remux(info) {
		return nil, ErrRemuxUnsupported
	}
	if (len(info.AudioTracks) > 0 && audioIdx >= len(info.AudioTracks)) || (len(info.AudioTracks) == 0 && audioIdx != 0) {
		log.Warnf("fmp4 remux invalid audio index: index=%d source_tracks=%d", audioIdx, len(info.AudioTracks))
		return nil, fmt.Errorf("%w: index=%d tracks=%d", ErrRemuxAudioTrack, audioIdx, len(info.AudioTracks))
	}

	if err := os.MkdirAll(m.tmpRoot, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(m.tmpRoot, "remux-")
	if err != nil {
		return nil, err
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	sess := &remuxSession{
		key:        key,
		dir:        dir,
		inputPath:  absPath,
		audioIdx:   audioIdx,
		ffmpegPath: m.vs.config.FFMpegPath,
		info:       info,
	}
	sess.touch()
	if err := sess.startAt(0); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		sess.stop()
		return nil, errors.New("remux manager closed")
	}
	if existing, ok := m.sessions[key]; ok && existing.failed() == nil {
		existing.touch()
		m.mu.Unlock()
		sess.stop()
		return existing, nil
	}
	m.sessions[key] = sess
	// Cap active remux sessions to avoid filling disk when users browse many large 4K movies.
	const maxRemuxSessions = 2
	var evicted []*remuxSession
	for len(m.sessions) > maxRemuxSessions {
		var oldestKey string
		var oldestTime int64
		for k, s := range m.sessions {
			if k == key {
				continue
			}
			t := s.lastAccess.Load()
			if oldestKey == "" || t < oldestTime {
				oldestKey = k
				oldestTime = t
			}
		}
		if oldestKey == "" {
			break
		}
		evicted = append(evicted, m.sessions[oldestKey])
		delete(m.sessions, oldestKey)
	}
	m.mu.Unlock()

	for _, old := range evicted {
		go old.stop()
	}

	return sess, nil
}

// SessionInfo ensures a remux session exists for path (default audio 0) and returns its working directory and ProbeInfo.
func (m *RemuxManager) SessionInfo(path string) (string, *ProbeInfo, error) {
	return m.SessionInfoWithAudio(path, 0)
}

func (m *RemuxManager) SessionInfoWithAudio(path string, audioIdx int) (string, *ProbeInfo, error) {
	sess, err := m.getOrStart(path, audioIdx)
	if err != nil {
		return "", nil, err
	}
	sess.touch()
	return sess.dir, sess.info, nil
}

// Playlist starts (or reuses) a lossless fMP4 HLS remux session for path and returns
// the current index.m3u8 once init.mp4 and at least one segment are ready.
func (m *RemuxManager) Playlist(ctx context.Context, path string) ([]byte, error) {
	return m.PlaylistWithAudio(ctx, path, 0)
}

func (m *RemuxManager) PlaylistWithAudio(ctx context.Context, path string, audioIdx int) ([]byte, error) {
	return m.RenditionPlaylist(ctx, path, audioIdx, "")
}

// RenditionPlaylist returns the video/main playlist or one of its alternate audio renditions.
// All renditions belong to the same FFmpeg session and share the seek lifecycle.
func (m *RemuxManager) RenditionPlaylist(ctx context.Context, path string, audioIdx int, rendition string) ([]byte, error) {
	if rendition != "" && rendition != "native" && rendition != "aac" {
		return nil, ErrRemuxSegment
	}
	sess, err := m.getOrStart(path, audioIdx)
	if err != nil {
		return nil, err
	}
	sess.touch()
	if rendition != "" {
		if !RemuxAudioPlanFor(sess.info, audioIdx).Alternate {
			return nil, ErrRemuxSegment
		}
		sess.logAudioRequest(rendition, "playlist")
	}
	prefix := remuxRenditionPrefix(rendition)

	// Pre-estimate the full VOD playlist from ProbeInfo.Duration (same approach as stream.go's
	// contentHLS) so Apple AVPlayer immediately enters VOD mode with a full scrub bar instead
	// of showing a LIVE badge, while segments are produced on demand (with seek restart).
	if sess.info != nil && sess.info.Duration > 0 {
		return buildVODRemuxRenditionPlaylist(sess.info.Duration, prefix), nil
	}

	playlistPath := filepath.Join(sess.dir, prefix+"index.m3u8")
	initPath := filepath.Join(sess.dir, prefix+"init.mp4")

	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	for {
		if data, ready := readReadyPlaylist(playlistPath, initPath); ready {
			sess.touch()
			return finalizeRemuxPlaylist(data), nil
		}
		if runErr := sess.failed(); runErr != nil {
			return nil, runErr
		}
		doneCh := sess.currentDone()
		select {
		case <-doneCh:
			if data, err := os.ReadFile(playlistPath); err == nil && len(data) > 0 {
				sess.touch()
				return finalizeRemuxPlaylist(data), nil
			}
			if runErr := sess.failed(); runErr != nil {
				return nil, runErr
			}
			return nil, errors.New("remux exited without generating playlist")
		case <-waitCtx.Done():
			return nil, waitCtx.Err()
		case <-ticker.C:
		}
	}
}

// Segment opens init.mp4 or a seg_XXXXX.m4s segment from an active remux session.
func (m *RemuxManager) Segment(ctx context.Context, path, filename string) (*os.File, string, error) {
	return m.SegmentWithAudio(ctx, path, filename, 0)
}

func (m *RemuxManager) SegmentWithAudio(ctx context.Context, path, filename string, audioIdx int) (*os.File, string, error) {
	contentType, ok := remuxContentType(filename)
	if !ok {
		return nil, "", ErrRemuxSegment
	}
	sess, err := m.getOrStart(path, audioIdx)
	if err != nil {
		return nil, "", err
	}
	sess.touch()
	rendition, base := splitRemuxRenditionFile(filename)
	if rendition != "" {
		if !RemuxAudioPlanFor(sess.info, audioIdx).Alternate {
			return nil, "", ErrRemuxSegment
		}
		sess.logAudioRequest(rendition, "segment")
	}
	target := filepath.Join(sess.dir, filename)
	if isRemuxFileReady(sess.dir, filename, false) {
		if f, err := os.Open(target); err == nil {
			return f, contentType, nil
		}
	}

	if segIdx, isSeg := parseRemuxSegmentIndex(base); isSeg {
		if err := sess.ensureRenditionSegmentReachable(segIdx, remuxRenditionPrefix(rendition)); err != nil {
			return nil, "", err
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()

	for {
		if isRemuxFileReady(sess.dir, filename, false) {
			if f, err := os.Open(target); err == nil {
				sess.touch()
				return f, contentType, nil
			}
		}
		if runErr := sess.failed(); runErr != nil {
			return nil, "", runErr
		}
		doneCh := sess.currentDone()
		select {
		case <-doneCh:
			if isRemuxFileReady(sess.dir, filename, true) {
				if f, err := os.Open(target); err == nil {
					sess.touch()
					return f, contentType, nil
				}
			}
			if runErr := sess.failed(); runErr != nil {
				return nil, "", runErr
			}
			log.Warnf("fmp4 remux segment missing: dir=%s audio_index=%d file=%s", filepath.Base(sess.dir), audioIdx, filename)
			return nil, "", os.ErrNotExist
		case <-waitCtx.Done():
			log.Warnf("fmp4 remux segment wait interrupted: dir=%s audio_index=%d file=%s error=%v", filepath.Base(sess.dir), audioIdx, filename, waitCtx.Err())
			return nil, "", waitCtx.Err()
		case <-ticker.C:
		}
	}
}

// isRemuxFileReady ensures init.mp4 and fMP4 segments are non-empty and completely flushed
// before serving. FFmpeg writes init.mp4 in-place before finalizing the first segment, so
// init.mp4 is only considered ready once it is non-empty AND either FFmpeg has exited,
// seg_00000.m4s is published, or index.m3u8 references a segment/endlist.
func isRemuxFileReady(sessDir, filename string, exited bool) bool {
	target := filepath.Join(sessDir, filename)
	st, err := os.Stat(target)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return false
	}
	rendition, base := splitRemuxRenditionFile(filename)
	if base != "init.mp4" {
		return true
	}
	if exited {
		return true
	}
	prefix := remuxRenditionPrefix(rendition)
	if segSt, err := os.Stat(filepath.Join(sessDir, prefix+"seg_00000.m4s")); err == nil && segSt.Size() > 0 {
		return true
	}
	if data, err := os.ReadFile(filepath.Join(sessDir, prefix+"index.m3u8")); err == nil &&
		(bytes.Contains(data, []byte(".m4s")) || bytes.Contains(data, []byte("#EXT-X-ENDLIST"))) {
		return true
	}
	return false
}

func buildVODRemuxPlaylist(duration float64) []byte {
	return buildVODRemuxRenditionPlaylist(duration, "")
}

func buildVODRemuxRenditionPlaylist(duration float64, prefix string) []byte {
	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:7\n")
	fmt.Fprintf(&buf, "#EXT-X-TARGETDURATION:%d\n", remuxSegmentDuration)
	buf.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	buf.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&buf, "#EXT-X-MAP:URI=\"%sinit.mp4\"\n", prefix)

	rem := duration
	idx := 0
	for rem > 0 {
		seg := float64(remuxSegmentDuration)
		if rem < seg {
			seg = rem
		}
		fmt.Fprintf(&buf, "#EXTINF:%.3f,\n", seg)
		fmt.Fprintf(&buf, "%sseg_%05d.m4s\n", prefix, idx)
		idx++
		rem -= seg
	}
	buf.WriteString("#EXT-X-ENDLIST\n")
	return buf.Bytes()
}

func parseRemuxSegmentIndex(filename string) (int, bool) {
	if !remuxSegmentPattern.MatchString(filename) {
		return 0, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(filename, "seg_"), ".m4s")
	idx, err := strconv.Atoi(raw)
	if err != nil || idx < 0 {
		return 0, false
	}
	return idx, true
}

func readReadyPlaylist(playlistPath, initPath string) ([]byte, bool) {
	if _, err := os.Stat(initPath); err != nil {
		return nil, false
	}
	data, err := os.ReadFile(playlistPath)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	if bytes.Contains(data, []byte(".m4s")) || bytes.Contains(data, []byte("#EXT-X-ENDLIST")) {
		return data, true
	}
	return nil, false
}

func finalizeRemuxPlaylist(data []byte) []byte {
	if !bytes.Contains(data, []byte("#EXT-X-ENDLIST")) {
		return data
	}
	return bytes.ReplaceAll(
		data,
		[]byte("#EXT-X-PLAYLIST-TYPE:EVENT"),
		[]byte("#EXT-X-PLAYLIST-TYPE:VOD"),
	)
}

func remuxRenditionPrefix(rendition string) string {
	if rendition == "native" || rendition == "aac" {
		return rendition + "_"
	}
	return ""
}

func splitRemuxRenditionFile(filename string) (string, string) {
	for _, name := range []string{"native", "aac"} {
		if strings.HasPrefix(filename, name+"_") {
			return name, strings.TrimPrefix(filename, name+"_")
		}
	}
	return "", filename
}

func remuxContentType(filename string) (string, bool) {
	rendition, base := splitRemuxRenditionFile(filename)
	if base == "init.mp4" {
		if rendition != "" {
			return "audio/mp4", true
		}
		return "video/mp4", true
	}
	if remuxSegmentPattern.MatchString(base) {
		if rendition != "" {
			return "audio/mp4", true
		}
		return "video/iso.segment", true
	}
	return "", false
}

// RemuxAudioPlan describes the actual output of the Apple-compatible audio policy,
// and whether a separate AAC LC stereo rendition is necessary.
type RemuxAudioPlan struct {
	SourceCodec    string
	SourceChannels int
	Codec          string
	Channels       int
	Copy           bool
	Present        bool
	Alternate      bool
}

func RemuxAudioPlanFor(info *ProbeInfo, audioIdx int) RemuxAudioPlan {
	if info == nil || audioIdx < 0 {
		return RemuxAudioPlan{}
	}
	codec, channels := info.AudioCodec, info.AudioChannels
	present := codec != ""
	if audioIdx < len(info.AudioTracks) {
		codec, channels, present = info.AudioTracks[audioIdx].Codec, info.AudioTracks[audioIdx].Channels, true
	} else if audioIdx != 0 || len(info.AudioTracks) > 0 {
		return RemuxAudioPlan{}
	}
	if !present {
		return RemuxAudioPlan{}
	}
	codec = strings.ToLower(strings.TrimSpace(codec))
	p := RemuxAudioPlan{SourceCodec: codec, SourceChannels: channels, Present: true}
	if isAppleNativeAudioCodec(codec) {
		p.Codec, p.Channels, p.Copy = codec, channels, true
	} else if channels > 2 {
		p.Codec, p.Channels = "eac3", channels
		if p.Channels > 6 {
			p.Channels = 6
		}
	} else {
		p.Codec, p.Channels = "aac", 2
	}
	p.Alternate = p.Codec != "aac" || p.Channels > 2 || p.Channels <= 0
	return p
}

func (p RemuxAudioPlan) ffmpegArgs() []string {
	if p.Copy {
		return []string{"-c:a", "copy"}
	}
	if p.Codec == "eac3" {
		return []string{"-c:a", "eac3", "-ac", strconv.Itoa(p.Channels), "-b:a", "640k"}
	}
	return []string{"-c:a", "aac", "-profile:a", "aac_low", "-ac", "2", "-b:a", "256k"}
}

func (s *remuxSession) logAudioRequest(rendition, kind string) {
	var bit uint32 = 1
	if rendition == "aac" {
		bit = 2
	}
	if kind == "segment" {
		bit <<= 2
	}
	for {
		old := s.renderedAudio.Load()
		if old&bit != 0 {
			return
		}
		if s.renderedAudio.CompareAndSwap(old, old|bit) {
			break
		}
	}
	log.Infof("fmp4 remux audio rendition requested: dir=%s audio_index=%d rendition=%s kind=%s (request does not establish decoder success)", filepath.Base(s.dir), s.audioIdx, rendition, kind)
}

// buildFMP4RemuxArgs constructs FFmpeg arguments for lossless video copy + Apple-compatible audio
// into fMP4 HLS. Incompatible audio receives a native and AAC stereo rendition.
// Expects cmd.Dir to be set to the session output directory so init.mp4,
// segments, and index.m3u8 are always written inside that directory on Windows and Unix alike.
func buildFMP4RemuxArgs(inputPath string, info *ProbeInfo, audioIdx, startIdx int) []string {
	if audioIdx < 0 {
		audioIdx = 0
	}
	if startIdx < 0 {
		startIdx = 0
	}
	args := []string{
		"-nostdin",
		"-loglevel", "error",
	}
	if startIdx > 0 {
		ss := float64(startIdx * remuxSegmentDuration)
		args = append(args, "-noaccurate_seek", "-ss", fmt.Sprintf("%.6f", ss))
	}
	plan := RemuxAudioPlanFor(info, audioIdx)
	args = append(args, "-i", inputPath, "-map", "0:v:0", "-sn", "-c:v", "copy")
	if plan.Present && !plan.Alternate {
		args = append(args, "-map", fmt.Sprintf("0:a:%d", audioIdx))
	}
	if startIdx > 0 {
		args = append(args, "-copyts")
	}

	switch strings.ToLower(strings.TrimSpace(info.VideoCodec)) {
	case "hevc", "h265":
		// Some HEVC MKV/MP4 releases (e.g. Netflix WEB-DL) store VPS/SPS/PPS in-band with an empty
		// 23-byte hvcC header. Apple AVPlayer rejects hvc1/dvh1 init.mp4 without parameter sets,
		// so extract them into hvcC on the fly.
		if info.VideoExtradataSize > 0 && info.VideoExtradataSize <= 23 {
			args = append(args, "-bsf:v", "hevc_mp4toannexb,extract_extradata")
		}
		if info.DolbyVisionProfile == 5 || info.DolbyVisionProfile == 8 {
			// Apple AVPlayer supports Dolby Vision Profile 5 & 8 with dvh1 + -strict unofficial (dvcC).
			args = append(args, "-tag:v", "dvh1", "-strict", "unofficial")
		} else {
			// Standard HEVC / HDR10 / HLG, and Dolby Vision Profile 7 (UHD BluRay dual-layer, unsupported
			// natively by Apple): tag as hvc1 without Profile 7 dvcC so AVPlayer plays the HDR10 base layer.
			args = append(args, "-tag:v", "hvc1")
		}
	}

	if plan.Present && !plan.Alternate {
		args = append(args, plan.ffmpegArgs()...)
	}
	args = append(args, remuxHLSOutputArgs("", startIdx)...)
	if plan.Alternate {
		// Use one input/process for video and both audio renditions so they share source timestamps
		// and seek restarts. No second copy of the video is generated.
		args = append(args, "-map", fmt.Sprintf("0:a:%d", audioIdx), "-vn", "-sn")
		args = append(args, plan.ffmpegArgs()...)
		args = append(args, remuxHLSOutputArgs("native_", startIdx)...)
		args = append(args, "-map", fmt.Sprintf("0:a:%d", audioIdx), "-vn", "-sn",
			"-c:a", "aac", "-profile:a", "aac_low", "-ac", "2", "-b:a", "256k")
		args = append(args, remuxHLSOutputArgs("aac_", startIdx)...)
	}
	return args
}

func remuxHLSOutputArgs(prefix string, startIdx int) []string {
	initFilename, playlistFilename := prefix+"init.mp4", prefix+"index.m3u8"
	if startIdx > 0 {
		initFilename = fmt.Sprintf("%sinit_%05d.mp4", prefix, startIdx)
		playlistFilename = fmt.Sprintf("%sindex_%05d.m3u8", prefix, startIdx)
	}
	args := []string{
		"-f", "hls",
		"-hls_time", strconv.Itoa(remuxSegmentDuration),
		"-hls_list_size", "0",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", initFilename,
		"-hls_flags", "independent_segments+temp_file",
		"-hls_segment_filename", prefix + "seg_%05d.m4s",
	}
	if startIdx > 0 {
		args = append(args, "-start_number", strconv.Itoa(startIdx))
	}
	return append(args, playlistFilename)
}

func isAppleNativeAudioCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "aac", "ac3", "eac3", "alac":
		return true
	default:
		return false
	}
}

func (s *remuxSession) touch() {
	s.lastAccess.Store(time.Now().Unix())
}

func (s *remuxSession) setErr(err error) {
	s.errMu.Lock()
	s.err = err
	s.errMu.Unlock()
}

func (s *remuxSession) failed() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *remuxSession) currentDone() <-chan struct{} {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	if s.done == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return s.done
}

func (s *remuxSession) startAt(startIdx int) error {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	return s.startAtLocked(startIdx)
}

func (s *remuxSession) startAtLocked(startIdx int) error {
	if s.cancel != nil {
		oldCancel := s.cancel
		oldCmd := s.cmd
		oldDone := s.done
		oldCancel()
		if oldDone != nil {
			select {
			case <-oldDone:
			case <-time.After(2 * time.Second):
				if oldCmd != nil && oldCmd.Process != nil {
					_ = oldCmd.Process.Kill()
				}
			}
		}
	}

	args := buildFMP4RemuxArgs(s.inputPath, s.info, s.audioIdx, startIdx)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := executable.HideWindow(exec.CommandContext(ctx, s.ffmpegPath, args...))
	cmd.Dir = s.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	plan := RemuxAudioPlanFor(s.info, s.audioIdx)
	log.Infof("fmp4 remux audio plan: dir=%s start=%d source_tracks=%d selected_index=%d present=%t source=%s/%dch output=%s/%dch copy=%t aac_alternate=%t", filepath.Base(s.dir), startIdx, len(s.info.AudioTracks), s.audioIdx, plan.Present, plan.SourceCodec, plan.SourceChannels, plan.Codec, plan.Channels, plan.Copy, plan.Alternate)
	log.Infof("fmp4 remux command (dir=%s, start=%d): %s", s.dir, startIdx, cmd.String())

	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}

	done := make(chan struct{})
	s.cmd = cmd
	s.cancel = cancel
	s.done = done
	s.startIdx = startIdx
	s.setErr(nil)

	go func() {
		waitErr := cmd.Wait()
		if waitErr != nil && ctx.Err() == nil {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				waitErr = fmt.Errorf("ffmpeg remux failed: %w: %s", waitErr, msg)
			}
			s.setErr(waitErr)
			log.Errorf("fmp4 remux failure: dir=%s start=%d audio_index=%d error=%v", filepath.Base(s.dir), startIdx, s.audioIdx, waitErr)
		}
		close(done)
	}()
	return nil
}

// ensureSegmentReachable checks whether the currently running FFmpeg remux process will
// produce segIdx soon; if the user seeked backward or far ahead, it restarts FFmpeg at segIdx.
func (s *remuxSession) ensureSegmentReachable(segIdx int) error {
	return s.ensureRenditionSegmentReachable(segIdx, "")
}

func (s *remuxSession) ensureRenditionSegmentReachable(segIdx int, prefix string) error {
	s.procMu.Lock()
	defer s.procMu.Unlock()

	if _, err := os.Stat(filepath.Join(s.dir, fmt.Sprintf("%sseg_%05d.m4s", prefix, segIdx))); err == nil {
		return nil
	}

	running := false
	if s.done != nil {
		select {
		case <-s.done:
		default:
			running = true
		}
	}

	if running && segIdx >= s.startIdx {
		highest := s.highestRenditionProducedFrom(s.startIdx, prefix)
		if segIdx <= highest+remuxLookaheadWindow {
			return nil
		}
	}

	// If the previous run already started at <= segIdx and finished cleanly, the file simply
	// ended before segIdx (keyframe alignment at EOF); don't respawn in a loop.
	if !running && s.done != nil && s.startIdx <= segIdx && s.startIdx == 0 {
		return nil
	}

	return s.startAtLocked(segIdx)
}

func (s *remuxSession) highestProducedFrom(startIdx int) int {
	return s.highestRenditionProducedFrom(startIdx, "")
}

func (s *remuxSession) highestRenditionProducedFrom(startIdx int, prefix string) int {
	highest := startIdx - 1
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return highest
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		if idx, ok := parseRemuxSegmentIndex(strings.TrimPrefix(e.Name(), prefix)); ok && idx >= startIdx && idx > highest {
			highest = idx
		}
	}
	return highest
}

func (s *remuxSession) stop() {
	s.procMu.Lock()
	cancel := s.cancel
	cmd := s.cmd
	done := s.done
	s.cancel = nil
	s.cmd = nil
	s.done = nil
	s.procMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
	}
	_ = os.RemoveAll(s.dir)
}
