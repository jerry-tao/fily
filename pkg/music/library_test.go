package music

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func setupMusic(t *testing.T) (*Service, *db.Bucket, func(string, []byte) int) {
	t.Helper()
	data := t.TempDir()
	database, err := db.Initialize(data)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	b := &db.Bucket{Name: "Library", Location: t.TempDir()}
	require.NoError(t, database.RegisterBucket(b, func(id string) error { _, err := fs.BindBucketMarker(b.Location, id); return err }))
	s := New(data, database)
	add := func(name string, contents []byte) int {
		t.Helper()
		p := filepath.Join(b.Location, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0700))
		require.NoError(t, os.WriteFile(p, contents, 0600))
		st, err := os.Stat(p)
		require.NoError(t, err)
		row := db.File{BucketID: b.ID, Name: filepath.Base(name), Path: "/" + name, Size: st.Size(), ModTime: st.ModTime(), Directory: "/", Ext: filepath.Ext(name)}
		require.NoError(t, database.CreateFile(&row))
		return row.ID
	}
	return s, b, add
}
func needsTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("音频验证需要 " + tool)
		}
	}
}
func checksumPCM(t *testing.T, path string) [32]byte {
	t.Helper()
	pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a:0", "-f", "s32le", "pipe:1").Output()
	require.NoError(t, err)
	require.NotEmpty(t, pcm)
	return sha256.Sum256(pcm)
}
func TestAPEAlbum(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, b, add := setupMusic(t)
	ape := silentAPE()
	file := add("Jazz/Album.ape", ape)
	add("Jazz/Album.cue", []byte("TITLE \"Session\"\nFILE \"Album.ape\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\n INDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\n INDEX 01 00:00:06"))
	add("Jazz/Album.lrc", []byte("[00:00.10]two"))
	for _, dir := range []string{"/", "/Jazz"} {
		require.NoError(t, s.Source(db.MusicSource{BucketID: b.ID, Path: dir}, true))
	}
	for range 2 {
		lib, err := s.Library(ctx)
		require.NoError(t, err)
		require.Empty(t, lib.Warnings)
		require.Len(t, lib.Tracks, 2)
		require.Equal(t, "Session", lib.Tracks[0].Album)
		require.InDelta(t, 0.08, lib.Tracks[1].Start, 0.00001)
	}
	p, err := s.Playback(ctx, file, fmt.Sprintf("%d.2", file))
	require.NoError(t, err)
	require.Equal(t, "Two", p.Track.Title)
	require.Contains(t, p.Lyrics, "two")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.Prepare(ctx, file, p.Version, "flac"); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	f, err := s.file(file)
	require.NoError(t, err)
	cache := s.cache.name(f, "flac")
	actual, err := probe(ctx, cache)
	require.NoError(t, err)
	require.Equal(t, 96000, actual.Rate)
	require.Equal(t, 24, actual.Bits)
	require.Equal(t, 2, actual.Channels)
	require.Equal(t, checksumPCM(t, f.path), checksumPCM(t, cache))
	files, err := os.ReadDir(s.cache.dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	for _, mode := range []string{"flac", "original"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Range", "bytes=17-31")
		w := httptest.NewRecorder()
		require.NoError(t, s.ServeAudio(w, r, file, p.Version, mode))
		require.Equal(t, 206, w.Code)
		require.Equal(t, 15, w.Body.Len())
		require.Contains(t, w.Header().Get("Content-Range"), "bytes 17-31/")
	}
	marker := filepath.Join(b.Location, fs.BucketMarkerName)
	require.NoError(t, os.Rename(marker, marker+".offline"))
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, lib.Tracks, 2)
	require.True(t, lib.Tracks[1].Offline)
	require.Error(t, s.ServeAudio(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), file, p.Version, "flac"))
	require.NoError(t, os.Rename(marker+".offline", marker))
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(f.path, later, later))
	_, err = s.Prepare(ctx, file, p.Version, "flac")
	require.Error(t, err)
}
func TestPlaybackOptionsAndContainerCopy(t *testing.T) {
	needsTools(t)
	s, _, add := setupMusic(t)
	ctx := context.Background()
	for _, test := range []struct {
		name, codec, enc, mux, mode string
		rate, bits                  int
	}{
		{"cd.wav", "pcm_s16le", "pcm_s16le", "wav", "flac", 44100, 16}, {"voice.mka", "aac", "aac", "matroska", "copy", 48000, 0},
		{"stereo.wav", "pcm_s24le", "pcm_s24le", "wav", "flac", 96000, 24},
		{"float.wav", "pcm_f32le", "pcm_f32le", "wav", "aac", 192000, 32},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), test.name)
			signal := fmt.Sprintf("sine=frequency=444:sample_rate=%d:duration=0.3", test.rate)
			if test.enc == "pcm_s24le" {
				signal = "aevalsrc=0.2*sin(440*2*PI*t)|0.2*sin(660*2*PI*t):s=96000:d=0.16"
			}
			args := []string{"-v", "error", "-f", "lavfi", "-i", signal, "-c:a", test.enc, "-f", test.mux, src}
			require.NoError(t, exec.Command("ffmpeg", args...).Run())
			data, err := os.ReadFile(src)
			require.NoError(t, err)
			id := add(test.name, data)
			p, err := s.Playback(ctx, id, "")
			require.NoError(t, err)
			require.Equal(t, test.codec, p.Audio.Codec)
			if test.enc == "pcm_f32le" {
				require.False(t, slices.ContainsFunc(p.Options, func(o Option) bool { return o.Mode == "flac" }))
			}
			out, err := s.Prepare(ctx, id, p.Version, test.mode)
			require.NoError(t, err)
			f, err := s.file(id)
			require.NoError(t, err)
			cached := s.cache.name(f, test.mode)
			switch test.mode {
			case "flac":
				require.Equal(t, test.rate, out.Rate)
				require.Equal(t, test.bits, out.Bits)
				require.Equal(t, checksumPCM(t, src), checksumPCM(t, cached))
			case "copy":
				for _, path := range []string{src, cached} {
					packets, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-c:a", "copy", "-f", "adts", "pipe:1").Output()
					require.NoError(t, err)
					if path == src {
						data = packets
					} else {
						require.Equal(t, sha256.Sum256(data), sha256.Sum256(packets))
					}
				}
			case "aac":
				require.Equal(t, "aac", out.Codec)
				require.Equal(t, 96000, out.Rate)
			}
		})
	}
}
func TestCueRejectsInvalidBoundariesAndReferences(t *testing.T) {
	header := "FILE \"Album.ape\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n"
	for _, input := range []string{header + "TRACK 02 AUDIO\nINDEX 01 00:00:00", header + "FILE \"other.ape\" WAVE", strings.Replace(header, "Album.ape", "../other.ape", 1), strings.Replace(header, ":00\n", ":75\n", 1)} {
		_, err := parseCue(input)
		require.Error(t, err)
	}
}
