package db

import (
	"database/sql"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNotificationDetailsBelongToOneRun(t *testing.T) {
	root := t.TempDir()
	store, err := Initialize(root)
	require.NoError(t, err)
	const summary = "检查了 2590 个音频文件，70 条提示。"
	details := make([]NotificationDetail, 70)
	for i := range details {
		details[i] = NotificationDetail{BucketID: 2, Bucket: "Music", Path: "/专辑/" + strconv.Itoa(i) + ".cue", Reason: "缺少音频"}
	}
	store.Notify("音乐索引有错误", summary, details...)
	details[0].Reason = "CUE 时间无效"
	store.Notify("音乐索引有错误", summary, details...)
	require.NoError(t, store.Close())
	store, err = Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	items, err := store.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.NotNil(t, items[0].CreatedAt)
	require.Equal(t, 70, items[1].DetailCount)
	latest, err := store.NotificationDetails(items[0].ID)
	require.NoError(t, err)
	require.Equal(t, details, latest)
	first, err := store.NotificationDetails(items[1].ID)
	require.NoError(t, err)
	require.Equal(t, "缺少音频", first[0].Reason)
	for range 198 {
		store.Notify("任务完成", "")
	}
	first, err = store.NotificationDetails(items[1].ID)
	require.NoError(t, err)
	require.Equal(t, "缺少音频", first[0].Reason)
	store.Notify("任务完成", "")
	_, err = store.NotificationDetails(items[1].ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, err = store.NotificationDetails(items[0].ID)
	require.NoError(t, err)
}

func TestRecentNotificationsSurviveRestart(t *testing.T) {
	root := t.TempDir()
	store, err := Initialize(root)
	require.NoError(t, err)
	items, err := store.RecentNotifications()
	require.NoError(t, err)
	require.NotNil(t, items)
	require.Empty(t, items)

	for i := 1; i <= 25; i++ {
		store.Notify("任务完成", strconv.Itoa(i))
	}
	require.NoError(t, store.Close())
	store, err = Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	items, err = store.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, items, 20)
	for i, item := range items {
		require.Equal(t, "任务完成", item.Title)
		require.Equal(t, strconv.Itoa(25-i), item.Content)
	}
	all, err := store.AllNotifications()
	require.NoError(t, err)
	require.Len(t, all, 25)
	require.Equal(t, items, all[:20])
	require.Equal(t, "1", all[24].Content)
}

func TestUpgradeRetainsNotificationsAndTaskRunsIndependently(t *testing.T) {
	root := t.TempDir()
	store, err := Initialize(root)
	require.NoError(t, err)
	store.Notify("旧通知", "保留")
	// Recreate the trigger installed by migration 9 on an existing database.
	_, err = store.(*sqliteDB).db.Exec(`DELETE FROM migrations WHERE timestamp=2026121402;
		DROP TRIGGER trim_notifications;
		CREATE TRIGGER trim_notifications AFTER INSERT ON notifications BEGIN
			DELETE FROM notifications WHERE id <= NEW.id - 20;
		END;`)
	require.NoError(t, err)
	require.NoError(t, store.Close())
	store, err = Initialize(root)
	require.NoError(t, err)
	for i := 1; i <= 199; i++ {
		run := NewTaskRun("indexBucket")
		run.Summary = strconv.Itoa(i)
		store.FinishTask(run, "存储桶索引完成")
	}
	items, err := store.AllNotifications()
	require.NoError(t, err)
	require.Len(t, items, 200)
	require.Equal(t, "旧通知", items[199].Title)
	store.Notify("新通知", "")
	for range 2 {
		store.FinishTask(NewTaskRun("indexMedia"), "")
	}
	require.NoError(t, store.Close())
	store, err = Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	items, err = store.AllNotifications()
	require.NoError(t, err)
	require.Len(t, items, 200)
	require.Equal(t, "新通知", items[0].Title)
	require.Equal(t, "1", items[199].Content)
	runs, err := store.RecentTaskRuns()
	require.NoError(t, err)
	require.Len(t, runs, 200)
	require.Equal(t, "indexMedia", runs[0].Name)
	require.Equal(t, "2", runs[199].Summary)
	require.Equal(t, TaskSuccess, runs[199].Status)
	require.False(t, runs[199].StartedAt.IsZero())
	require.GreaterOrEqual(t, runs[199].FinishedAt, runs[199].StartedAt)
}
