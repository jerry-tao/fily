package http

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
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
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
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
	cueText := "PERFORMER \"周杰伦\"\r\nTITLE \"叶惠美\"\r\nFILE \"叶惠美.flac\" WAVE\r\n  TRACK 01 AUDIO\r\n    TITLE \"以父之名\"\r\n    INDEX 01 00:00:00\r\n"
	gbkCue, err := simplifiedchinese.GB18030.NewEncoder().String(cueText)
	require.NoError(t, err)
	sjisText := "TITLE \"ﾃｽﾄ\"\r\n"
	sjisCue, err := japanese.ShiftJIS.NewEncoder().String(sjisText)
	require.NoError(t, err)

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
		{"album.cue", gbkCue, cueText},
		{"jp.cue", sjisCue, sjisText},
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
		"PK\x03\x04", "%PDF-1.4\n", "bad\xff", "incomplete\xe4",
		"\xef\xbb\xbfincomplete\xe4\xb8",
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

	// GB18030 file with non-ASCII content split mid-character at maxTextPreviewBytes boundary.
	gbkChar, err := simplifiedchinese.GB18030.NewEncoder().String("中")
	require.NoError(t, err)
	pad := strings.Repeat("a", maxTextPreviewBytes-len(gbkChar)-1)
	gbkRes := previewFile("large.cue", gbkChar+pad+gbkChar+"more")
	require.Equal(t, http.StatusOK, gbkRes.Code)
	require.Equal(t, "1", gbkRes.Header().Get("X-Preview-Truncated"))
	require.Equal(t, "中"+pad, gbkRes.Body.String())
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
		".lrv":  "video/mp4",
		".LRV":  "video/mp4",
		".rmvb": "video/vnd.rn-realvideo",
		".RMVB": "video/vnd.rn-realvideo",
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

func TestDNGFilePreview(t *testing.T) {
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()

	root := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 1600; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 160, B: 90, A: 255})
		}
	}
	var jpg bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, img, nil))
	previewBytes := jpg.Bytes()

	// Minimal valid TIFF/DNG with embedded JPEG preview in IFD0.
	var dng bytes.Buffer
	order := binary.LittleEndian
	dng.WriteString("II")
	_ = binary.Write(&dng, order, uint16(42))
	_ = binary.Write(&dng, order, uint32(8))
	// IFD0 at offset 8: 5 entries -> 2 + 5*12 + 4 = 66 bytes -> preview at offset 74
	previewOffset := uint32(8 + 2 + 5*12 + 4)
	_ = binary.Write(&dng, order, uint16(5))
	writeEntry := func(tag, typ uint16, count, val uint32) {
		_ = binary.Write(&dng, order, tag)
		_ = binary.Write(&dng, order, typ)
		_ = binary.Write(&dng, order, count)
		_ = binary.Write(&dng, order, val)
	}
	writeEntry(0x0100, 4, 1, 1600) // ImageWidth
	writeEntry(0x0101, 4, 1, 1200) // ImageLength
	writeEntry(0x0103, 3, 1, 7)    // Compression = JPEG
	writeEntry(0x0111, 4, 1, previewOffset)
	writeEntry(0x0117, 4, 1, uint32(len(previewBytes)))
	_ = binary.Write(&dng, order, uint32(0))
	dng.Write(previewBytes)

	require.NoError(t, os.WriteFile(filepath.Join(root, "sample.dng"), dng.Bytes(), 0o600))

	b := &db.Bucket{Name: "Photos", Location: root}
	b.MarkerID, err = fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(b))
	filesystem := fs.NewFS(store)
	require.NoError(t, filesystem.IndexBucket(b.Name))
	service := NewFileService(filesystem)

	entry := &db.File{Name: "sample.dng"}
	setFileCapabilities(entry)
	require.Equal(t, "image/jpeg", entry.PreviewType)

	for _, rawExt := range []string{".arw", ".cr2", ".cr3", ".nef", ".nrw", ".raf", ".rw2", ".orf", ".pef", ".srw"} {
		e := &db.File{Name: "cam" + rawExt}
		setFileCapabilities(e)
		require.Equal(t, "image/jpeg", e.PreviewType, rawExt)
	}

	// Also verify Fujifilm RAF preview over HTTP.
	var raf bytes.Buffer
	rafHdr := make([]byte, 128)
	copy(rafHdr[:16], "FUJIFILMCCD-RAW ")
	binary.BigEndian.PutUint32(rafHdr[84:88], 128)
	binary.BigEndian.PutUint32(rafHdr[88:92], uint32(len(previewBytes)))
	raf.Write(rafHdr)
	raf.Write(previewBytes)
	require.NoError(t, os.WriteFile(filepath.Join(root, "fuji.raf"), raf.Bytes(), 0o600))
	require.NoError(t, filesystem.IndexBucket(b.Name))

	rafRes := httptest.NewRecorder()
	service.ServeHTTP(rafRes, httptest.NewRequest(http.MethodGet, "/Photos/fuji.raf?preview=1", nil))
	require.Equal(t, http.StatusOK, rafRes.Code)
	require.Equal(t, "image/jpeg", rafRes.Header().Get("Content-Type"))
	rafCfg, err := jpeg.DecodeConfig(bytes.NewReader(rafRes.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, 1600, rafCfg.Width)
	require.Equal(t, 1200, rafCfg.Height)

	res := httptest.NewRecorder()
	service.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/Photos/sample.dng?preview=1", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "image/jpeg", res.Header().Get("Content-Type"))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, 1600, cfg.Width)
	require.Equal(t, 1200, cfg.Height)
}

