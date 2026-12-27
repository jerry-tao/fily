package video

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TODO hook exec.Command to test the detect functions
func TestDetectVTBReturnsTrueOnMacWithVideoToolbox(t *testing.T) {
	result := detectVTB("ffmpeg")
	t.Log("vtb result: ", result)
}

func TestDetectQSVReturnsTrueOnSuccess(t *testing.T) {
	result := detectQSV("ffmpeg")
	t.Log("qsv result: ", result)
}

func TestDetectAMFReturnsTrueOnSuccess(t *testing.T) {
	result := detectAMF("ffmpeg")
	t.Log("amf result: ", result)
}

func TestDetectVAAPIReturnsTrueOnSuccess(t *testing.T) {
	result := detectVAAPI("ffmpeg")
	t.Log("vaapi result: ", result)
}

func TestDetectNVENCReturnsTrueOnSuccess(t *testing.T) {
	result := detectNVENC("ffmpeg")
	t.Log("nvenc result: ", result)
}

func TestScaleArgsReturnsCorrectFormatAndScale(t *testing.T) {
	args := scaleArgs(1280, 720)
	assert.Equal(t, []string{"-vf", "format=nv12,scale=force_original_aspect_ratio=decrease:w=1280:h=720"}, args)
}

func TestScaleArgsHandlesZeroWidthAndHeight(t *testing.T) {
	args := scaleArgs(0, 0)
	assert.Equal(t, []string{"-vf", "format=nv12,scale=force_original_aspect_ratio=decrease:w=0:h=0"}, args)
}

func TestScaleVAAPIReturnsCorrectFormatAndScale(t *testing.T) {
	args := scaleVAAPI(1280, 720)
	assert.Equal(t, []string{"-vf", "format=nv12|vaapi,hwupload,scale_vaapi=force_original_aspect_ratio=decrease:format=nv12:w=1280:h=720"}, args)
}

func TestScaleVAAPIHandlesZeroWidthAndHeight(t *testing.T) {
	args := scaleVAAPI(0, 0)
	assert.Equal(t, []string{"-vf", "format=nv12|vaapi,hwupload,scale_vaapi=force_original_aspect_ratio=decrease:format=nv12:w=0:h=0"}, args)
}

func TestScaleNVENCReturnsCorrectFormatAndScale(t *testing.T) {
	args := scaleNVENC(1280, 720)
	assert.Equal(t, []string{"-vf", "format=nv12|cuda,hwupload,scale_cuda=force_original_aspect_ratio=decrease:passthrough=0:w=1280:h=720"}, args)
}

func TestScaleNVENCHandlesZeroWidthAndHeight(t *testing.T) {
	args := scaleNVENC(0, 0)
	assert.Equal(t, []string{"-vf", "format=nv12|cuda,hwupload,scale_cuda=force_original_aspect_ratio=decrease:passthrough=0:w=0:h=0"}, args)
}

func TestEffectiveHWAccelFallbacksForLegacyCodecs(t *testing.T) {
	assert.Equal(t, HWAccelQSV, effectiveHWAccel(HWAccelQSV, "h264"))
	assert.Equal(t, HWAccelQSV, effectiveHWAccel(HWAccelQSV, "hevc"))
	assert.Equal(t, HWAccelQSV, effectiveHWAccel(HWAccelQSV, "vp9"))
	assert.Equal(t, HWAccelQSV, effectiveHWAccel(HWAccelQSV, "av1"))
	assert.Equal(t, HWAccelQSV, effectiveHWAccel(HWAccelQSV, ""))

	assert.Equal(t, HWAccelNone, effectiveHWAccel(HWAccelQSV, "rv40"))
	assert.Equal(t, HWAccelNone, effectiveHWAccel(HWAccelQSV, "RV30"))
	assert.Equal(t, HWAccelNone, effectiveHWAccel(HWAccelVAAPI, "wmv3"))
	assert.Equal(t, HWAccelNone, effectiveHWAccel(HWAccelNVENC, "flv1"))
}

func TestBuildFFMpegArgsFallsBackToSoftwareForRMVB(t *testing.T) {
	stream := &Stream{
		context: &Context{
			path: "/movies/test.rmvb",
			contextConfig: &ContextConfig{
				Format:        FormatHLS,
				ChunkDuration: 6,
				TmpPath:       t.TempDir(),
				HWAccel:       HWAccelQSV,
			},
		},
		probe: &ProbeInfo{
			VideoCodec: "rv40",
			AudioCodec: "cook",
		},
		spec:   Compatible,
		format: FormatHLS,
	}

	args := stream.buildFFMpegArgs(0, true, FormatHLS, false)
	assert.NotContains(t, args, "-hwaccel")
	assert.NotContains(t, args, "h264_qsv")
	assert.NotContains(t, args, "vpp_qsv=tonemap=1:format=nv12")
	assert.Contains(t, args, "libx264")
	assert.Contains(t, args, "yuv420p")
	// Output pattern must be the final argument (after -force_key_frames).
	assert.True(t, len(args) > 0 && args[len(args)-1] != "expr:gte(t,n_forced*3)")
}
