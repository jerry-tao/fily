package video

import "strings"

// QualityPreset describes a user-facing playback quality option.
type QualityPreset struct {
	ID     string
	Label  string
	Spec   StreamSpec
	Direct bool
}

// DownscalePresets are ordered from highest to lowest resolution/bandwidth.
var DownscalePresets = []QualityPreset{
	{ID: "1080p", Label: "1080P(8Mb)", Spec: Resolution1080P8M},
	{ID: "720p", Label: "720P(4Mb)", Spec: Resolution720P4M},
	{ID: "540p", Label: "540P(2Mb)", Spec: Resolution540P2M},
}

// StreamOption is returned to clients to populate the quality switcher.
type StreamOption struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Bitrate int    `json:"bitrate,omitempty"`
	Direct  bool   `json:"direct,omitempty"`
}

// StreamCatalog describes the probed source video and available playback options.
type StreamCatalog struct {
	Width              int            `json:"width,omitempty"`
	Height             int            `json:"height,omitempty"`
	Bitrate            int            `json:"bitrate,omitempty"`
	VideoCodec         string         `json:"videoCodec,omitempty"`
	AudioCodec         string         `json:"audioCodec,omitempty"`
	Duration           float64        `json:"duration,omitempty"`
	TranscodeAvailable bool           `json:"transcodeAvailable"`
	RemuxAvailable     bool           `json:"remuxAvailable,omitempty"`
	PreferRemux        bool           `json:"preferRemux,omitempty"`
	Options            []StreamOption `json:"options"`
}

// SupportsAppleFMP4Remux reports whether the probed video stream can be losslessly
// remuxed (-c:v copy) into an Apple AVPlayer / AirPlay-compatible fMP4 HLS stream.
func SupportsAppleFMP4Remux(info *ProbeInfo) bool {
	if info == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(info.VideoCodec)) {
	case "h264", "hevc", "h265", "av1":
		return true
	default:
		return false
	}
}

func effectiveBitrate(info *ProbeInfo) int {
	if info == nil {
		return 0
	}
	if info.VideoBitrate > 0 {
		return info.VideoBitrate
	}
	return info.Bitrate
}

// BuildStreamCatalog returns the direct-play option, optional compatible transcode,
// and all downscale presets that fit the source video without upscaling.
func BuildStreamCatalog(info *ProbeInfo, transcodeAvailable bool) StreamCatalog {
	remuxAvail := transcodeAvailable && SupportsAppleFMP4Remux(info)
	preferRemux := remuxAvail && info != nil &&
		(strings.EqualFold(info.VideoCodec, "hevc") || strings.EqualFold(info.VideoCodec, "h265")) &&
		info.VideoExtradataSize > 0 && info.VideoExtradataSize <= 23
	catalog := StreamCatalog{
		TranscodeAvailable: transcodeAvailable,
		RemuxAvailable:     remuxAvail,
		PreferRemux:        preferRemux,
	}
	var srcBitrate int
	if info != nil {
		srcBitrate = effectiveBitrate(info)
		catalog.Width = info.Width
		catalog.Height = info.Height
		catalog.Bitrate = srcBitrate
		catalog.VideoCodec = info.VideoCodec
		catalog.AudioCodec = info.AudioCodec
		catalog.Duration = info.Duration
	}

	options := []StreamOption{
		{
			ID:      "origin",
			Label:   "原画",
			Width:   catalog.Width,
			Height:  catalog.Height,
			Bitrate: srcBitrate,
			Direct:  true,
		},
	}

	if transcodeAvailable {
		options = append(options, StreamOption{
			ID:      "compatible",
			Label:   "兼容转码",
			Width:   catalog.Width,
			Height:  catalog.Height,
			Bitrate: srcBitrate,
		})
		for _, preset := range DownscalePresets {
			if !fit(preset.Spec, info) {
				continue
			}
			adjusted := adjustSpec(preset.Spec, info)
			options = append(options, StreamOption{
				ID:      preset.ID,
				Label:   preset.Label,
				Width:   adjusted.Width,
				Height:  adjusted.Height,
				Bitrate: adjusted.Bitrate,
			})
		}
	}

	catalog.Options = options
	return catalog
}

// SpecForQuality resolves a quality identifier ("compatible", "1080p", "720p", "540p")
// into a StreamSpec. When info is non-nil, downscale presets are validated so upscaling is rejected.
func SpecForQuality(quality string, info *ProbeInfo) (StreamSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "compatible":
		return Compatible, true
	}
	for _, preset := range DownscalePresets {
		if strings.EqualFold(quality, preset.ID) || strings.EqualFold(quality, preset.Label) {
			if info != nil && !fit(preset.Spec, info) {
				return StreamSpec{}, false
			}
			spec := preset.Spec
			spec.Force = true
			return spec, true
		}
	}
	return StreamSpec{}, false
}