func TestPDFFilePreview(t *testing.T) {
	const pdfData = "%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"
	for _, name := range []string{"manual.pdf", "MANUAL.PDF"} {
		t.Run(name, func(t *testing.T) {
			entry := &db.File{Name: name}
			setFileCapabilities(entry)
			require.Equal(t, "application/pdf", entry.PreviewType)

			path := "/docs/" + name
			service := NewFileService(&mockFileSystem{files: map[string]*mockFile{
				path: newMockFile(false, name, []byte(pdfData)),
			}})

			res := httptest.NewRecorder()
			service.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path+"?preview=1", nil))
			require.Equal(t, http.StatusOK, res.Code)
			require.Equal(t, "application/pdf", res.Header().Get("Content-Type"))
			require.Contains(t, res.Header().Get("Content-Disposition"), "inline")
			require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
			require.Equal(t, "frame-ancestors 'self'", res.Header().Get("Content-Security-Policy"))
			require.Equal(t, pdfData, res.Body.String())

			rangeReq := httptest.NewRequest(http.MethodGet, path+"?preview=1", nil)
			rangeReq.Header.Set("Range", "bytes=0-7")
			rangeRes := httptest.NewRecorder()
			service.ServeHTTP(rangeRes, rangeReq)
			require.Equal(t, http.StatusPartialContent, rangeRes.Code)
			require.Equal(t, "application/pdf", rangeRes.Header().Get("Content-Type"))
			require.Equal(t, "%PDF-1.4", rangeRes.Body.String())
		})
	}
}

func TestBucketVideoPlayTicketAndRemux(t *testing.T) {
	ffmpeg := executable.Find("ffmpeg")
	if ffmpeg == "" || executable.Find("ffprobe") == "" {
		t.Skip("ffmpeg/ffprobe not installed")
	}

	root := t.TempDir()
	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer store.Close()

	mkvPath := filepath.Join(root, "sample.mkv")
	cmd := exec.Command(
		ffmpeg, "-y",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac",
		mkvPath,
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	b := &db.Bucket{Name: "Videos", Location: root}
	b.MarkerID, err = fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(b))
	filesystem := fs.NewFS(store)
	require.NoError(t, filesystem.IndexBucket(b.Name))

	tickets := NewMediaTicketStore()
	service := NewFileServiceWithTickets(filesystem, tickets)
	playAPI := NewFilePlayAPI(service, tickets)

	// 1. Streams endpoint advertises remuxAvailable = true for H.264 MKV.
	streamsRes := httptest.NewRecorder()
	service.ServeHTTP(streamsRes, httptest.NewRequest(http.MethodGet, "/Videos/sample.mkv?preview=streams", nil))
	require.Equal(t, http.StatusOK, streamsRes.Code)
	var catalog struct {
		RemuxAvailable bool `json:"remuxAvailable"`
	}
	require.NoError(t, json.Unmarshal(streamsRes.Body.Bytes(), &catalog))
	require.True(t, catalog.RemuxAvailable)

	// 2. Issue play ticket via POST /file/...?preview=play-ticket.
	ticketRes := httptest.NewRecorder()
	service.ServeHTTP(ticketRes, httptest.NewRequest(http.MethodPost, "/Videos/sample.mkv?preview=play-ticket", nil))
	require.Equal(t, http.StatusOK, ticketRes.Code)
	var issued struct {
		Ticket    string `json:"ticket"`
		DirectURL string `json:"directUrl"`
		RemuxURL  string `json:"remuxUrl"`
	}
	require.NoError(t, json.Unmarshal(ticketRes.Body.Bytes(), &issued))
	require.NotEmpty(t, issued.Ticket)
	require.Equal(t, "/api/files/play/"+issued.Ticket+"/file", issued.DirectURL)
	require.Equal(t, "/api/files/play/"+issued.Ticket+"/remux/index.m3u8", issued.RemuxURL)

	// 3. Direct playback via ticket works with inline video/x-matroska header.
	directRes := httptest.NewRecorder()
	playAPI.ServeHTTP(directRes, httptest.NewRequest(http.MethodGet, "/"+issued.Ticket+"/file", nil))
	require.Equal(t, http.StatusOK, directRes.Code)
	require.Equal(t, "video/x-matroska", directRes.Header().Get("Content-Type"))

	// 4. Lossless fMP4 remux playlist via ticket works.
	remuxRes := httptest.NewRecorder()
	playAPI.ServeHTTP(remuxRes, httptest.NewRequest(http.MethodGet, "/"+issued.Ticket+"/remux/index.m3u8", nil))
	require.Equal(t, http.StatusOK, remuxRes.Code)
	require.Equal(t, "application/vnd.apple.mpegurl", remuxRes.Header().Get("Content-Type"))
	require.True(t, strings.Contains(remuxRes.Body.String(), "#EXTM3U"))

	// 5. Log path redaction covers /api/files/play/.
	require.Equal(t, "/api/files/play/[REDACTED]/remux/index.m3u8", redactLogPath(issued.RemuxURL))
}
