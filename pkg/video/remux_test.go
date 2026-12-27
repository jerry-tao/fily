package video

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildVODRemuxPlaylist(t *testing.T) {
	pl := string(buildVODRemuxPlaylist(10.5))
	require.Contains(t, pl, "#EXT-X-PLAYLIST-TYPE:VOD")
	require.Contains(t, pl, "#EXT-X-MAP:URI=\"init.mp4\"")
	require.Contains(t, pl, "#EXTINF:4.000,\nseg_00000.m4s\n")
	require.Contains(t, pl, "#EXTINF:4.000,\nseg_00001.m4s\n")
	require.Contains(t, pl, "#EXTINF:2.500,\nseg_00002.m4s\n")
	require.True(t, strings.HasSuffix(pl, "#EXT-X-ENDLIST\n"))
}

func TestRemuxManagerImmediateVODPlaylistAndSegments(t *testing.T) {
	vs, err := NewService(ContextConfig{
		Format:            FormatHLS,
		SupportVideoCodec: []string{"h264"},
		SupportAudioCodec: []string{"aac"},
		TmpPath:           t.TempDir(),
	})
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}

	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "sample.mkv")
	cmd := exec.Command(
		vs.FFmpegPath(),
		"-y",
		"-f", "lavfi", "-i", "testsrc=duration=10:size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=10",
		"-c:v", "libx264", "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a", "aac",
		src,
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generate sample mkv: %s", string(out))

	rm := NewRemuxManager(vs, filepath.Join(tmpDir, "remux"))
	defer rm.Close()

	ctx := context.Background()
	plBytes, err := rm.Playlist(ctx, src)
	require.NoError(t, err)
	pl := string(plBytes)
	require.Contains(t, pl, "#EXT-X-PLAYLIST-TYPE:VOD")
	require.Contains(t, pl, "#EXT-X-ENDLIST")
	require.Contains(t, pl, "seg_00000.m4s")
	require.Contains(t, pl, "seg_00002.m4s")

	initFile, ct, err := rm.Segment(ctx, src, "init.mp4")
	require.NoError(t, err)
	require.Equal(t, "video/mp4", ct)
	st, err := initFile.Stat()
	require.NoError(t, err)
	require.Greater(t, st.Size(), int64(0))
	_ = initFile.Close()

	seg0, ct, err := rm.Segment(ctx, src, "seg_00000.m4s")
	require.NoError(t, err)
	require.Equal(t, "video/iso.segment", ct)
	st, err = seg0.Stat()
	require.NoError(t, err)
	require.Greater(t, st.Size(), int64(0))
	_ = seg0.Close()

	// Verify seek restart works when requesting a later segment directly.
	_ = os.Remove(filepath.Join(tmpDir, "nonexistent"))
	seg2, ct, err := rm.Segment(ctx, src, "seg_00002.m4s")
	require.NoError(t, err)
	require.Equal(t, "video/iso.segment", ct)
	st, err = seg2.Stat()
	require.NoError(t, err)
	require.Greater(t, st.Size(), int64(0))
	_ = seg2.Close()
}

