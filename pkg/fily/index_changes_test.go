package fily

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestIndexScheduleUpgradeOnlyOnce(t *testing.T) {
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	const key, hourly = "default_check_interval", "0 * * * *"
	legacy := settings.Setting{Group: "General", Items: []*settings.SettingItem{
		{Name: "检查间隔", Key: key, Type: settings.SettingTypeCron, Value: hourly},
	}}
	require.NoError(t, settings.Register(legacy))
	check := func(want string) {
		t.Helper()
		require.NoError(t, settings.Register(*defaultSettings["General"]))
		group, err := settings.Get("General")
		require.NoError(t, err)
		require.Equal(t, want, group.String(key))
	}
	check(cron.Midnight)
	require.NoError(t, settings.Update(&legacy))
	check(hourly)
}

// Leave the watcher detached so the scheduled walk discovers every change.
func TestScheduledBucketRefreshesLibrariesOnlyOnChange(t *testing.T) {
	root := t.TempDir()
	cron.Init(root)
	store, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	b := db.Bucket{Name: "library", Location: t.TempDir()}
	b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(&b))
	ready := make(chan struct{})
	close(ready)
	w := &bucketWorker{name: b.Name, watchReady: ready, config: synced.Config{Location: b.Location, MarkerID: &b.MarkerID}}
	s := &Service{db: store, fs: fs.NewFS(store), buckets: map[int]*bucketWorker{b.ID: w}}
	s.media, err = media.New(root, store, nil)
	require.NoError(t, err)
	s.media.SetAutoScrape(false, "")
	t.Cleanup(func() { require.NoError(t, s.media.Close()) })
	_, err = s.media.Add(media.Source{Kind: "movie", BucketID: b.ID})
	require.NoError(t, err)
	s.music = music.New(root, store)
	require.NoError(t, s.music.SetSource(b.ID, true))
	require.NoError(t, s.music.Start())
	t.Cleanup(s.music.Close)
	require.NoError(t, settings.Initialize(root))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	require.NoError(t, settings.Register(settings.Setting{Group: "Photos", Items: []*settings.SettingItem{
		{Name: "Buckets", Key: "buckets", Type: settings.SettingTypeList, Value: []int{b.ID}},
	}}))
	s.photos = photos.NewService(store)
	require.NoError(t, s.photos.Start())
	t.Cleanup(func() { cron.RemoveTask("indexPhoto") })

	var last int64
	check := func(want ...string) {
		t.Helper()
		require.Eventually(t, func() bool {
			for _, activity := range []func() (int, int){s.media.ScanActivity, s.music.ScanActivity, s.photos.ScanActivity} {
				running, pending := activity()
				if running+pending > 0 {
					return false
				}
			}
			runs, err := store.RecentTaskRuns()
			return err == nil && len(runs) >= len(want) && runs[len(want)-1].ID > last
		}, 8*time.Second, 10*time.Millisecond)
		runs, err := store.RecentTaskRuns()
		require.NoError(t, err)
		var got []string
		for _, r := range runs {
			if r.ID > last {
				got = append(got, r.Name)
			}
		}
		require.ElementsMatch(t, want, got)
		last = runs[0].ID
	}
	scan := func(want ...string) {
		t.Helper()
		s.queueScheduledBuckets(true)
		s.workers.Wait()
		check(append(want, indexJobName)...)
	}
	check("indexMusic", "indexMedia", "indexPhoto")
	scan()
	require.NoError(t, os.WriteFile(filepath.Join(b.Location, "movie.mp4"), []byte("video"), 0600))
	lyrics := filepath.Join(b.Location, "song.lrc")
	require.NoError(t, os.WriteFile(lyrics, []byte("verse"), 0600))
	scan("indexMusic", "indexMedia", "indexPhoto")
	scan()
	require.NoError(t, os.Remove(lyrics))
	scan("indexMusic")
	require.NoError(t, os.WriteFile(filepath.Join(b.Location, "notes.txt"), []byte("text"), 0600))
	scan()
	scan()
	marker := filepath.Join(b.Location, fs.BucketMarkerName)
	away := filepath.Join(t.TempDir(), "marker")
	require.NoError(t, os.Rename(marker, away))
	scan("indexMusic", "indexMedia")
	scan()
	require.NoError(t, os.Rename(away, marker))
	scan("indexMusic", "indexMedia", "indexPhoto")
	scan()
}
