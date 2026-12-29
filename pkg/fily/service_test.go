package fily

import (
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/http"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewService(t *testing.T) {
	root := t.TempDir()
	bucketsRoot := t.TempDir()
	realPath := filepath.Join(bucketsRoot, "tb")
	realPath2 := filepath.Join(bucketsRoot, "tb1")
	realBackupPath := filepath.Join(bucketsRoot, "btb")
	target := filepath.Join(bucketsRoot, "new-target")
	for _, dir := range []string{realPath, realPath2, realBackupPath} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })
	err = database.CreateBucket(&db.Bucket{
		Name:        "test",
		Description: "",
		Location:    realPath,
		Backups: []*db.Backup{
			{
				Location:   realBackupPath,
				Encrypted:  false,
				Compressed: false,
				Version:    0,
			},
		},
	})
	require.NoError(t, err)
	s, err := NewService(root, "127.0.0.1:0", nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, s.Stop())
		assert.NoError(t, settings.DeInit())
	})
	require.NoDirExists(t, filepath.Join(root, "binary"))
	for _, job := range []string{"indexBucket", "indexMusic", "indexPhoto", "indexMedia"} {
		next := cron.NextRun(job)
		require.NotNil(t, next, job)
		require.Equal(t, "00:00", next.Format("15:04"), job)
	}
	advanced, err := settings.Get("Advanced")
	require.NoError(t, err)
	require.False(t, advanced.Bool("pprof_enable"))
	require.Equal(t, "127.0.0.1:6060", advanced.String("pprof_addr"))
	for path, want := range map[string]int{"/api/auth/status": 200, "/": 404, "/settings/": 404} {
		resp, err := stdhttp.Get("http://" + s.Address() + path)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, want, resp.StatusCode, path)
	}
	api := http.NewAPIImpl(s.db)
	setAudit := func(enabled bool) {
		t.Helper()
		require.NoError(t, api.UpdateSetting(&settings.Setting{Group: "General",
			Items: []*settings.SettingItem{{Key: "audit_log", Value: enabled}}}))
		require.Equal(t, enabled, audit.Enabled())
	}
	auditPath := filepath.Join(root, "logs", "audit.log")
	require.NoFileExists(t, auditPath)
	setAudit(true)
	bucket := &db.Bucket{
		Name:     "test100",
		Location: realPath2,
	}
	require.NoError(t, api.CreateBucket(bucket))
	sourceFile := filepath.Join(bucket.Location, "sample.txt")
	require.NoError(t, os.WriteFile(sourceFile, []byte("backup after reload"), 0o600))
	bucket.Backups = db.Backups{{Location: target}}
	require.NoError(t, api.UpdateBucket(bucket))
	checkMirror := func(want string) {
		t.Helper()
		require.Eventually(t, func() bool {
			s.bucketMu.Lock()
			defer s.bucketMu.Unlock()
			w := s.buckets[bucket.ID]
			return w != nil && w.config.Location == bucket.Location && !w.running
		}, 5*time.Second, 10*time.Millisecond)
		data, err := os.ReadFile(filepath.Join(target, "sample.txt"))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	checkMirror("backup after reload")
	require.FileExists(t, auditPath)
	setAudit(false)
	oldRoot := bucket.Location
	bucket.Location = t.TempDir()
	require.NoError(t, os.Rename(filepath.Join(oldRoot, fs.BucketMarkerName), filepath.Join(bucket.Location, fs.BucketMarkerName)))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "sample.txt"), []byte("moved source"), 0o600))
	require.NoError(t, api.UpdateBucket(bucket))
	checkMirror("moved source")
	bucket.Location = filepath.Join(bucketsRoot, "offline", "source")
	require.NoError(t, api.UpdateBucket(bucket))
	checkMirror("moved source")
	require.NoDirExists(t, bucket.Location)
	eventbus.Emit("settings.update")
}

func TestDuplicateSchedule(t *testing.T) {
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	require.NoError(t, settings.Register(*defaultSettings["Duplicates"]))
	cron.Init(t.TempDir())
	t.Cleanup(func() { cron.RemoveTask(duplicateJobName) })
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	s := &Service{db: store, buckets: make(map[int]*bucketWorker)}
	require.NoError(t, s.setDuplicateSchedule())
	require.Equal(t, "0 2 * * *", s.duplicateSpec)
	require.NotNil(t, cron.NextRun(duplicateJobName))
	require.NoError(t, s.detectDuplicates())
	items, err := store.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Empty(t, items[0].DuplicateState)
	require.Contains(t, items[0].Content, "没有发现重复文件")

	api := http.NewAPIService(http.NewAPIImpl(store))
	update := func(enabled bool) {
		t.Helper()
		w := httptest.NewRecorder()
		body := fmt.Sprintf(`{"task":"detectDuplicates","schedule":"15 3 * * *","enabled":%t}`, enabled)
		api.ServeHTTP(w, httptest.NewRequest("PUT", "/system/schedules", strings.NewReader(body)))
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NoError(t, s.setDuplicateSchedule())
	}
	update(false)
	require.Nil(t, cron.NextRun(duplicateJobName))
	require.Error(t, s.detectDuplicates())
	runs, err := store.RecentTaskRuns()
	require.NoError(t, err)
	require.Len(t, runs, 1, "rejected requests must not count as executions")
	require.Equal(t, duplicateJobName, runs[0].Name)
	require.Equal(t, db.TaskSuccess, runs[0].Status)
	update(true)
	require.NotNil(t, cron.NextRun(duplicateJobName))
	require.Equal(t, "15 3 * * *", s.duplicateSpec)
}

func TestHashPolicyUpgradeAndSettings(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, settings.Initialize(root))
	t.Cleanup(func() { require.NoError(t, settings.DeInit()) })
	// Upgrade a stored General group that predates the switch.
	legacy := settings.Setting{Group: "General", Items: []*settings.SettingItem{{Name: "检查间隔", Key: "default_check_interval", Type: settings.SettingTypeCron, Value: "*/5 * * * *"}}}
	require.NoError(t, settings.Register(legacy))
	require.NoError(t, settings.Register(*defaultSettings["General"]))
	require.NoError(t, settings.Register(*defaultSettings["Duplicates"]))
	api := http.NewAPIService(http.NewAPIImpl(nil))
	get := func() map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/system/schedules", nil))
		require.Equal(t, 200, w.Code)
		var data map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &data))
		return data
	}
	update := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("PUT", "/system/schedules", strings.NewReader(body)))
		require.Equal(t, 200, w.Code, w.Body.String())
	}
	values := get()
	require.Equal(t, false, values["hashAllFiles"])
	require.Equal(t, false, values["auditLog"])
	require.Equal(t, true, values["duplicatesEnabled"])
	require.Equal(t, "*/5 * * * *", values["indexBucket"])
	update(`{"task":"indexBucket","schedule":"*/5 * * * *","hashAllFiles":true,"auditLog":true}`)
	require.NoError(t, settings.DeInit())
	require.NoError(t, settings.Initialize(root))
	require.NoError(t, settings.Register(*defaultSettings["General"]))
	update(`{"task":"indexBucket","schedule":"0 * * * *"}`)
	require.Equal(t, true, get()["hashAllFiles"])
	require.Equal(t, true, get()["auditLog"])
	update(`{"task":"indexBucket","schedule":"0 * * * *","hashAllFiles":false,"auditLog":false}`)
	require.Equal(t, false, get()["hashAllFiles"])
	require.Equal(t, false, get()["auditLog"])
	require.Equal(t, true, get()["duplicatesEnabled"])
}
