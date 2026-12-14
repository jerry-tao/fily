package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/stretchr/testify/require"
)

func previewFile(name, data string) *httptest.ResponseRecorder {
	path := "/docs/" + name
	service := NewFileService(&mockFileSystem{files: map[string]*mockFile{
		path: newMockFile(false, name, []byte(data)),
	}})
	response := httptest.NewRecorder()
	service.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?preview=1", nil))
	return response
}

func TestTextPreviewByContent(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"aaa", "中文\n\ttext", "中文\n\ttext"},
		{"bbb.conf", "[server]\r\nport=8000", "[server]\r\nport=8000"},
		{"ccc.json", "{\n  \"a\": true\n}", "{\n  \"a\": true\n}"},
		{"README.md", "# 文档\n\n**原文**", "# 文档\n\n**原文**"},
		{"page.html", "<script>alert(1)</script>", "<script>alert(1)</script>"},
		{"empty", "", ""},
		{"file.bin", "\ufeffhello", "hello"},
		{"le.txt", "\xff\xfe\x2d\x4e\x87\x65", "中文"},
		{"be.txt", "\xfe\xff\x4e\x2d\x65\x87", "中文"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := previewFile(tt.name, tt.data)
			require.Equal(t, http.StatusOK, res.Code)
			require.Equal(t, "text/plain; charset=utf-8", res.Header().Get("Content-Type"))
			require.Contains(t, res.Header().Get("Content-Disposition"), "inline")
			require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
			require.Contains(t, res.Header().Get("Content-Security-Policy"), "sandbox")
			require.Empty(t, res.Header().Get("X-Preview-Truncated"))
			require.Equal(t, tt.want, res.Body.String())
		})
	}
}

func TestTextPreviewRejectsBinary(t *testing.T) {
	for _, data := range []string{
		"PK\x03\x04", "%PDF-1.4\n", "bad\xff", "incomplete\xe4\xb8",
		strings.Repeat("text", 512) + "\x00", strings.Repeat("x", 1024) + "\x01",
		"\xff\xfea\x00\x00\x00",
	} {
		res := previewFile("misleading.txt", data)
		require.Equal(t, http.StatusUnsupportedMediaType, res.Code)
		require.Empty(t, res.Body.String())
	}
}

func TestTextPreviewLimit(t *testing.T) {
	exact := strings.Repeat("a", maxTextPreviewBytes)
	res := previewFile("log", exact)
	require.Equal(t, http.StatusOK, res.Code)
	require.Empty(t, res.Header().Get("X-Preview-Truncated"))
	require.Equal(t, exact, res.Body.String())

	for split := 0; split < 4; split++ {
		prefix := exact[:len(exact)-split]
		res := previewFile("log", prefix+"📁more")
		require.Equal(t, http.StatusOK, res.Code)
		require.Equal(t, "1", res.Header().Get("X-Preview-Truncated"))
		require.Equal(t, prefix, res.Body.String())
	}
}

func TestVideoPreviewFormatsAndHead(t *testing.T) {
	for ext, want := range map[string]string{
		".mkv":  "video/x-matroska",
		".MKV":  "video/x-matroska",
		".mp4":  "video/mp4",
		".m4v":  "video/mp4",
		".mov":  "video/quicktime",
		".webm": "video/webm",
		".avi":  "video/x-msvideo",
		".ts":   "video/mp2t",
		".m2ts": "video/mp2t",
		".wmv":  "video/x-ms-wmv",
		".mpg":  "video/mpeg",
		".mpeg": "video/mpeg",
		".flv":  "video/x-flv",
		".3gp":  "video/3gpp",
		".3g2":  "video/3gpp2",
		".ogv":  "video/ogg",
	} {
		entry := &db.File{Name: "clip" + ext}
		setFileCapabilities(entry)
		require.Equal(t, want, entry.PreviewType, ext)

		path := "/media/clip" + ext
		service := NewFileService(&mockFileSystem{files: map[string]*mockFile{
			path: newMockFile(false, "clip"+ext, []byte("0123456789")),
		}})
		headReq := httptest.NewRequest(http.MethodHead, path+"?preview=1", nil)
		headRes := httptest.NewRecorder()
		service.ServeHTTP(headRes, headReq)
		require.Equal(t, http.StatusOK, headRes.Code, ext)
		require.Equal(t, want, headRes.Header().Get("Content-Type"), ext)
		require.Equal(t, "10", headRes.Header().Get("Content-Length"), ext)
		require.Empty(t, headRes.Body.Bytes(), ext)

		rangeReq := httptest.NewRequest(http.MethodGet, path+"?preview=1", nil)
		rangeReq.Header.Set("Range", "bytes=1-4")
		rangeRes := httptest.NewRecorder()
		service.ServeHTTP(rangeRes, rangeReq)
		require.Equal(t, http.StatusPartialContent, rangeRes.Code, ext)
		require.Equal(t, want, rangeRes.Header().Get("Content-Type"), ext)
		require.Equal(t, "1234", rangeRes.Body.String(), ext)
	}
}

