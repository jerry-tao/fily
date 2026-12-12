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
}
