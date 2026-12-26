package video

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/log"
)

var ErrFFMpegNotFound = errors.New("ffmpeg not found")

const (
	ffmpeg  = "ffmpeg"
	ffprobe = "ffprobe"
)

func NewService(config ContextConfig) (*Service, error) {
	err := resolveFFMpeg(&config)
	if err != nil {
		return nil, err
	}
	if config.Format == FormatHLS {
		setHLSDefaultValue(&config)
	}

	accel := probeHWAccel(config.FFMpegPath, config.HWAccel)
	if accel != config.HWAccel {
		if config.HWAccel == HWAccelAuto {
			log.Infof("auto detected hardware acceleration: %s", accel)
		} else {
			log.Infof("hardware acceleration changed from %s to %s", config.HWAccel, accel)
		}

		config.HWAccel = accel
	}

	if len(config.SupportVideoCodec) == 0 {
		config.SupportVideoCodec = []string{"h264"}
	}
	if len(config.SupportAudioCodec) == 0 {
		config.SupportAudioCodec = []string{"aac"}
	}

	if config.TmpPath == "" {
		config.TmpPath = os.TempDir()
	}
	if config.Strategy == 0 {
		config.Strategy = StrategyLazy
	}

	if len(config.StreamSpec) == 0 {
		config.StreamSpec = []StreamSpec{
			Origin,
		}
	}

	return &Service{
		config:   config,
		contexts: make(map[string]*Context),
	}, nil
}

func setHLSDefaultValue(config *ContextConfig) {
	if config.ListGenerator == nil {
		config.ListGenerator = DefaultListGenerator
	}
	if config.TSGenerator == nil {
		config.TSGenerator = DefaultTSGenerator
	}
	if config.ChunkDuration == 0 {
		config.ChunkDuration = defaultChunkDuration
	}

	if config.MaxBuffer == 0 {
		config.MaxBuffer = defaultMaxBuffer
	}
	if config.MinBuffer == 0 {
		config.MinBuffer = defaultMinBuffer
	}
}

func resolveFFMpeg(config *ContextConfig) error {
	if config.FFMpegPath == "" {
		config.FFMpegPath = executable.Find(ffmpeg)
	}
	if config.FFProbePath == "" {
		config.FFProbePath = executable.Find(ffprobe)
	}
	if config.FFMpegPath == "" || config.FFProbePath == "" {
		return ErrFFMpegNotFound
	}
	// get the version and check the path is valid
	ffmpegVer, err := ffmpegVersion(config.FFMpegPath)
	if err != nil {
		return err
	}
	ffprobeVer, err := ffprobeVersion(config.FFProbePath)
	if err != nil {
		return err
	}

	log.Infof("ffmpeg version: %s, ffprobe version: %s", ffmpegVer, ffprobeVer)

	return nil
}

type Service struct {
	m        sync.Mutex
	contexts map[string]*Context
	config   ContextConfig
}

// TODO live stream support
const (
	FormatMP4 = "mp4"
	FormatFLV = "flv"
	FormatHLS = "hls"
	FormatTS  = "ts"
)

func supportedFormat(format string) bool {
	return format == FormatMP4 || format == FormatFLV || format == FormatHLS || format == FormatTS
}

var ErrInvalidFormat = errors.New("invalid format")

func (s *Service) CreateContext(path string, config *ContextConfig) (*Context, error) {
	config = s.mergeConfig(config)
	if err := config.valid(); err != nil {
		return nil, err
	}

	if !supportedFormat(config.Format) {
		return nil, ErrInvalidFormat
	}

	info, err := s.Probe(path)
	if err != nil {
		return nil, err
	}

	// Only the individual context owns its temporary directory. Other
	// instances and user files may share the parent.
	if err := os.MkdirAll(config.TmpPath, 0o700); err != nil {
		return nil, err
	}
	config.TmpPath, err = os.MkdirTemp(config.TmpPath, "context-")
	if err != nil {
		return nil, err
	}
	id := filepath.Base(config.TmpPath)
	context, err := newContext(id, path, config, info, s.stopContext)
	if err != nil {
		_ = os.RemoveAll(config.TmpPath)
		return nil, err
	}

	s.m.Lock()
	s.contexts[id] = context
	s.m.Unlock()

	return context, nil
}

