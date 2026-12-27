package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/video"
)

var (
	ErrQuality              = errors.New("不支持的清晰度或转码参数")
	ErrSession              = errors.New("转码会话已过期")
	ErrTranscodeUnavailable = errors.New("未检测到 FFmpeg，无法转码")
)

func NewVideoService(tmpPath string) (*video.Service, error) {
	return video.NewService(video.ContextConfig{
		Format:            video.FormatHLS,
		SupportVideoCodec: []string{"h264"},
		SupportAudioCodec: []string{"aac"},
		HWAccel:           video.HWAccelAuto,
		TmpPath:           tmpPath,
	})
}

func (s *Service) videoService() *video.Service {
	s.vsOnce.Do(func() {
		vs, err := NewVideoService(filepath.Join(s.dataRoot, ".tmp", "transcode"))
		if err == nil {
			s.vs = vs
		}
	})
	return s.vs
}

func (s *Service) remuxManager() *video.RemuxManager {
	s.remuxOnce.Do(func() {
		vs := s.videoService()
		if vs != nil {
			s.remux = video.NewRemuxManager(vs, filepath.Join(s.dataRoot, ".tmp", "remux"))
		}
	})
	return s.remux
}

func (s *Service) RemuxPlaylist(ctx context.Context, id string) ([]byte, error) {
	return s.RemuxPlaylistForAudio(ctx, id, 0)
}

func (s *Service) RemuxPlaylistForAudio(ctx context.Context, id string, audioIdx int) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return RemuxPlaylistFromFile(ctx, s.remuxManager(), f, audioIdx)
}

func RemuxPlaylistFromFile(ctx context.Context, rm *video.RemuxManager, f *os.File, audioIdx int) ([]byte, error) {
	if rm == nil {
		return nil, ErrTranscodeUnavailable
	}
	path := f.Name()

	// Ensure the fMP4 remux media playlist is ready first.
	mediaPlaylist, err := rm.PlaylistWithAudio(ctx, path, audioIdx)
	if err != nil {
		return nil, err
	}
	_, info, err := rm.SessionInfoWithAudio(path, audioIdx)
	if err != nil {
		return nil, err
	}
	tracks, _ := TracksFromFile(ctx, f)
	if master, ok := buildRemuxMasterPlaylist(info, tracks, audioIdx); ok {
		return master, nil
	}
	return mediaPlaylist, nil
}

func (s *Service) RemuxMediaPlaylist(ctx context.Context, id string) ([]byte, error) {
	return s.RemuxMediaPlaylistForAudio(ctx, id, 0)
}

func (s *Service) RemuxMediaPlaylistForAudio(ctx context.Context, id string, audioIdx int) ([]byte, error) {
	return s.RemuxRenditionPlaylistForAudio(ctx, id, audioIdx, "")
}

func (s *Service) RemuxRenditionPlaylistForAudio(ctx context.Context, id string, audioIdx int, rendition string) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	return RemuxRenditionPlaylistFromFile(ctx, s.remuxManager(), path, audioIdx, rendition)
}

func RemuxMediaPlaylistFromFile(ctx context.Context, rm *video.RemuxManager, path string, audioIdx int) ([]byte, error) {
	return RemuxRenditionPlaylistFromFile(ctx, rm, path, audioIdx, "")
}

func RemuxRenditionPlaylistFromFile(ctx context.Context, rm *video.RemuxManager, path string, audioIdx int, rendition string) ([]byte, error) {
	if rm == nil {
		return nil, ErrTranscodeUnavailable
	}
	return rm.RenditionPlaylist(ctx, path, audioIdx, rendition)
}

func (s *Service) RemuxSubtitlePlaylist(ctx context.Context, id, trackKey string) ([]byte, error) {
	return s.RemuxSubtitlePlaylistForAudio(ctx, id, trackKey, 0)
}

func (s *Service) RemuxSubtitlePlaylistForAudio(ctx context.Context, id, trackKey string, audioIdx int) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	return RemuxSubtitlePlaylistFromFile(ctx, s.remuxManager(), path, trackKey, audioIdx)
}

