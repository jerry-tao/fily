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

type remuxSession struct {
	key        string
	dir        string
	info       *ProbeInfo
	cmd        *exec.Cmd
	cancel     context.CancelFunc
	done       chan struct{}
	errMu      sync.Mutex
	err        error
	lastAccess atomic.Int64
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

	args := buildFMP4RemuxArgs(absPath, info, audioIdx)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := executable.HideWindow(exec.CommandContext(ctx, m.vs.config.FFMpegPath, args...))
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	log.Infof("fmp4 remux command (dir=%s): %s", dir, cmd.String())

	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	sess := &remuxSession{
		key:    key,
		dir:    dir,
		info:   info,
		cmd:    cmd,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	sess.touch()

	go func() {
		waitErr := cmd.Wait()
		if waitErr != nil && ctx.Err() == nil {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				waitErr = fmt.Errorf("ffmpeg remux failed: %w: %s", waitErr, msg)
			}
			sess.setErr(waitErr)
			log.Error(waitErr)
		}
		close(sess.done)
	}()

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
	sess, err := m.getOrStart(path, audioIdx)
	if err != nil {
		return nil, err
	}
	sess.touch()

	playlistPath := filepath.Join(sess.dir, "index.m3u8")
	initPath := filepath.Join(sess.dir, "init.mp4")

	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	for {
		if data, ready := readReadyPlaylist(playlistPath, initPath); ready {
			sess.touch()
			return data, nil
		}
		if runErr := sess.failed(); runErr != nil {
			return nil, runErr
		}
		select {
		case <-sess.done:
			if data, err := os.ReadFile(playlistPath); err == nil && len(data) > 0 {
				sess.touch()
				return data, nil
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

	target := filepath.Join(sess.dir, filename)
	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()

	for {
		if f, err := os.Open(target); err == nil {
			sess.touch()
			return f, contentType, nil
		}
		if runErr := sess.failed(); runErr != nil {
			return nil, "", runErr
		}
		select {
		case <-sess.done:
			if f, err := os.Open(target); err == nil {
				sess.touch()
				return f, contentType, nil
			}
			return nil, "", os.ErrNotExist
		case <-waitCtx.Done():
			return nil, "", waitCtx.Err()
		case <-ticker.C:
		}
	}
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

func remuxContentType(filename string) (string, bool) {
	if filename == "init.mp4" {
		return "video/mp4", true
	}
	if remuxSegmentPattern.MatchString(filename) {
		return "video/iso.segment", true
	}
	return "", false
}

// buildFMP4RemuxArgs constructs FFmpeg arguments for lossless video copy + Apple-compatible audio
// into an fMP4 HLS stream. Expects cmd.Dir to be set to the session output directory so init.mp4,
// segments, and index.m3u8 are always written inside that directory on Windows and Unix alike.
func buildFMP4RemuxArgs(inputPath string, info *ProbeInfo, audioIdx int) []string {
	if audioIdx < 0 {
		audioIdx = 0
	}
	args := []string{
		"-nostdin",
		"-loglevel", "error",
		"-i", inputPath,
		"-map", "0:v:0",
		"-map", fmt.Sprintf("0:a:%d?", audioIdx),
		"-sn",
		"-c:v", "copy",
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

	audioCodec := info.AudioCodec
	audioChannels := info.AudioChannels
	if audioIdx < len(info.AudioTracks) {
		audioCodec = info.AudioTracks[audioIdx].Codec
		audioChannels = info.AudioTracks[audioIdx].Channels
	}

	if audioCodec != "" {
		if isAppleNativeAudioCodec(audioCodec) {
			args = append(args, "-c:a", "copy")
		} else if audioChannels > 2 {
			// Transcode DTS / TrueHD / multi-channel PCM to 5.1 EAC3 for AirPods Spatial Audio & AirPlay.
			channels := audioChannels
			if channels > 6 {
				channels = 6
			}
			args = append(args, "-c:a", "eac3", "-ac", strconv.Itoa(channels), "-b:a", "640k")
		} else {
			args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "256k")
		}
	}

	args = append(args,
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "0",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_flags", "independent_segments+temp_file",
		"-hls_segment_filename", "seg_%05d.m4s",
		"index.m3u8",
	)

	return args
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

func (s *remuxSession) stop() {
	s.cancel()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
	}
	_ = os.RemoveAll(s.dir)
}
