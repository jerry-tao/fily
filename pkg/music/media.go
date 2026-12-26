// Package music indexes audio in Fily buckets and prepares seekable playback files.
package music

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/executable"
)

var audioExtensions = map[string]bool{".mp3": true, ".flac": true, ".ape": true, ".m4a": true, ".aac": true, ".wav": true, ".aif": true, ".aiff": true, ".ogg": true, ".oga": true, ".opus": true, ".wma": true, ".wv": true, ".mka": true, ".alac": true}

func IsAudio(name string) bool { return audioExtensions[strings.ToLower(filepath.Ext(name))] }

type Audio struct {
	Codec    string  `json:"codec"`
	Rate     int     `json:"rate"`
	Bits     int     `json:"bits,omitempty"`
	Channels int     `json:"channels"`
	Layout   string  `json:"layout,omitempty"`
	Duration float64 `json:"duration"`
	Index    int     `json:"index"`
	Sample   string  `json:"sample"`
	Mime     string  `json:"mime"`
}
type Option struct {
	Mode     string `json:"mode"`
	Mime     string `json:"mime"`
	Rate     int    `json:"rate"`
	Bits     int    `json:"bits,omitempty"`
	Channels int    `json:"channels"`
	Codec    string `json:"codec"`
	Cached   bool   `json:"cached,omitempty"`
}
type metadata struct {
	Audio
	Tags    map[string]string
	Picture int
}
type probeStream struct {
	Index       int
	Codec       string `json:"codec_name"`
	Type        string `json:"codec_type"`
	Rate        string `json:"sample_rate"`
	RawBits     string `json:"bits_per_raw_sample"`
	Bits        int    `json:"bits_per_sample"`
	Channels    int
	Layout      string `json:"channel_layout"`
	Sample      string `json:"sample_fmt"`
	Disposition struct {
		Default  int
		Attached int `json:"attached_pic"`
	}
	Tags map[string]string
}

const demuxers = "aac,aiff,ape,asf,flac,matroska,webm,mov,mp3,ogg,wav,wv"

func mediaInput(path string) []string {
	return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", demuxers, "-i", path}
}
func runMedia(ctx context.Context, tool string, args []string, out io.Writer) error {
	binary := executable.Find(tool)
	if binary == "" {
		return fmt.Errorf("缺少媒体工具 %s", tool)
	}
	cmd := executable.HideWindow(exec.CommandContext(ctx, binary, args...))
	if out != nil {
		cmd.Stdout = out
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s 失败：%w", tool, err)
	}
	return nil
}
func probe(ctx context.Context, path string) (metadata, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := append([]string{"-v", "error", "-show_error", "-show_streams", "-show_format", "-of", "json"}, mediaInput(path)...)
	var output bytes.Buffer
	if err := runMedia(ctx, "ffprobe", args, &output); err != nil {
		var failure struct {
			Error struct {
				Message string `json:"string"`
			}
		}
		if json.Unmarshal(output.Bytes(), &failure) == nil && failure.Error.Message != "" {
			if failure.Error.Message == "Invalid data found when processing input" {
				return metadata{}, errors.New("FFprobe 无法识别音频数据，请检查文件是否损坏或格式是否正确")
			}
			return metadata{}, fmt.Errorf("FFprobe 读取失败：%s", failure.Error.Message)
		}
		return metadata{}, err
	}
	var p struct {
		Format struct {
			Name     string `json:"format_name"`
			Duration string
			Tags     map[string]string
		}
		Streams []probeStream
	}
	if err := json.Unmarshal(output.Bytes(), &p); err != nil {
		return metadata{}, err
	}
	m := metadata{Tags: map[string]string{}, Picture: -1}
	var audio *probeStream
	for i := range p.Streams {
		s := &p.Streams[i]
		if s.Type == "audio" && (audio == nil || s.Disposition.Default == 1) {
			audio = s
		}
		if s.Disposition.Attached == 1 {
			m.Picture = s.Index
		}
	}
	if audio == nil {
		return m, errors.New("文件没有音频轨道")
	}
	for _, tags := range []map[string]string{p.Format.Tags, audio.Tags} {
		for k, v := range tags {
			m.Tags[strings.ToLower(k)] = v
		}
	}
	m.Index = audio.Index
	m.Codec = audio.Codec
	m.Sample = audio.Sample
	m.Layout = audio.Layout
	m.Channels = audio.Channels
	m.Rate, _ = strconv.Atoi(audio.Rate)
	m.Bits, _ = strconv.Atoi(audio.RawBits)
	if m.Bits == 0 {
		m.Bits = audio.Bits
	}
	m.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	m.Mime = mimeFor(p.Format.Name, m.Codec)
	return m, nil
}
func mimeFor(container, codec string) string {
	switch strings.Split(container, ",")[0] {
	case "mov":
		if codec == "alac" {
			return `audio/mp4; codecs="alac"`
		}
		if codec == "aac" {
			return `audio/mp4; codecs="mp4a.40.2"`
		}
		return "audio/mp4"
	case "mp3":
		return "audio/mpeg"
	case "flac":
		return "audio/flac"
	case "aac":
		return "audio/aac"
	case "wav":
		return "audio/wav"
	case "ogg":
		return fmt.Sprintf("audio/ogg; codecs=%q", codec)
	case "aiff":
		return "audio/aiff"
	case "asf":
		return "audio/x-ms-wma"
	case "ape":
		return "audio/x-ape"
	case "wv":
		return "audio/x-wavpack"
	default:
		return "audio/x-matroska"
	}
}
func (a Audio) options() []Option {
	opts := []Option{{Mode: "original", Mime: a.Mime, Rate: a.Rate, Bits: a.Bits, Channels: a.Channels, Codec: a.Codec}}
	remux := map[string]string{"aac": "audio/mp4", "alac": "audio/mp4", "mp3": "audio/mpeg", "flac": "audio/flac", "opus": "audio/ogg", "vorbis": "audio/ogg"}[a.Codec]
	if remux != "" && !strings.HasPrefix(a.Mime, remux) {
		mime := remux
		if remux == "audio/mp4" {
			mime = mimeFor("mov", a.Codec)
		}
		opts = append(opts, Option{Mode: "copy", Mime: mime, Rate: a.Rate, Bits: a.Bits, Channels: a.Channels, Codec: a.Codec})
	}
	integer := strings.HasPrefix(a.Sample, "s") || strings.HasPrefix(a.Sample, "u")
	if integer && a.Bits > 0 && a.Bits <= 32 && a.Channels <= 8 && (strings.HasPrefix(a.Codec, "pcm_") || a.Codec == "ape" || a.Codec == "alac" || a.Codec == "wavpack" || a.Codec == "flac") {
		opts = append(opts, Option{Mode: "flac", Mime: "audio/flac", Rate: a.Rate, Bits: a.Bits, Channels: a.Channels, Codec: "flac"})
	}
	for _, target := range []struct {
		mode, mime string
		rates      []int
	}{{"aac", "audio/mp4", []int{7350, 8000, 11025, 12000, 16000, 22050, 24000, 32000, 44100, 48000, 64000, 88200, 96000}}, {"mp3", "audio/mpeg", []int{8000, 11025, 12000, 16000, 22050, 24000, 32000, 44100, 48000}}} {
		rate := target.rates[0]
		for _, r := range target.rates {
			if r <= a.Rate {
				rate = r
			}
		}
		opts = append(opts, Option{Mode: target.mode, Mime: target.mime, Rate: rate, Channels: min(2, a.Channels), Codec: target.mode})
	}
	return opts
}