func RemuxSubtitlePlaylistFromFile(ctx context.Context, rm *video.RemuxManager, path, trackKey string, audioIdx int) ([]byte, error) {
	if rm == nil {
		return nil, ErrTranscodeUnavailable
	}
	_, info, err := rm.SessionInfoWithAudio(path, audioIdx)
	if err != nil {
		return nil, err
	}
	var dur float64
	if info != nil {
		dur = info.Duration
	}
	return buildSubtitleMediaPlaylist(trackKey, dur), nil
}

func (s *Service) RemuxSubtitleVTT(ctx context.Context, id, trackKey string) ([]byte, error) {
	return s.RemuxSubtitleVTTForAudio(ctx, id, trackKey, 0)
}

func (s *Service) RemuxSubtitleVTTForAudio(ctx context.Context, id, trackKey string, audioIdx int) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return RemuxSubtitleVTTFromFile(ctx, s.remuxManager(), f, trackKey, audioIdx)
}

func RemuxSubtitleVTTFromFile(ctx context.Context, rm *video.RemuxManager, f *os.File, trackKey string, audioIdx int) ([]byte, error) {
	if rm == nil {
		return nil, ErrTranscodeUnavailable
	}
	dir, _, err := rm.SessionInfoWithAudio(f.Name(), audioIdx)
	if err == nil && dir != "" {
		cachePath := filepath.Join(dir, "sub_"+trackKey+".vtt")
		if cached, readErr := os.ReadFile(cachePath); readErr == nil && len(cached) > 0 {
			return cached, nil
		}
		data, err := FullSubtitleVTT(ctx, f, trackKey)
		if err != nil {
			return nil, err
		}
		tmp := cachePath + ".tmp"
		if os.WriteFile(tmp, data, 0o600) == nil {
			_ = os.Rename(tmp, cachePath)
		}
		return data, nil
	}
	return FullSubtitleVTT(ctx, f, trackKey)
}

func (s *Service) RemuxSubtitleSegmentVTTForAudio(ctx context.Context, id, trackKey string, start, audioIdx int) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return RemuxSubtitleSegmentVTTFromFile(ctx, s.remuxManager(), f, trackKey, start, audioIdx)
}

func RemuxSubtitleSegmentVTTFromFile(ctx context.Context, rm *video.RemuxManager, f *os.File, trackKey string, start, audioIdx int) ([]byte, error) {
	if rm == nil {
		return nil, ErrTranscodeUnavailable
	}
	dir, _, err := rm.SessionInfoWithAudio(f.Name(), audioIdx)
	if err == nil && dir != "" {
		cachePath := filepath.Join(dir, fmt.Sprintf("sub_%s_%d.vtt", trackKey, start))
		if cached, readErr := os.ReadFile(cachePath); readErr == nil && len(cached) > 0 {
			return cached, nil
		}
		data, err := WindowedSubtitleVTT(ctx, f, trackKey, start, remuxSubtitleWindowSeconds)
		if err != nil {
			return nil, err
		}
		tmp := cachePath + ".tmp"
		if os.WriteFile(tmp, data, 0o600) == nil {
			_ = os.Rename(tmp, cachePath)
		}
		return data, nil
	}
	return WindowedSubtitleVTT(ctx, f, trackKey, start, remuxSubtitleWindowSeconds)
}

func (s *Service) RemuxSegment(ctx context.Context, id, filename string) (*os.File, string, error) {
	return s.RemuxSegmentForAudio(ctx, id, filename, 0)
}

func (s *Service) RemuxSegmentForAudio(ctx context.Context, id, filename string, audioIdx int) (*os.File, string, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, "", err
	}
	path := f.Name()
	_ = f.Close()
	return RemuxSegmentFromFile(ctx, s.remuxManager(), path, filename, audioIdx)
}

func RemuxSegmentFromFile(ctx context.Context, rm *video.RemuxManager, path, filename string, audioIdx int) (*os.File, string, error) {
	if rm == nil {
		return nil, "", ErrTranscodeUnavailable
	}
	return rm.SegmentWithAudio(ctx, path, filename, audioIdx)
}

func (s *Service) Streams(id string) (video.StreamCatalog, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return video.StreamCatalog{}, err
	}
	defer f.Close()
	return StreamsFromFile(s.videoService(), f.Name()), nil
}

func (s *Service) HLSPlaylist(id, quality string, tsURL func(ctxID string, index int) string) ([]byte, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	return StartHLSFromFile(s.videoService(), path, quality, tsURL)
}

