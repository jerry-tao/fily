package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
