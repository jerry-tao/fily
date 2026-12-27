package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestMediaFMP4RemuxAndPlayTicket(t *testing.T) {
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

	// Create an MKV sample with H.264 video and Vorbis/FLAC audio so audio transcode + video copy are exercised.
	folder := t.TempDir()
	mkvPath := filepath.Join(folder, "sample.mkv")
	cmd := exec.Command(ffmpegPath, "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=10:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-c:a", "flac",
		mkvPath)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	bucket := &db.Bucket{Name: "MKVMovies", Location: folder}
	require.NoError(t, catalog.RegisterBucket(bucket, func(marker string) error {
		_, err := fs.BindBucketMarker(folder, marker)
		return err
	}))
	require.NoError(t, fs.NewFSWithHashPolicy(catalog, func() bool { return false }).IndexBucket(bucket.Name))

	tickets := NewMediaTicketStore()
	api := NewMediaAPIWithTickets(library, func(int) bool { return false }, tickets)
	playAPI := NewMediaPlayAPI(library, tickets)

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

	// 1. Streams endpoint advertises remuxAvailable = true for H.264 MKV.
	streamsRes := httptest.NewRecorder()
	api.ServeHTTP(streamsRes, httptest.NewRequest("GET", "/items/"+id+"/streams", nil))
	require.Equal(t, http.StatusOK, streamsRes.Code)
	var streams video.StreamCatalog
	require.NoError(t, json.Unmarshal(streamsRes.Body.Bytes(), &streams))
	require.True(t, streams.RemuxAvailable)

	// 2. Issue a play ticket for AirPlay / casting.
	ticketRes := httptest.NewRecorder()
	api.ServeHTTP(ticketRes, httptest.NewRequest("POST", "/items/"+id+"/play-ticket", nil))
	require.Equal(t, http.StatusOK, ticketRes.Code)
	var ticketResp struct {
		Ticket    string `json:"ticket"`
		DirectURL string `json:"directUrl"`
		RemuxURL  string `json:"remuxUrl"`
	}
	require.NoError(t, json.Unmarshal(ticketRes.Body.Bytes(), &ticketResp))
	require.NotEmpty(t, ticketResp.Ticket)
	require.Contains(t, ticketResp.DirectURL, "/api/media/play/"+ticketResp.Ticket+"/file")
	require.Contains(t, ticketResp.RemuxURL, "/api/media/play/"+ticketResp.Ticket+"/remux/index.m3u8")

	// 3. Invalid ticket is rejected with 401.
	badRes := httptest.NewRecorder()
	playAPI.ServeHTTP(badRes, httptest.NewRequest("GET", "/invalid-ticket/file", nil))
	require.Equal(t, http.StatusUnauthorized, badRes.Code)

	// 4. Ticket-authenticated fMP4 HLS remux playlist returns EXT-X-MAP init.mp4 + seg_00000.m4s.
	m3u8Res := httptest.NewRecorder()
	playAPI.ServeHTTP(m3u8Res, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/index.m3u8", nil))
	require.Equal(t, http.StatusOK, m3u8Res.Code)
	require.Equal(t, "application/vnd.apple.mpegurl", m3u8Res.Header().Get("Content-Type"))
	playlist := m3u8Res.Body.String()
	require.Contains(t, playlist, "#EXTM3U")
	require.Contains(t, playlist, `URI="init.mp4"`)
	require.Contains(t, playlist, "seg_00000.m4s")

	// 5. Fetching init.mp4 and seg_00000.m4s via ticket succeeds with proper Content-Types.
	initRes := httptest.NewRecorder()
	playAPI.ServeHTTP(initRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/init.mp4", nil))
	require.Equal(t, http.StatusOK, initRes.Code)
	require.Equal(t, "video/mp4", initRes.Header().Get("Content-Type"))
	require.NotEmpty(t, initRes.Body.Bytes())

	segRes := httptest.NewRecorder()
	playAPI.ServeHTTP(segRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/seg_00000.m4s", nil))
	require.Equal(t, http.StatusOK, segRes.Code)
	require.Equal(t, "video/iso.segment", segRes.Header().Get("Content-Type"))
	require.NotEmpty(t, segRes.Body.Bytes())

	// 6. Path traversal / invalid segment filename is rejected with 400.
	badSegRes := httptest.NewRecorder()
	playAPI.ServeHTTP(badSegRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/secret.txt", nil))
	require.Equal(t, http.StatusBadRequest, badSegRes.Code)
}

func TestMediaFMP4RemuxWithWebVTTSubtitles(t *testing.T) {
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
	mkvPath := filepath.Join(folder, "movie.mkv")
	cmd := exec.Command(ffmpegPath, "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=10:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-c:a", "eac3", "-ac", "6",
		mkvPath)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	// Add an external Chinese SRT sidecar subtitle.
	srtContent := "1\n00:00:00,500 --> 00:00:03,000\n你好，原生字幕测试\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "movie.zh.srt"), []byte(srtContent), 0o600))

	bucket := &db.Bucket{Name: "SubMovies", Location: folder}
	require.NoError(t, catalog.RegisterBucket(bucket, func(marker string) error {
		_, err := fs.BindBucketMarker(folder, marker)
		return err
	}))
	require.NoError(t, fs.NewFSWithHashPolicy(catalog, func() bool { return false }).IndexBucket(bucket.Name))

	tickets := NewMediaTicketStore()
	api := NewMediaAPIWithTickets(library, func(int) bool { return false }, tickets)
	playAPI := NewMediaPlayAPI(library, tickets)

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

	// 1. Streams advertises preferRemux = true because sidecar subtitle exists.
	streamsRes := httptest.NewRecorder()
	api.ServeHTTP(streamsRes, httptest.NewRequest("GET", "/items/"+id+"/streams", nil))
	require.Equal(t, http.StatusOK, streamsRes.Code)
	var streams video.StreamCatalog
	require.NoError(t, json.Unmarshal(streamsRes.Body.Bytes(), &streams))
	require.True(t, streams.RemuxAvailable)
	require.True(t, streams.PreferRemux)

	// 2. Issue play ticket and fetch index.m3u8 -> should be Master Playlist with EXT-X-MEDIA SUBTITLES.
	ticketRes := httptest.NewRecorder()
	api.ServeHTTP(ticketRes, httptest.NewRequest("POST", "/items/"+id+"/play-ticket", nil))
	require.Equal(t, http.StatusOK, ticketRes.Code)
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	require.NoError(t, json.Unmarshal(ticketRes.Body.Bytes(), &ticketResp))

	masterRes := httptest.NewRecorder()
	playAPI.ServeHTTP(masterRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/index.m3u8", nil))
	require.Equal(t, http.StatusOK, masterRes.Code)
	master := masterRes.Body.String()
	require.Contains(t, master, "#EXT-X-MEDIA:TYPE=SUBTITLES")
	require.Contains(t, master, "DEFAULT=YES")
	require.Contains(t, master, "stream.m3u8")
	require.Contains(t, master, `AUDIO="audio"`)
	require.Contains(t, master, `URI="native.m3u8"`)
	require.Contains(t, master, `URI="aac.m3u8"`)

	for _, prefix := range []string{"native", "aac"} {
		for _, base := range []string{"/" + ticketResp.Ticket + "/remux/", "/" + ticketResp.Ticket + "/remux/a/0/"} {
			audioRes := httptest.NewRecorder()
			playAPI.ServeHTTP(audioRes, httptest.NewRequest("GET", base+prefix+".m3u8", nil))
			require.Equal(t, http.StatusOK, audioRes.Code, audioRes.Body.String())
			require.Contains(t, audioRes.Body.String(), prefix+"_init.mp4")
			for _, file := range []string{prefix + "_init.mp4", prefix + "_seg_00000.m4s"} {
				res := httptest.NewRecorder()
				playAPI.ServeHTTP(res, httptest.NewRequest("GET", base+file, nil))
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				require.Equal(t, "audio/mp4", res.Header().Get("Content-Type"))
				require.NotEmpty(t, res.Body.Bytes())
			}
		}
	}

	subMatch := regexp.MustCompile(`URI="(sub_[^"]+\.m3u8)"`).FindStringSubmatch(master)
	require.Len(t, subMatch, 2, "master: %s", master)

	// 3. stream.m3u8 returns fMP4 media playlist.
	streamRes := httptest.NewRecorder()
	playAPI.ServeHTTP(streamRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/stream.m3u8", nil))
	require.Equal(t, http.StatusOK, streamRes.Code)
	require.Contains(t, streamRes.Body.String(), `URI="init.mp4"`)
	require.Contains(t, streamRes.Body.String(), "seg_00000.m4s")

	// 4. Subtitle media playlist points to sub_*.vtt.
	subM3u8Res := httptest.NewRecorder()
	playAPI.ServeHTTP(subM3u8Res, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/"+subMatch[1], nil))
	require.Equal(t, http.StatusOK, subM3u8Res.Code)
	vttMatch := regexp.MustCompile(`(sub_[^\s]+\.vtt)`).FindStringSubmatch(subM3u8Res.Body.String())
	require.Len(t, vttMatch, 2, "sub m3u8: %s", subM3u8Res.Body.String())

	// 5. Subtitle VTT returns valid WebVTT with X-TIMESTAMP-MAP and Chinese text.
	vttRes := httptest.NewRecorder()
	playAPI.ServeHTTP(vttRes, httptest.NewRequest("GET", "/"+ticketResp.Ticket+"/remux/"+vttMatch[1], nil))
	require.Equal(t, http.StatusOK, vttRes.Code)
	require.Contains(t, vttRes.Header().Get("Content-Type"), "text/vtt")
	vtt := vttRes.Body.String()
	require.Contains(t, vtt, "WEBVTT")
	require.Contains(t, vtt, "X-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000")
	require.Contains(t, vtt, "你好，原生字幕测试")
}