func (s *Service) HLSChunk(id, ctxID, quality string, index int) (io.ReadCloser, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	return HLSChunkFromFile(s.videoService(), path, ctxID, quality, index)
}

// StreamOfflineExport streams a single MP4 file (lossless remux or downscaled transcode)
// directly to the HTTP response for mobile offline caching.
func (s *Service) StreamOfflineExport(
	ctx context.Context,
	id string,
	mode string,
	quality string,
	audioIdx int,
	w http.ResponseWriter,
) error {
	vs := s.videoService()
	if vs == nil {
		return ErrTranscodeUnavailable
	}
	f, err := s.Open(id, "file")
	if err != nil {
		return err
	}
	path := f.Name()
	_ = f.Close()

	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := vs.Probe(absPath)
	if err != nil {
		return err
	}

	var args []string
	var spec video.StreamSpec
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "remux":
		if !video.SupportsAppleFMP4Remux(info) {
			return ErrQuality
		}
		args = video.BuildOfflineRemuxMP4Args(absPath, info, audioIdx)
	case "transcode":
		var ok bool
		spec, ok = video.SpecForQuality(quality, info)
		if !ok {
			return ErrQuality
		}
		args = video.BuildOfflineTranscodeMP4Args(absPath, info, spec, vs.HWAccel())
	default:
		return ErrQuality
	}

	cmd := executable.HideWindow(exec.CommandContext(ctx, vs.FFmpegPath(), args...))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	estimated := video.EstimateOfflineExportBytes(info, mode, spec)
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if estimated > 0 {
		w.Header().Set("X-Fily-Estimated-Bytes", strconv.FormatInt(estimated, 10))
	}

	_, copyErr := io.Copy(w, stdout)
	waitErr := cmd.Wait()
	if copyErr != nil {
		return nil // 客户端主动取消或断开连接
	}
	if waitErr != nil && ctx.Err() == nil {
		return fmt.Errorf("offline export failed: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func StreamsFromFile(vs *video.Service, path string) video.StreamCatalog {
	if vs == nil {
		return video.BuildStreamCatalog(nil, false)
	}
	info, err := vs.Probe(path)
	if err != nil {
		return video.BuildStreamCatalog(nil, false)
	}
	cat := video.BuildStreamCatalog(info, true)
	if cat.RemuxAvailable && !cat.PreferRemux {
		if extSubs, err := sidecarsByPath(path); err == nil && len(extSubs) > 0 {
			cat.PreferRemux = true
		}
	}
	return cat
}

func StartHLSFromFile(vs *video.Service, path, quality string, tsURL func(ctxID string, index int) string) ([]byte, error) {
	if vs == nil {
		return nil, ErrTranscodeUnavailable
	}
	info, err := vs.Probe(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, ErrTrackRead
	}
	spec, ok := video.SpecForQuality(quality, info)
	if !ok {
		return nil, ErrQuality
	}
	ctx, err := vs.CreateContext(path, &video.ContextConfig{
		Format:            video.FormatHLS,
		StreamSpec:        []video.StreamSpec{spec},
		SupportVideoCodec: []string{"h264"},
		SupportAudioCodec: []string{"aac"},
		ChunkDuration:     6,
		MaxBuffer:         10,
		MinBuffer:         2,
		IdleTimeout:       60,
		HWAccel:           video.HWAccelAuto,
		TSGenerator: func(index int, _ *video.Stream, c *video.Context) string {
			return tsURL(c.ID(), index) + "\n"
		},
	})
	if err != nil {
		return nil, err
	}
	r, err := ctx.Content()
	if err != nil {
		_ = ctx.Close()
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func HLSChunkFromFile(vs *video.Service, path, ctxID, quality string, index int) (io.ReadCloser, error) {
	if vs == nil {
		return nil, ErrTranscodeUnavailable
	}
	if ctxID == "" || index < 0 {
		return nil, ErrSession
	}
	ctx := vs.Context(ctxID)
	if ctx == nil || filepath.Clean(ctx.Path()) != filepath.Clean(path) {
		return nil, ErrSession
	}
	spec, ok := video.SpecForQuality(quality, ctx.ProbeInfo())
	if !ok {
		return nil, ErrQuality
	}
	stream := ctx.Stream(spec.Name)
	if stream == nil {
		return nil, ErrSession
	}
	return stream.Chunk(index, index)
}
