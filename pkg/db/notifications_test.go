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
	for range 19 {
		store.Notify("任务完成", "")
	}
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
}
