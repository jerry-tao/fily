package db

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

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
