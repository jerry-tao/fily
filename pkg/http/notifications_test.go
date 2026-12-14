package http

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestNotificationsLoadDetailsOnDemand(t *testing.T) {
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	api := NewAPIService(NewAPIImpl(store))
	api.RegisterNotifications(store)
	read := func(suffix string, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/system/notifications"+suffix, nil))
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	issue := db.NotificationDetail{BucketID: 3, Bucket: "Music", Path: "/A/B.cue", Reason: "找不到音频"}
	store.Notify("音乐索引有错误", "1 条提示", issue)
	list := read("", 200)
	require.NotContains(t, string(list), issue.Path)
	require.NotContains(t, string(list), issue.Reason)
	var items []db.Notification
	require.NoError(t, json.Unmarshal(list, &items))
	require.Len(t, items, 1)
	require.Equal(t, 1, items[0].DetailCount)
	var details []db.NotificationDetail
	require.NoError(t, json.Unmarshal(read(fmt.Sprintf("/%d", items[0].ID), 200), &details))
	require.Equal(t, []db.NotificationDetail{issue}, details)
	read("/0", 400)
	read("/99999", 404)
	for range 20 {
		store.Notify("存储桶索引完成", "")
	}
	var preview, all []db.Notification
	require.NoError(t, json.Unmarshal(read("", 200), &preview))
	require.Len(t, preview, 20)
	body := read("?all=1", 200)
	require.NotContains(t, string(body), issue.Path)
	require.NoError(t, json.Unmarshal(body, &all))
	require.Len(t, all, 21)
	require.Equal(t, preview, all[:20])
	require.Equal(t, items[0], all[20])
	read(fmt.Sprintf("/%d", all[20].ID), 200)
}

func TestTaskHistory(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	api := NewAPIService(NewAPIImpl(store))
	api.RegisterBackgroundTasks(store, func() []BackgroundTask { return nil })
	read := func() []db.TaskRun {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/system/tasks/history", nil))
		require.Equal(t, 200, w.Code)
		var runs []db.TaskRun
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &runs))
		require.NotNil(t, runs)
		return runs
	}
	require.Empty(t, read())
	run := db.NewTaskRun("indexMedia")
	run.Status, run.Summary = db.TaskFailed, "来源离线"
	store.FinishTask(run, "")
	runs := read()
	require.Len(t, runs, 1)
	require.Equal(t, run.Name, runs[0].Name)
	require.Equal(t, run.Summary, runs[0].Summary)
	require.Equal(t, db.TaskFailed, runs[0].Status)
	require.Equal(t, run.StartedAt, runs[0].StartedAt)
	require.GreaterOrEqual(t, runs[0].FinishedAt, runs[0].StartedAt)
}
