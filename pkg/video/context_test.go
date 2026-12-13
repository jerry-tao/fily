package video

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAdjustSpecReturnsOriginalSpecWhenForceAndBitrateSet(t *testing.T) {
	spec := StreamSpec{Force: true, Bitrate: 5000}
	info := &ProbeInfo{VideoBitrate: 1000}
	result := adjustSpec(spec, info)
	assert.Equal(t, spec, result)
}

func TestAdjustSpecDoublesBitrateForNonH264(t *testing.T) {
	spec := StreamSpec{}
	info := &ProbeInfo{VideoBitrate: 1000, VideoCodec: "vp9"}
	result := adjustSpec(spec, info)
	assert.Equal(t, 2000, result.Bitrate)
}

func TestAdjustSpecKeepsOriginalResolutionWhenWidthHeightScaleZero(t *testing.T) {
	spec := StreamSpec{}
	info := &ProbeInfo{VideoBitrate: 1000, Width: 1920, Height: 1080, VideoCodec: "h264"}
	result := adjustSpec(spec, info)
	assert.Equal(t, 1000, result.Bitrate)
	assert.Equal(t, 0, result.Width)
	assert.Equal(t, 0, result.Height)
}

func TestAdjustSpecCalculatesWidthAndHeightFromScale(t *testing.T) {
	spec := StreamSpec{Scale: 0.5}
	info := &ProbeInfo{Width: 1920, Height: 1080}
	result := adjustSpec(spec, info)
	assert.Equal(t, 960, result.Width)
	assert.Equal(t, 540, result.Height)
}

func TestAdjustSpecCalculatesHeightFromWidth(t *testing.T) {
	spec := StreamSpec{Width: 960}
	info := &ProbeInfo{Width: 1920, Height: 1080}
	result := adjustSpec(spec, info)
	assert.Equal(t, 960, result.Width)
	assert.Equal(t, 540, result.Height)
}

func TestAdjustSpecCalculatesWidthFromHeight(t *testing.T) {
	spec := StreamSpec{Height: 540}
	info := &ProbeInfo{Width: 1920, Height: 1080}
	result := adjustSpec(spec, info)
	assert.Equal(t, 960, result.Width)
	assert.Equal(t, 540, result.Height)
}

func TestAdjustSpecRoundsUpOddDimensions(t *testing.T) {
	spec := StreamSpec{Width: 961, Height: 541}
	info := &ProbeInfo{Width: 1920, Height: 1080}
	result := adjustSpec(spec, info)
	assert.Equal(t, 962, result.Width)
	assert.Equal(t, 540, result.Height)
}

func TestAdjustSpecScaledBitrate(t *testing.T) {
	info := &ProbeInfo{VideoCodec: "h264", Width: 1920, Height: 1080, VideoBitrate: 4000}
	out := adjustSpec(StreamSpec{Scale: 0.5}, info)
	if out.Bitrate != 1000 {
		t.Errorf("area-based target at %dx%d: got %d, want 1000", out.Width, out.Height, out.Bitrate)
	}
}