func (s *Service) mergeConfig(config *ContextConfig) *ContextConfig {
	var local ContextConfig
	if config != nil {
		local = *config
	}
	config = &local
	if config.Strategy == 0 {
		config.Strategy = s.config.Strategy
	}
	if config.ListGenerator == nil {
		config.ListGenerator = s.config.ListGenerator
	}
	if config.TSGenerator == nil {
		config.TSGenerator = s.config.TSGenerator
	}
	if config.TmpPath == "" {
		config.TmpPath = s.config.TmpPath
	}
	if config.FFMpegPath == "" {
		config.FFMpegPath = s.config.FFMpegPath
	}
	if config.FFProbePath == "" {
		config.FFProbePath = s.config.FFProbePath
	}
	if config.ChunkDuration == 0 {
		config.ChunkDuration = s.config.ChunkDuration
	}
	if config.Format == "" {
		config.Format = s.config.Format
	}
	if config.StreamSpec == nil {
		config.StreamSpec = s.config.StreamSpec
	}
	if len(config.SupportVideoCodec) == 0 {
		config.SupportVideoCodec = s.config.SupportVideoCodec
	}
	if len(config.SupportAudioCodec) == 0 {
		config.SupportAudioCodec = s.config.SupportAudioCodec
	}
	if config.HWAccel == HWAccelAuto {
		config.HWAccel = s.config.HWAccel
	}
	if config.MaxBuffer == 0 {
		config.MaxBuffer = s.config.MaxBuffer
	}
	if config.MinBuffer == 0 {
		config.MinBuffer = s.config.MinBuffer
	}

	return config
}

type AudioTrack struct {
	Index    int
	Codec    string
	Channels int
	Key      string
}

type ProbeInfo struct {
	Duration           float64
	VideoBitrate       int
	AudioBitrate       int
	Bitrate            int
	HasBFrame          bool
	FrameRate          float64
	Width              int
	Height             int
	AudioCodec         string
	AudioChannels      int
	VideoCodec         string
	VideoExtradataSize int
	DolbyVisionProfile int

	// AudioBitrate int // Not always available
	Format      string
	AudioTracks []AudioTrack
}

func (s *Service) Stop() error {
	s.m.Lock()
	contexts := make([]*Context, 0, len(s.contexts))
	for _, c := range s.contexts {
		contexts = append(contexts, c)
	}
	s.m.Unlock()

	for _, c := range contexts {
		err := c.Close()
		if err != nil {
			return err
		}
	}

	return nil
}

var (
	ErrStreamNotFound = errors.New("stream not found")
	ErrNoVideoFound   = errors.New("no video stream found")
)

func (s *Service) Probe(path string) (*ProbeInfo, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	args := []string{
		"-v", "error", "-show_entries", "format:stream", "-of", "json", path,
	}

	probeCmd := executable.HideWindow(exec.Command(s.config.FFProbePath, args...))
	log.Debugf("Running command: %s", probeCmd.String())
	output, err := probeCmd.Output()
	if err != nil {
		return nil, err
	}
	info := &ProbeResult{}
	err = json.Unmarshal(output, info)
	if err != nil {
		return nil, err
	}

	if len(info.Streams) == 0 {
		return nil, ErrNoVideoFound
	}

	return s.resolveProbeResult(info)
}

func (s *Service) resolveProbeResult(info *ProbeResult) (*ProbeInfo, error) {
	var (
		videoCount int
		err        error
		probe      ProbeInfo
	)
	// TODO should be for range streams here
	videoCount = s.resolveProbeStream(info, videoCount, &probe)
	if videoCount == 0 {
		return nil, ErrNoVideoFound
	}

	bitrate, err := strconv.Atoi(info.Format.BitRate)
	if err != nil {
		log.Warnf("failed to parse bitrate: %v", err)
	}
	// if format has no duration, try use the first video stream duration
	duration, err := strconv.ParseFloat(info.Format.Duration, 64)
	if err != nil {
		return nil, err
	}

	probe.Duration = duration
	probe.Format = info.Format.FormatName
	probe.Bitrate = bitrate

	return &probe, nil
}