func TestVideoPreviewTracks(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello"), 0600))
	const captions = "1\n00:00:01,000 --> 00:00:03,000\nfirst\n\n2\n00:01:05,000 --> 00:01:10,000\nsecond\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "Film.en.srt"), []byte(captions), 0600))

	ffmpeg := executable.Find("ffmpeg")
	hasMediaTools := ffmpeg != "" && executable.Find("ffprobe") != ""
	if hasMediaTools {
		cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=f=440:d=1", "-f", "lavfi", "-i", "sine=f=880:d=1",
			"-i", filepath.Join(root, "Film.en.srt"), "-map", "0:a", "-map", "1:a", "-map", "2:s", "-c:a", "ac3", "-c:s", "srt",
			"-metadata:s:a:1", "language=chi", "-metadata:s:a:1", "title=second", "-disposition:s:0", "default", filepath.Join(root, "Film.mkv"))
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
	} else {
		require.NoError(t, os.WriteFile(filepath.Join(root, "Film.mkv"), []byte("placeholder"), 0600))
	}

	b := &db.Bucket{Name: "Movies", Location: root}
	b.MarkerID, err = fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(b))
	filesystem := fs.NewFS(store)
	require.NoError(t, filesystem.IndexBucket(b.Name))
	service := NewFileService(filesystem)

	// Non-video files and HEAD requests are rejected for track inspection.
	nonVideo := httptest.NewRecorder()
	service.ServeHTTP(nonVideo, httptest.NewRequest(http.MethodGet, "/Movies/notes.txt?preview=tracks", nil))
	require.Equal(t, http.StatusUnsupportedMediaType, nonVideo.Code)

	headTracks := httptest.NewRecorder()
	service.ServeHTTP(headTracks, httptest.NewRequest(http.MethodHead, "/Movies/Film.mkv?preview=tracks", nil))
	require.Equal(t, http.StatusMethodNotAllowed, headTracks.Code)

	badStart := httptest.NewRecorder()
	service.ServeHTTP(badStart, httptest.NewRequest(http.MethodGet, "/Movies/Film.mkv?preview=tracks&track=a0&start=bad", nil))
	require.Equal(t, http.StatusBadRequest, badStart.Code)

	badTrack := httptest.NewRecorder()
	service.ServeHTTP(badTrack, httptest.NewRequest(http.MethodGet, "/Movies/Film.mkv?preview=tracks&track=0:v&start=0", nil))
	require.Equal(t, http.StatusBadRequest, badTrack.Code)

	if !hasMediaTools {
		t.Skip("FFmpeg tools unavailable")
	}

	listRes := httptest.NewRecorder()
	service.ServeHTTP(listRes, httptest.NewRequest(http.MethodGet, "/Movies/Film.mkv?preview=tracks", nil))
	require.Equal(t, http.StatusOK, listRes.Code, listRes.Body.String())
	var tracks []media.Track
	require.NoError(t, json.Unmarshal(listRes.Body.Bytes(), &tracks))
	require.Len(t, tracks, 4)
	require.Equal(t, "a0", tracks[0].ID)
	require.Equal(t, "a1", tracks[1].ID)
	require.Equal(t, "s0", tracks[2].ID)
	require.True(t, tracks[3].External)

	audioRes := httptest.NewRecorder()
	service.ServeHTTP(audioRes, httptest.NewRequest(http.MethodGet, "/Movies/Film.mkv?preview=tracks&track=a0&start=0", nil))
	require.Equal(t, http.StatusOK, audioRes.Code, audioRes.Body.String())
	require.Equal(t, "audio/mpeg", audioRes.Header().Get("Content-Type"))
	require.NotEmpty(t, audioRes.Body.Bytes())

	for _, sub := range tracks[2:] {
		subRes := httptest.NewRecorder()
		service.ServeHTTP(subRes, httptest.NewRequest(http.MethodGet, "/Movies/Film.mkv?preview=tracks&track="+sub.ID+"&start=60", nil))
		require.Equal(t, http.StatusOK, subRes.Code, subRes.Body.String())
		require.Contains(t, subRes.Header().Get("Content-Type"), "text/vtt")
		require.Contains(t, subRes.Body.String(), "second")
	}
}
