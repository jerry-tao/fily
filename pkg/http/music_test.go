package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/stretchr/testify/require"
)

func TestMusicSourceRequestsOnlyQueueScans(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	b := &db.Bucket{Name: "Music", Location: t.TempDir() + "/offline"}
	require.NoError(t, database.CreateBucket(b))
	// Intentionally don't start the worker. No request should touch the mount.
	s := music.New(t.TempDir(), database)
	api := NewMusicAPI(s, database.Music())
	request := func(method, path, input string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(input))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	path := fmt.Sprintf("/sources/%d", b.ID)
	want := fmt.Sprintf(`[{"bucketId":%d,"path":"/"}]`, b.ID)
	require.JSONEq(t, "[]", request("GET", "/sources", "", 200))
	require.JSONEq(t, want, request("PUT", path, "", 200))
	require.JSONEq(t, want, request("GET", "/sources", "", 200))
	request("POST", "/scan", "", http.StatusAccepted)
	require.JSONEq(t, `{"sources":`+want+`,"scanning":true,"tracks":[],"warnings":[]}`, request("GET", "/library", "", 200))
	running, pending := s.ScanActivity()
	require.Zero(t, running)
	require.Equal(t, 1, pending)
	require.JSONEq(t, "[]", request("DELETE", path, "", 200))
	_, pending = s.ScanActivity()
	require.Zero(t, pending)
	request("POST", "/source", fmt.Sprintf(`{"bucketId":%d,"enabled":true}`, b.ID), 200)
	_, pending = s.ScanActivity()
	require.Equal(t, 1, pending)
}
