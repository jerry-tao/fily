package music

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCacheKeepsSharedJobAfterListenerLeaves(t *testing.T) {
	s, _, add := setupMusic(t)
	f, err := s.file(add("test.ape", []byte("fixture")))
	require.NoError(t, err)
	started := make(chan struct{})
	finish := make(chan struct{})
	var calls atomic.Int32
	build := func(ctx context.Context, p string) error {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-finish:
			return os.WriteFile(p, []byte("1234"), 0600)
		}
	}
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	one, two := make(chan error, 1), make(chan error, 1)
	go func() { one <- s.cache.generate(first, f, "flac", build) }()
	<-started
	go func() { two <- s.cache.generate(context.Background(), f, "flac", build) }()
	require.Eventually(t, func() bool {
		s.cache.mu.Lock()
		defer s.cache.mu.Unlock()
		job := s.cache.jobs[s.cache.name(f, "flac")]
		return job != nil && job.waiters == 2
	}, time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-one, context.Canceled)
	close(finish)
	require.NoError(t, <-two)
	require.EqualValues(t, 1, calls.Load())

	// An interrupted encoder only leaves complete, previously published files.
	fail := func(ctx context.Context, p string) error {
		if err := os.WriteFile(p, []byte("half"), 0600); err != nil {
			return err
		}
		return errors.New("interrupted")
	}
	require.Error(t, s.cache.generate(context.Background(), f, "aac", fail))
	entries, err := os.ReadDir(s.cache.dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	s.cache.budget = 5
	original := s.cache.name(f, "flac")
	s.cache.readers[original] = 1
	require.NoError(t, s.cache.generate(context.Background(), f, "aac", build))
	require.FileExists(t, original)
	delete(s.cache.readers, original)
	s.cache.trimLocked(s.cache.name(f, "aac"))
	require.NoFileExists(t, original)
}
func TestGroupingReleaseAndDisc(t *testing.T) {
	s, _, add := setupMusic(t)
	var tracks []Track
	for _, sample := range []struct{ path, performer, disc string }{
		{"Album/CD1/A.flac", "A", "1/2"}, {"Album/CD2/B.flac", "B", ""}, {"Reissue/A.flac", "A", "1"},
	} {
		f, err := s.file(add(sample.path, []byte("fixture")))
		require.NoError(t, err)
		meta := metadata{Tags: map[string]string{"album": "Session", "album_artist": "Various", "artist": sample.performer, "track": "1/8", "disc": sample.disc}, Picture: -1}
		tracks = append(tracks, makeRecord(f, meta, cueSheet{}, musicNFO{}, "", "").Tracks[0])
	}
	require.Equal(t, tracks[0].Group, tracks[1].Group)
	require.NotEqual(t, tracks[0].Group, tracks[2].Group)
	require.Equal(t, 2, tracks[1].Disc)
	require.Equal(t, "B", tracks[1].Artist)
	p := filepath.Join(t.TempDir(), "lyrics.lrc")
	require.NoError(t, os.WriteFile(p, []byte{0xff, 0xfe, 'A', 0}, 0600))
	lyrics, err := readText(p)
	require.NoError(t, err)
	require.Equal(t, "A", lyrics)
}
