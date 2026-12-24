package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"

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

func (s *Service) Streams(id string) (video.StreamCatalog, error) {
	f, err := s.Open(id, "file")
	if err != nil {
		return video.StreamCatalog{}, err
	}
	path := f.Name()
	_ = f.Close()
	return StreamsFromFile(s.videoService(), path), nil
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

func StreamsFromFile(vs *video.Service, path string) video.StreamCatalog {
	if vs == nil {
		return video.BuildStreamCatalog(nil, false)
	}
	info, err := vs.Probe(path)
	if err != nil {
		return video.BuildStreamCatalog(nil, false)
	}
	return video.BuildStreamCatalog(info, true)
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
