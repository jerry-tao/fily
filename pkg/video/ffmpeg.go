package video

import (
	"fmt"
	"path/filepath"
	"strconv"
)

func (s *Stream) buildFFMpegArgs(start int, transcode bool, format string, pipe bool) []string {
	videoCodec := ""
	if s.probe != nil {
		videoCodec = s.probe.VideoCodec
	}
	hwAccel, ok := allHWInfos[effectiveHWAccel(s.context.contextConfig.HWAccel, videoCodec)]
	if !ok {
		hwAccel = allHWInfos[HWAccelNone]
	}

	args := []string{
		"-loglevel", "debug", // set log level to debug, only debug level could get ts ended.
		"-noaccurate_seek",
		"-noautorotate",
	}

	if start > 0 {
		ss := float64(start)
		if s.format == FormatHLS {
			ss = ss * float64(s.context.contextConfig.ChunkDuration)
		}

		args = append(args, "-ss", fmt.Sprintf("%.6f", ss))
	}

	if len(hwAccel.decoderArgs) != 0 && transcode {
		args = append(args, "-hwaccel")
		args = append(args, hwAccel.decoderArgs...)
	}

	args = append(args, "-i", s.context.path)
	args = append(args, "-map", "0:v:0", "-map", "0:a:0?")
	args = append(args, "-y", "-copyts", "-fflags", "+genpts")
	// args = append(args, "-start_at_zero")
	if format == FormatHLS {
		args = append(args, "-f", "mpegts")
	}
	if !transcode {
		args = append(args, "-c", "copy")
	} else {
		// if transcode, we only support h264 and aac
		encoderArgs := hwAccel.encoderArgs
		if s.spec.Bitrate > 0 && hwAccel.codec == HWAccelVTB {
			// Prefer target bitrate over constant-quality -q:v on VideoToolbox.
			encoderArgs = []string{"h264_videotoolbox"}
		}
		args = append(args, "-c:v")
		args = append(args, encoderArgs...)

		if s.spec.Bitrate > 0 {
			bitrate := s.spec.Bitrate
			maxrate := bitrate * 5 / 4
			bufsize := bitrate * 2
			args = append(args,
				"-b:v", strconv.Itoa(bitrate),
				"-maxrate", strconv.Itoa(maxrate),
				"-bufsize", strconv.Itoa(bufsize),
			)
		}

		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "128k")
		if s.spec.Width > 0 && s.spec.Height > 0 {
			args = append(args, hwAccel.scaleArgs(s.spec.Width, s.spec.Height)...)
		} else {
			switch hwAccel.codec {
			case HWAccelNone:
				args = append(args, "-pix_fmt", "yuv420p")
			case HWAccelQSV:
				args = append(args, "-vf", "vpp_qsv=tonemap=1:format=nv12")
			case HWAccelVAAPI, HWAccelVAAPILP:
				args = append(args, "-vf", "format=nv12|vaapi,hwupload,scale_vaapi=format=nv12")
			case HWAccelNVENC:
				args = append(args, "-vf", "format=nv12|cuda,hwupload,scale_cuda=passthrough=0")
			default:
				args = append(args, "-vf", "format=nv12")
			}
		}
	}

	if format == FormatMP4 {
		args = append(args, "-movflags", "frag_keyframe+empty_moov")
	}
	if format == FormatMP4 || format == FormatFLV {
		args = append(args, "-f", format)
	}
	if format == FormatHLS {
		args = append(args, s.buildHLSArgs(start, transcode)...)
	}

	if pipe {
		args = append(args, "pipe:1")
	}

	return args
}

func (s *Stream) buildHLSArgs(start int, transcode bool) []string {
	dir := s.segmentDir()
	args := []string{
		"-max_delay", "5000000",
		"-avoid_negative_ts", "disabled",
		"-f", "segment",
		"-segment_format", "mpegts",
		"-segment_list", filepath.Join(dir, "index.m3u8"),
		"-segment_list_type", "m3u8",
		"-segment_time", formatTime(s.context.contextConfig.ChunkDuration),
		"-segment_start_number", strconv.Itoa(start),
		"-break_non_keyframes", "1",
		"-individual_header_trailer", "0",
		"-write_header_trailer", "0",
	}
	if transcode {
		args = append(args, "-force_key_frames", "expr:gte(t,n_forced*3)")
	}
	args = append(args, filepath.Join(dir, "%d.ts"))

	return args
}
