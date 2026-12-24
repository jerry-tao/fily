package video

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildStreamCatalog4K(t *testing.T) {
	info := &ProbeInfo{
		Width:        3840,
		Height:       2160,
		VideoBitrate: 25_000_000,
		VideoCodec:   "hevc",
		AudioCodec:   "aac",
		Duration:     120,
	}
	cat := BuildStreamCatalog(info, true)
	require.True(t, cat.TranscodeAvailable)
	require.Len(t, cat.Options, 5)
	assert.Equal(t, []string{"origin", "compatible", "1080p", "720p", "540p"}, optionIDs(cat.Options))
	assert.Equal(t, []string{"原画", "兼容转码", "1080P(8Mb)", "720P(4Mb)", "540P(2Mb)"}, optionLabels(cat.Options))
	assert.Equal(t, 1920, cat.Options[2].Width)
	assert.Equal(t, 1080, cat.Options[2].Height)
	assert.Equal(t, 8_000_000, cat.Options[2].Bitrate)
	assert.Equal(t, 1280, cat.Options[3].Width)
	assert.Equal(t, 720, cat.Options[3].Height)
	assert.Equal(t, 4_000_000, cat.Options[3].Bitrate)
	assert.Equal(t, 960, cat.Options[4].Width)
	assert.Equal(t, 540, cat.Options[4].Height)
	assert.Equal(t, 2_000_000, cat.Options[4].Bitrate)
}

func TestBuildStreamCatalog1080PBitrateFiltering(t *testing.T) {
	high := &ProbeInfo{Width: 1920, Height: 1080, VideoBitrate: 16_000_000, VideoCodec: "h264"}
	catHigh := BuildStreamCatalog(high, true)
	assert.Equal(t, []string{"origin", "compatible", "1080p", "720p", "540p"}, optionIDs(catHigh.Options))

	low := &ProbeInfo{Width: 1920, Height: 1080, VideoBitrate: 5_000_000, VideoCodec: "h264"}
	catLow := BuildStreamCatalog(low, true)
	assert.Equal(t, []string{"origin", "compatible", "720p", "540p"}, optionIDs(catLow.Options))
}

func TestBuildStreamCatalog720PAnd480PNoUpscale(t *testing.T) {
	p720 := &ProbeInfo{Width: 1280, Height: 720, VideoBitrate: 2_500_000, VideoCodec: "h264"}
	cat720 := BuildStreamCatalog(p720, true)
	assert.Equal(t, []string{"origin", "compatible", "540p"}, optionIDs(cat720.Options))

	p480 := &ProbeInfo{Width: 854, Height: 480, VideoBitrate: 1_500_000, VideoCodec: "h264"}
	cat480 := BuildStreamCatalog(p480, true)
	assert.Equal(t, []string{"origin", "compatible"}, optionIDs(cat480.Options))
}

func TestBuildStreamCatalogPortraitAndCinemaScope(t *testing.T) {
	portrait := &ProbeInfo{Width: 1080, Height: 1920, VideoBitrate: 12_000_000, VideoCodec: "h264"}
	cat := BuildStreamCatalog(portrait, true)
	require.Equal(t, []string{"origin", "compatible", "1080p", "720p", "540p"}, optionIDs(cat.Options))
	// Portrait 720P should be 720x1280, not 406x720.
	assert.Equal(t, 720, cat.Options[3].Width)
	assert.Equal(t, 1280, cat.Options[3].Height)

	cinema := &ProbeInfo{Width: 1920, Height: 800, VideoBitrate: 12_000_000, VideoCodec: "h264"}
	catCinema := BuildStreamCatalog(cinema, true)
	require.Equal(t, []string{"origin", "compatible", "1080p", "720p", "540p"}, optionIDs(catCinema.Options))
	assert.Equal(t, 1280, catCinema.Options[3].Width)
	assert.Equal(t, 534, catCinema.Options[3].Height)
}

func TestBuildStreamCatalogNoTranscode(t *testing.T) {
	info := &ProbeInfo{Width: 1920, Height: 1080, VideoBitrate: 10_000_000}
	cat := BuildStreamCatalog(info, false)
	assert.False(t, cat.TranscodeAvailable)
	assert.Equal(t, []string{"origin"}, optionIDs(cat.Options))
}

func TestSpecForQuality(t *testing.T) {
	info720 := &ProbeInfo{Width: 1280, Height: 720, VideoBitrate: 6_000_000}
	_, ok := SpecForQuality("1080p", info720)
	assert.False(t, ok)

	spec720, ok := SpecForQuality("720p", info720)
	require.True(t, ok)
	assert.Equal(t, "720P(4Mb)", spec720.Name)
	assert.Equal(t, 4_000_000, spec720.Bitrate)
	assert.True(t, spec720.Force)

	spec540, ok := SpecForQuality("540p", info720)
	require.True(t, ok)
	assert.Equal(t, "540P(2Mb)", spec540.Name)
	assert.Equal(t, 2_000_000, spec540.Bitrate)

	specCompat, ok := SpecForQuality("compatible", info720)
	require.True(t, ok)
	assert.Equal(t, "Compatible", specCompat.Name)
}

func TestDownscaleHLSTranscode(t *testing.T) {
	service, err := NewService(ContextConfig{
		Format:  FormatHLS,
		HWAccel: HWAccelAuto,
	})
	require.NoError(t, err)
	defer func() { _ = service.Stop() }()

	src := generateMedia(t, service, "hd.mp4",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=10:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-c:a", "aac")

	info, err := service.Probe(src)
	require.NoError(t, err)
	spec, ok := SpecForQuality("540p", info)
	require.True(t, ok)

	ctx, err := service.CreateContext(src, &ContextConfig{
		Format:        FormatHLS,
		StreamSpec:    []StreamSpec{spec},
		ChunkDuration: 6,
		MaxBuffer:     4,
		MinBuffer:     1,
	})
	require.NoError(t, err)
	defer func() { _ = ctx.Close() }()

	stream := ctx.Stream(spec.Name)
	require.NotNil(t, stream)
	assert.Equal(t, 960, stream.Width())
	assert.Equal(t, 540, stream.Height())

	ch, err := stream.Chunk(0, 0)
	require.NoError(t, err)
	data, err := io.ReadAll(ch)
	require.NoError(t, ch.Close())
	require.NoError(t, err)
	require.NotEmpty(t, data)

	tsPath := filepath.Join(t.TempDir(), "chunk0.ts")
	require.NoError(t, os.WriteFile(tsPath, data, 0o600))
	probed, err := service.Probe(tsPath)
	require.NoError(t, err)
	assert.Equal(t, 960, probed.Width)
	assert.Equal(t, 540, probed.Height)
	assert.Equal(t, "h264", probed.VideoCodec)
	assert.Equal(t, "aac", probed.AudioCodec)
}

func optionIDs(opts []StreamOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.ID
	}
	return out
}

func optionLabels(opts []StreamOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.Label
	}
	return out
}
