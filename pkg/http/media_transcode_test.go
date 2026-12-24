package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/video"
	"github.com/stretchr/testify/require"
)

func TestMediaTranscodeStreamsAndHLS(t *testing.T) {
	ffmpegPath := executable.Find("ffmpeg")
	if ffmpegPath == "" {
		t.Skip("ffmpeg not installed")
	}

	root := t.TempDir()
	catalog, err := db.Initialize(root)
	require.NoError(t, err)
	defer catalog.Close()
	library, err := media.New(root, catalog, nil)
	require.NoError(t, err)
	defer library.Close()

	folder := t.TempDir()
	videoPath := filepath.Join(folder, "sample.mp4")
	cmd := exec.Command(ffmpegPath, "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=10:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-c:a", "aac",
		videoPath)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	bucket := &db.Bucket{Name: "Movies", Location: folder}
	require.NoError(t, catalog.RegisterBucket(bucket, func(marker string) error {
		_, err := fs.BindBucketMarker(folder, marker)
		return err
	}))
	require.NoError(t, fs.NewFSWithHashPolicy(catalog, func() bool { return false }).IndexBucket(bucket.Name))

	api := NewMediaAPI(library, func(int) bool { return false })
	body, err := json.Marshal(media.Source{BucketID: bucket.ID, Kind: "movie"})
	require.NoError(t, err)
	addReq := httptest.NewRequest("POST", "/sources", bytes.NewReader(body))
	addReq.Header.Set("Content-Type", "application/json")
	addRes := httptest.NewRecorder()
	api.ServeHTTP(addRes, addReq)
	require.Equal(t, 201, addRes.Code)

	var id string
	require.Eventually(t, func() bool {
		items, err := library.Catalog("movie", "", 0)
		if err != nil || len(items) != 1 {
			return false
		}
		id = items[0].ID
		return true
	}, 10*time.Second, 25*time.Millisecond)

	// 1. Streams endpoint lists downscale options without upscaling.
	streamsRes := httptest.NewRecorder()
	api.ServeHTTP(streamsRes, httptest.NewRequest("GET", "/items/"+id+"/streams", nil))
	require.Equal(t, http.StatusOK, streamsRes.Code)
	var streams video.StreamCatalog
	require.NoError(t, json.Unmarshal(streamsRes.Body.Bytes(), &streams))
	require.True(t, streams.TranscodeAvailable)
	require.Equal(t, 1280, streams.Width)
	require.Equal(t, 720, streams.Height)
	ids := make([]string, len(streams.Options))
	for i, opt := range streams.Options {
		ids[i] = opt.ID
	}
	require.Contains(t, ids, "origin")
	require.Contains(t, ids, "compatible")
	require.Contains(t, ids, "540p")
	require.NotContains(t, ids, "1080p")

	// 2. Requesting an upscale quality (1080p for 720p source) is rejected with 400.
	upscaleRes := httptest.NewRecorder()
	api.ServeHTTP(upscaleRes, httptest.NewRequest("GET", "/items/"+id+"/hls/1080p/index.m3u8", nil))
	require.Equal(t, http.StatusBadRequest, upscaleRes.Code)

	// 3. Requesting 540p HLS playlist succeeds and references a valid TS segment.
	m3u8Res := httptest.NewRecorder()
	api.ServeHTTP(m3u8Res, httptest.NewRequest("GET", "/items/"+id+"/hls/540p/index.m3u8", nil))
	require.Equal(t, http.StatusOK, m3u8Res.Code)
	require.Equal(t, "application/vnd.apple.mpegurl", m3u8Res.Header().Get("Content-Type"))
	playlist := m3u8Res.Body.String()
	require.Contains(t, playlist, "#EXTM3U")
	match := regexp.MustCompile(`ts/([^/\s]+)/0\.ts`).FindStringSubmatch(playlist)
	require.Len(t, match, 2, "playlist: %s", playlist)

	// 4. Fetching segment 0 returns valid MPEG-TS bytes.
	tsRes := httptest.NewRecorder()
	api.ServeHTTP(tsRes, httptest.NewRequest("GET", "/items/"+id+"/hls/540p/ts/"+match[1]+"/0.ts", nil))
	require.Equal(t, http.StatusOK, tsRes.Code)
	require.Equal(t, "video/MP2T", tsRes.Header().Get("Content-Type"))
	require.NotEmpty(t, tsRes.Body.Bytes())
}