func (s *Service) resolveProbeStream(info *ProbeResult, videoCount int, probe *ProbeInfo) int {
	for _, stream := range info.Streams {
		// if we have more than one video stream, we only use the first one.
		// Some video files have multiple video streams, one is the main video stream, the other is the thumbnail.
		if stream.CodecType == "video" {
			videoCount++
			if videoCount > 1 {
				continue
			}
			probe.HasBFrame = stream.HasBFrames > 0
			// we try
			if bitrate, err := strconv.Atoi(stream.BitRate); err == nil && bitrate > 0 {
				probe.VideoBitrate = bitrate
			}
			probe.VideoCodec = stream.CodecName
			probe.VideoExtradataSize = stream.ExtradataSize
			for _, sd := range stream.SideDataList {
				if sd.DVProfile > 0 || strings.Contains(strings.ToUpper(sd.SideDataType), "DOVI") {
					if sd.DVProfile > 0 {
						probe.DolbyVisionProfile = sd.DVProfile
					} else if probe.DolbyVisionProfile == 0 {
						probe.DolbyVisionProfile = 8
					}
				}
			}
			probe.Width = stream.Width
			probe.Height = stream.Height
			probe.FrameRate = resolveFrameRate(stream.RFrameRate)
			if probe.FrameRate == 0 {
				probe.FrameRate = resolveFrameRate(stream.AvgFrameRate)
			}
		}
		if stream.CodecType == "audio" {
			probe.AudioTracks = append(probe.AudioTracks, AudioTrack{
				Index:    len(probe.AudioTracks),
				Codec:    stream.CodecName,
				Channels: stream.Channels,
			})
			if probe.AudioCodec == "" {
				probe.AudioCodec = stream.CodecName
				probe.AudioChannels = stream.Channels
			}
		}
	}

	return videoCount
}

func probeHWAccel(ffmpeg string, accel HWAccel) HWAccel {
	switch accel {
	case HWAccelNone:
		return HWAccelNone
	case HWAccelAuto:
		switch runtime.GOOS {
		case "linux":
			for _, a := range []HWAccel{HWAccelQSV, HWAccelVAAPI, HWAccelNVENC, HWAccelAMF} {
				if allHWInfos[a].detector(ffmpeg) {
					return a
				}
			}
		case "darwin":
			// on Mac, vtb should be supported.
			if allHWInfos[HWAccelVTB].detector(ffmpeg) {
				return HWAccelVTB
			}
		case "windows":
			for _, a := range []HWAccel{HWAccelQSV, HWAccelNVENC, HWAccelAMF} {
				if allHWInfos[a].detector(ffmpeg) {
					return a
				}
			}
		}
	default:
		if allHWInfos[accel].detector(ffmpeg) {
			return accel
		}
	}

	return HWAccelNone
}

// Why do we keep the contexts any way.
func (s *Service) stopContext(id string, normal CloseReason) {
	s.m.Lock()
	defer s.m.Unlock()
	delete(s.contexts, id)
}

// TODO could be nil, should we return error?
func (s *Service) Context(id string) *Context {
	s.m.Lock()
	defer s.m.Unlock()

	return s.contexts[id]
}

//nolint:tagliatelle
type ProbeResult struct {
	Streams []struct {
		CodecType     string `json:"codec_type"`
		CodecName     string `json:"codec_name"`
		BitRate       string `json:"bit_rate"`
		Width         int    `json:"width,omitempty"`
		Height        int    `json:"height,omitempty"`
		Channels      int    `json:"channels,omitempty"`
		HasBFrames    int    `json:"has_b_frames,omitempty"`
		ExtradataSize int    `json:"extradata_size,omitempty"`
		RFrameRate    string `json:"r_frame_rate"`
		AvgFrameRate  string `json:"avg_frame_rate"`
		SideDataList  []struct {
			SideDataType string `json:"side_data_type"`
			DVProfile    int    `json:"dv_profile,omitempty"`
		} `json:"side_data_list,omitempty"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
}

func resolveFrameRate(rate string) float64 {
	parts := strings.Split(rate, "/")
	if len(parts) == 2 {
		num, err := strconv.Atoi(parts[0])
		if err != nil {
			log.Warnf("failed to parse frame rate: %v", err)
		}
		den, err := strconv.Atoi(parts[1])
		if err != nil {
			log.Warnf("failed to parse frame rate: %v", err)
		}

		return float64(num) / float64(den)
	}

	return 0
}

func ffmpegVersion(path string) (string, error) {
	out, err := executable.HideWindow(exec.Command(path, "-version")).Output()
	if err != nil {
		return "", err
	}

	return string(out), nil
}

func ffprobeVersion(path string) (string, error) {
	out, err := executable.HideWindow(exec.Command(path, "-version")).Output()
	if err != nil {
		return "", err
	}

	return string(out), nil
}
