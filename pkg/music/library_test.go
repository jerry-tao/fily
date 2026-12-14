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

	"github.com/jerry-tao/fily/pkg/cron"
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
		row := db.File{BucketID: b.ID, Name: filepath.Base(name), Path: "/" + name, Size: st.Size(), ModTime: st.ModTime(), Directory: filepath.ToSlash(filepath.Dir("/" + name)), Ext: filepath.Ext(name)}
		require.NoError(t, database.CreateFile(&row))
		return row.ID
	}
	return s, b, add
}

func startIndexer(t *testing.T, s *Service) {
	t.Helper()
	cron.Init(t.TempDir())
	require.NoError(t, s.Start())
	t.Cleanup(s.Close)
	require.NotNil(t, cron.NextRun(ScanTask))
}

func waitIndexed(t *testing.T, s *Service) {
	t.Helper()
	require.Eventually(t, func() bool {
		running, pending := s.ScanActivity()
		return running+pending == 0
	}, 10*time.Second, 10*time.Millisecond)
}

func TestLibraryDoesNotWaitForProbes(t *testing.T) {
	s, b, add := setupMusic(t)
	add("pending.ape", nil)
	// Block all probe slots until the source is removed.
	for range cap(s.probes) {
		s.probes <- struct{}{}
	}
	startIndexer(t, s)
	require.NoError(t, s.SetSource(b.ID, true))
	require.Eventually(t, func() bool {
		running, _ := s.ScanActivity()
		return running == 1
	}, time.Second, 5*time.Millisecond)
	for range 5 {
		require.NoError(t, s.QueueScan())
	}
	running, pending := s.ScanActivity()
	require.Equal(t, 1, running)
	require.Equal(t, 1, pending)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.True(t, lib.Scanning)
	require.Len(t, lib.Sources, 1)
	require.Empty(t, lib.Tracks)
	require.NoError(t, s.SetSource(b.ID, false))
	waitIndexed(t, s)
	s.BucketChanged(b.ID, nil, nil)
	lib, err = s.Library(ctx)
	require.NoError(t, err)
	require.False(t, lib.Scanning)
	require.Empty(t, lib.Sources)
	require.FileExists(t, filepath.Join(b.Location, "pending.ape"))
}

func TestMusicSourceScopeAndIncrementalScan(t *testing.T) {
	needsTools(t)
	s, b, add := setupMusic(t)
	ctx := context.Background()
	ape := silentAPE()
	file := add("Jazz/Album.ape", ape)
	add("Other.ape", ape)
	// File-browser playback alone cannot publish a potentially unsplit album.
	_, err := s.Playback(ctx, file, "")
	require.NoError(t, err)
	src := db.MusicSource{BucketID: b.ID, Path: "/Jazz"}
	require.NoError(t, s.Source(src, true))
	require.NoError(t, s.SetSource(b.ID, true))
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.Equal(t, []db.MusicSource{src}, lib.Sources)
	require.Empty(t, lib.Tracks)
	startIndexer(t, s)
	waitIndexed(t, s)
	lib, err = s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, lib.Tracks, 1)
	require.Equal(t, "/Jazz/Album.ape", lib.Tracks[0].Path)
	add("Jazz/Album.cue", []byte("FILE \"Album.ape\" WAVE\nTRACK 01 AUDIO\nTITLE \"New title\"\nINDEX 01 00:00:00"))
	s.BucketChanged(b.ID, []string{"/Jazz/Album.cue"}, fs.PathChanges{"Jazz/Album.cue": false})
	waitIndexed(t, s)
	lib, err = s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, lib.Tracks, 1)
	require.Equal(t, "New title", lib.Tracks[0].Title)
	require.NoError(t, s.SetSource(b.ID, false))
	lib, err = s.Library(ctx)
	require.NoError(t, err)
	require.Empty(t, lib.Tracks)
	require.Empty(t, lib.Sources)
}
func TestMusicNotificationIncludesPathsAndReasons(t *testing.T) {
	needsTools(t)
	s, b, add := setupMusic(t)
	add("测试/整轨.cue", []byte("FILE \"缺少.ape\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00"))
	add("测试/broken.mp3", []byte("not audio"))
	require.NoError(t, s.SetSource(b.ID, true))
	startIndexer(t, s)
	waitIndexed(t, s)
	var items []db.Notification
	require.Eventually(t, func() bool {
		var err error
		items, err = s.database.RecentNotifications()
		return err == nil && len(items) == 1
	}, time.Second, 10*time.Millisecond)
	require.Equal(t, "音乐索引有错误", items[0].Title)
	require.Equal(t, 2, items[0].DetailCount)
	runs, err := s.database.RecentTaskRuns()
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, ScanTask, runs[0].Name)
	require.Equal(t, db.TaskWarning, runs[0].Status)
	require.Equal(t, items[0].Content, runs[0].Summary)
	issues, err := s.database.NotificationDetails(items[0].ID)
	require.NoError(t, err)
	require.Len(t, issues, 2)
	require.Equal(t, b.ID, issues[0].BucketID)
	require.Equal(t, "/测试/整轨.cue", issues[0].Path)
	require.Contains(t, issues[0].Reason, "缺少.ape")
	require.Equal(t, "/测试/broken.mp3", issues[1].Path)
	require.NotContains(t, issues[1].Reason, "exit status")
	require.NotContains(t, issues[1].Reason, b.Location)
	lib, err := s.Library(context.Background())
	require.NoError(t, err)
	require.Len(t, lib.Warnings, 2)
	require.Contains(t, lib.Warnings[0], issues[0].Reason)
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
	startIndexer(t, s)
	for range 2 {
		require.NoError(t, s.QueueScan())
		waitIndexed(t, s)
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
	s.BucketChanged(b.ID, nil, nil)
	waitIndexed(t, s)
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
	_, err := parseCue(strings.Replace(header, ":00\n", ":75\n", 1))
	require.ErrorContains(t, err, "第 3 行")
	require.ErrorContains(t, err, "00:00:75")
	for _, input := range []string{header + "TRACK 02 AUDIO\nINDEX 01 00:00:00", header + "FILE \"other.ape\" WAVE", strings.Replace(header, "Album.ape", "../other.ape", 1), strings.Replace(header, ":00\n", ":75\n", 1)} {
		_, err := parseCue(input)
		require.Error(t, err)
	}
}
