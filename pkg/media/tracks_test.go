package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/util"
	"github.com/stretchr/testify/require"
)

func TestTrackDataBoundaries(t *testing.T) {
	s, _ := testService(t)
	for _, request := range []struct {
		key   string
		start int
	}{{"a0", -1}, {"s1", 1 << 30}, {"0:v", 0}, {"p0;movie", 0}, {"../film.srt", 0}, {"e0000", 0}} {
		_, _, err := s.TrackData(context.Background(), "missing", request.key, request.start)
		require.ErrorIs(t, err, ErrTrack)
	}
	out := cappedOutput{maxBytes: 3}
	_, err := out.Write([]byte("four"))
	require.ErrorIs(t, err, ErrTrackRead)
	require.Zero(t, out.buf.Len())
	// One frame repeated by the demuxer followed by a transparent frame.
	times := []byte("#tb 0: 1/1000\n0,  1234,  1234, 0, 3, 0\n0,  1434,  1434, 0, 3, 0\n0,  1450,  1450, 0, 2, 0\n")
	data, err := bitmapFrames([]byte("abcabcde"), times)
	require.NoError(t, err)
	require.JSONEq(t, `[{"at":1.234,"png":"YWJj"},{"at":1.45,"png":"ZGU="}]`, string(data))
	_, err = bitmapFrames([]byte("abcabc"), times)
	require.ErrorIs(t, err, ErrTrackRead)
}

func TestMediaPlaybackTracks(t *testing.T) {
	ffmpeg := util.FindExecutable("ffmpeg")
	if ffmpeg == "" || util.FindExecutable("ffprobe") == "" {
		t.Skip("FFmpeg tools unavailable")
	}
	root := t.TempDir()
	const captions = "1\n00:00:01,000 --> 00:00:03,000\nfirst\n\n2\n00:01:05,000 --> 00:01:10,000\nsecond\n"
	put(t, root, "Film.en.srt", captions)
	put(t, root, "Film2.srt", captions)
	put(t, root, "Unrelated.ass", "other")
	_ = os.Symlink(filepath.Join(root, "Film2.srt"), filepath.Join(root, "Film.link.srt"))
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=f=440:d=1", "-f", "lavfi", "-i", "sine=f=880:d=1",
		"-i", filepath.Join(root, "Film.en.srt"), "-map", "0:a", "-map", "1:a", "-map", "2:s", "-c:a", "ac3", "-c:s", "srt",
		"-metadata:s:a:1", "language=chi", "-metadata:s:a:1", "title=second", "-disposition:s:0", "default", filepath.Join(root, "Film.mkv"))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	s, _ := testService(t)
	id := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, id, "", "ready")
	items, err := s.Catalog("movie", "Film", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0].ID
	ctx := context.Background()
	tracks, err := s.Tracks(ctx, item)
	require.NoError(t, err)
	require.Len(t, tracks, 4)
	require.Equal(t, "a0", tracks[0].ID)
	require.Equal(t, "a1", tracks[1].ID)
	require.Equal(t, "second", tracks[1].Title)
	require.Equal(t, "chi", tracks[1].Language)
	require.True(t, tracks[2].Default)
	require.Equal(t, "s0", tracks[2].ID)
	require.Equal(t, "Film.en.srt", tracks[3].Title)
	require.True(t, tracks[3].External)
	a, typ, err := s.TrackData(ctx, item, "a0", 0)
	require.NoError(t, err)
	require.Equal(t, "audio/mpeg", typ)
	b, _, err := s.TrackData(ctx, item, "a1", 0)
	require.NoError(t, err)
	require.NotEmpty(t, a)
	require.NotEqual(t, a, b)
	for _, sub := range tracks[2:] {
		data, typ, err := s.TrackData(ctx, item, sub.ID, 60)
		require.NoError(t, err)
		require.Contains(t, typ, "text/vtt")
		require.Contains(t, string(data), "01:05.")
		require.Contains(t, string(data), "second")
	}
	require.NoError(t, os.Remove(filepath.Join(root, "Film.en.srt")))
	_, _, err = s.TrackData(ctx, item, tracks[3].ID, 0)
	require.ErrorIs(t, err, os.ErrNotExist)
}