func TestRemuxAlternateAudioRenditions(t *testing.T) {
	vs, err := NewService(ContextConfig{
		Format:  FormatHLS,
		TmpPath: t.TempDir(),
	})
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "sample.mkv")
	// Non-musical synthetic audio signal; PCM 5.1 must produce native EAC3 + AAC LC stereo.
	cmd := exec.Command(vs.FFmpegPath(), "-y",
		"-f", "lavfi", "-i", "testsrc2=duration=10:size=320x240:rate=25",
		"-f", "lavfi", "-i", "aevalsrc=0.1*sin(2*PI*440*t)|0.1*sin(2*PI*440*t)|0.1*sin(2*PI*440*t)|0|0.1*sin(2*PI*440*t)|0.1*sin(2*PI*440*t):s=48000:d=10:c=5.1",
		"-c:v", "libx264", "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a", "pcm_s16le", src)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generate sample: %s", out)

	rm := NewRemuxManager(vs, filepath.Join(tmpDir, "remux"))
	defer rm.Close()
	ctx := context.Background()
	for _, tc := range []struct {
		rendition, prefix, initType, stream, codec string
		channels                                   int
	}{
		{"", "", "video/mp4", "video", "h264", 0},
		{"native", "native_", "audio/mp4", "audio", "eac3", 6},
		{"aac", "aac_", "audio/mp4", "audio", "aac", 2},
	} {
		playlist, err := rm.RenditionPlaylist(ctx, src, 0, tc.rendition)
		require.NoError(t, err)
		require.Contains(t, string(playlist), tc.prefix+"init.mp4")
		require.Contains(t, string(playlist), tc.prefix+"seg_00002.m4s")
		f, contentType, err := rm.SegmentWithAudio(ctx, src, tc.prefix+"init.mp4", 0)
		require.NoError(t, err)
		require.Equal(t, tc.initType, contentType)
		f.Close()
		probe := exec.Command(vs.config.FFProbePath, "-v", "error", "-show_entries", "stream=codec_name,codec_type,channels", "-of", "compact", f.Name())
		data, err := probe.CombinedOutput()
		require.NoError(t, err, "%s", data)
		require.Contains(t, string(data), "codec_name="+tc.codec)
		require.Contains(t, string(data), "codec_type="+tc.stream)
		if tc.channels > 0 {
			require.Contains(t, string(data), fmt.Sprintf("channels=%d", tc.channels))
			require.NotContains(t, string(data), "codec_type=video")
		} else {
			require.NotContains(t, string(data), "codec_type=audio")
		}
		for _, part := range []string{"seg_00000.m4s", "seg_00002.m4s"} {
			seg, _, err := rm.SegmentWithAudio(ctx, src, tc.prefix+part, 0)
			require.NoError(t, err)
			st, err := seg.Stat()
			require.NoError(t, err)
			require.Positive(t, st.Size())
			seg.Close()
		}
	}
	// Exercise the same shared restart used on a distant seek. Use the original init
	// files (as an HLS client would), not the restart-specific init files.
	sess, err := rm.getOrStart(src, 0)
	require.NoError(t, err)
	require.NoError(t, sess.startAt(1))
	<-sess.currentDone()
	require.NoError(t, sess.failed())
	firstPTS := func(prefix string) float64 {
		init, err := os.ReadFile(filepath.Join(sess.dir, prefix+"init.mp4"))
		require.NoError(t, err)
		seg, err := os.ReadFile(filepath.Join(sess.dir, prefix+"seg_00001.m4s"))
		require.NoError(t, err)
		combined := filepath.Join(tmpDir, prefix+"seek.mp4")
		require.NoError(t, os.WriteFile(combined, append(init, seg...), 0600))
		out, err := exec.Command(vs.config.FFProbePath, "-v", "error",
			"-read_intervals", "%+#1", "-show_entries", "packet=pts_time",
			"-of", "csv=p=0", combined).CombinedOutput()
		require.NoError(t, err, "%s", out)
		pts, err := strconv.ParseFloat(strings.TrimSpace(strings.Split(string(out), ",")[0]), 64)
		require.NoError(t, err, "%s", out)
		return pts
	}
	videoPTS, nativePTS, aacPTS := firstPTS(""), firstPTS("native_"), firstPTS("aac_")
	require.InDelta(t, videoPTS, nativePTS, 0.2)
	require.InDelta(t, videoPTS, aacPTS, 0.2)
	_, err = rm.PlaylistWithAudio(ctx, src, 1)
	require.ErrorIs(t, err, ErrRemuxAudioTrack)
}

func TestRemuxAudioPlan(t *testing.T) {
	for _, tc := range []struct {
		codec     string
		channels  int
		output    string
		alternate bool
	}{
		{"aac", 2, "aac", false},
		{"aac", 6, "aac", true},
		{"eac3", 6, "eac3", true},
		{"ac3", 2, "ac3", true},
		{"alac", 2, "alac", true},
		{"truehd", 8, "eac3", true},
		{"dts", 2, "aac", false},
		{"", 0, "", false},
	} {
		info := &ProbeInfo{VideoCodec: "hevc", AudioCodec: tc.codec, AudioChannels: tc.channels}
		plan := RemuxAudioPlanFor(info, 0)
		require.Equal(t, tc.output, plan.Codec)
		require.Equal(t, tc.alternate, plan.Alternate)
	}
}
