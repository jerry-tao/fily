package video

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// BuildOfflineRemuxMP4Args constructs FFmpeg arguments that losslessly copy the video stream
// into a single Apple AVPlayer-compatible fragmented MP4 streamed to stdout (pipe:1).
func BuildOfflineRemuxMP4Args(inputPath string, info *ProbeInfo, audioIdx int) []string {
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

	if info != nil {
		switch strings.ToLower(strings.TrimSpace(info.VideoCodec)) {
		case "hevc", "h265":
			if info.VideoExtradataSize > 0 && info.VideoExtradataSize <= 23 {
				args = append(args, "-bsf:v", "hevc_mp4toannexb,extract_extradata")
			}
			if info.DolbyVisionProfile == 5 || info.DolbyVisionProfile == 8 {
				args = append(args, "-tag:v", "dvh1", "-strict", "unofficial")
			} else {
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
				channels := audioChannels
				if channels > 6 {
					channels = 6
				}
				args = append(args, "-c:a", "eac3", "-ac", strconv.Itoa(channels), "-b:a", "640k")
			} else {
				args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "256k")
			}
		}
	} else {
		args = append(args, "-c:a", "copy")
	}

	args = append(args,
		"-f", "mp4",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"pipe:1",
	)
	return args
}

// BuildOfflineTranscodeMP4Args constructs FFmpeg arguments that transcode the source video
// to a lower-bitrate H.264/AAC fragmented MP4 streamed to stdout (pipe:1).
func BuildOfflineTranscodeMP4Args(inputPath string, info *ProbeInfo, spec StreamSpec, hw HWAccel) []string {
	videoCodec := ""
	if info != nil {
		videoCodec = info.VideoCodec
	}
	hwAccel, ok := allHWInfos[effectiveHWAccel(hw, videoCodec)]
	if !ok {
		hwAccel = allHWInfos[HWAccelNone]
	}

	adjusted := spec
	if info != nil {
		adjusted = adjustSpec(spec, info)
	}

	args := []string{
		"-nostdin",
		"-loglevel", "error",
	}
	if len(hwAccel.decoderArgs) != 0 {
		args = append(args, "-hwaccel")
		args = append(args, hwAccel.decoderArgs...)
	}

	args = append(args,
		"-i", inputPath,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-sn",
	)

	encoderArgs := hwAccel.encoderArgs
	if adjusted.Bitrate > 0 && hwAccel.codec == HWAccelVTB {
		encoderArgs = []string{"h264_videotoolbox"}
	}
	args = append(args, "-c:v")
	args = append(args, encoderArgs...)

	if adjusted.Bitrate > 0 {
		bitrate := adjusted.Bitrate
		maxrate := bitrate * 5 / 4
		bufsize := bitrate * 2
		args = append(args,
			"-b:v", strconv.Itoa(bitrate),
			"-maxrate", strconv.Itoa(maxrate),
			"-bufsize", strconv.Itoa(bufsize),
		)
	}

	if adjusted.Width > 0 && adjusted.Height > 0 {
		args = append(args, hwAccel.scaleArgs(adjusted.Width, adjusted.Height)...)
	} else if hwAccel.codec == HWAccelNone {
		args = append(args, "-pix_fmt", "yuv420p")
	}

	args = append(args,
		"-c:a", "aac", "-ac", "2", "-b:a", "128k",
		"-f", "mp4",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"pipe:1",
	)
	return args
}

// EstimateOfflineExportBytes estimates the output size in bytes for progress bar display.
func EstimateOfflineExportBytes(info *ProbeInfo, mode string, spec StreamSpec) int64 {
	if info == nil || info.Duration <= 0 {
		return 0
	}
	var totalBitsPerSec float64
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "remux":
		br := effectiveBitrate(info)
		if br <= 0 {
			return 0
		}
		totalBitsPerSec = float64(br) + 256000
	case "transcode":
		adjusted := adjustSpec(spec, info)
		br := adjusted.Bitrate
		if br <= 0 {
			br = effectiveBitrate(info)
		}
		if br <= 0 {
			return 0
		}
		totalBitsPerSec = float64(br) + 128000
	default:
		return 0
	}
	return int64(math.Round(totalBitsPerSec * info.Duration / 8.0))
}

// FFmpegPath returns the configured ffmpeg executable path.
func (s *Service) FFmpegPath() string {
	return s.config.FFMpegPath
}

// HWAccel returns the configured hardware acceleration mode.
func (s *Service) HWAccel() HWAccel {
	return s.config.HWAccel
}
