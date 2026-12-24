package http

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/jerry-tao/fily/pkg/video"
	textunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

type previewFormat struct {
	mediaType     string
	convertToJPEG bool
}

var videoMIMETypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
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
	".rmvb": "video/vnd.rn-realvideo",
}

func videoExtensions() []string {
	exts := make([]string, 0, len(videoMIMETypes))
	for ext := range videoMIMETypes {
		exts = append(exts, ext)
	}
	slices.Sort(exts)
	return exts
}

var filePreviews = map[string]previewFormat{
	".jpg":  {mediaType: "image/jpeg"},
	".jpeg": {mediaType: "image/jpeg"},
	".png":  {mediaType: "image/png"},
	".gif":  {mediaType: "image/gif"},
	".webp": {mediaType: "image/webp"},
	".avif": {mediaType: "image/avif"},
	".bmp":  {mediaType: "image/bmp"},
	".ico":  {mediaType: "image/x-icon"},
	".svg":  {mediaType: "image/svg+xml"},
	".heic": {mediaType: "image/jpeg", convertToJPEG: true},
	".heif": {mediaType: "image/jpeg", convertToJPEG: true},
	".tif":  {mediaType: "image/jpeg", convertToJPEG: true},
	".tiff": {mediaType: "image/jpeg", convertToJPEG: true},
	".pdf":  {mediaType: "application/pdf"},
}

func previewFor(name string) previewFormat {
	if dng.IsPath(name) {
		return previewFormat{mediaType: "image/jpeg", convertToJPEG: true}
	}
	ext := strings.ToLower(filepath.Ext(name))
	if format, ok := filePreviews[ext]; ok {
		return format
	}
	if mediaType := videoMIMETypes[ext]; mediaType != "" {
		return previewFormat{mediaType: mediaType}
	}
	return previewFormat{}
}

// Listings and search results must not open the files to probe their content.
func setFileCapabilities(info *db.File) {
	if !info.IsDir {
		info.PreviewType = previewFor(info.Name).mediaType
		info.PlayableAudio = music.IsAudio(info.Name)
	}
}

func writeFileInfo(info *db.File, writer http.ResponseWriter) {
	setFileCapabilities(info)
	for _, child := range info.Files {
		setFileCapabilities(child)
	}
	JSONResponse(info, writer)
}

const maxTextPreviewBytes = 256 << 10

func readTextPreview(file io.Reader) ([]byte, bool, error) {
	// Strip a UTF-8 BOM and decode UTF-16 only when the BOM identifies it.
	reader := transform.NewReader(file, textunicode.BOMOverride(transform.Nop))
	data, err := io.ReadAll(io.LimitReader(reader, maxTextPreviewBytes+1))
	if err != nil || len(data) <= maxTextPreviewBytes {
		return data, false, err
	}
	data = data[:maxTextPreviewBytes]
	// Drop only an incomplete final character, never malformed UTF-8.
	start := len(data) - 1
	for start > len(data)-utf8.UTFMax && !utf8.RuneStart(data[start]) {
		start--
	}
	if !utf8.FullRune(data[start:]) {
		data = data[:start]
	}
	return data, true, nil
}

// Check the entire preview, since a binary file can start with a text header.
func isPreviewText(data []byte) bool {
	if !strings.HasPrefix(http.DetectContentType(data), "text/") || !utf8.Valid(data) {
		return false
	}
	return bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' && r != '\f'
	}) == -1
}

func (s *FileService) servePreview(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	name := info.Name()
	format := previewFor(name)
	if !info.Mode().IsRegular() {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	var content io.ReadSeeker
	if format.convertToJPEG {
		data, err := photos.JPEGPreview(info.AbsPath(), 1600)
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		content = bytes.NewReader(data)
		name += ".jpg"
	} else {
		file, err := s.fs.Open(r.URL.Path)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		defer file.Close()
		if format.mediaType != "" {
			content = file
		} else {
			data, truncated, err := readTextPreview(file)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !isPreviewText(data) {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				return
			}
			if truncated {
				w.Header().Set("X-Preview-Truncated", "1")
			}
			format.mediaType = "text/plain; charset=utf-8"
			content = bytes.NewReader(data)
		}
	}
	setPreviewHeaders(w, name, format.mediaType)
	http.ServeContent(w, r, name, info.ModTime(), content)
}

func (s *FileService) servePreviewTracks(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !info.Mode().IsRegular() || !strings.HasPrefix(previewFor(info.Name()).mediaType, "video/") {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	absPath := info.AbsPath()
	if absPath == "" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	observed, err := os.Lstat(absPath)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	if !observed.Mode().IsRegular() {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	file, err := fs.OpenFileVersion(absPath, observed)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer file.Close()
	key := r.URL.Query().Get("track")
	if key == "" {
		tracks, err := media.TracksFromFile(r.Context(), file)
		mediaResult(w, tracks, err)
		return
	}
	start, err := strconv.Atoi(r.URL.Query().Get("start"))
	if err != nil {
		mediaResult(w, nil, media.ErrTrack)
		return
	}
	data, kind, err := media.TrackDataFromFile(r.Context(), file, key, start)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *FileService) videoService() *video.Service {
	s.vsOnce.Do(func() {
		vs, err := media.NewVideoService(filepath.Join(os.TempDir(), "fily-preview-transcode"))
		if err == nil {
			s.vs = vs
		}
	})
	return s.vs
}

func (s *FileService) resolvePreviewVideoPath(w http.ResponseWriter, r *http.Request, info fs.FileInfo) (string, bool) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return "", false
	}
	if !info.Mode().IsRegular() || !strings.HasPrefix(previewFor(info.Name()).mediaType, "video/") {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return "", false
	}
	absPath := info.AbsPath()
	if absPath == "" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return "", false
	}
	observed, err := os.Lstat(absPath)
	if err != nil {
		mediaResult(w, nil, err)
		return "", false
	}
	if !observed.Mode().IsRegular() {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return "", false
	}
	return absPath, true
}

func (s *FileService) servePreviewStreams(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	absPath, ok := s.resolvePreviewVideoPath(w, r, info)
	if !ok {
		return
	}
	mediaResult(w, media.StreamsFromFile(s.videoService(), absPath), nil)
}

func (s *FileService) servePreviewHLS(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	absPath, ok := s.resolvePreviewVideoPath(w, r, info)
	if !ok {
		return
	}
	quality := r.URL.Query().Get("quality")
	data, err := media.StartHLSFromFile(s.videoService(), absPath, quality, func(ctxID string, index int) string {
		return fmt.Sprintf("?preview=ts&quality=%s&ctx=%s&index=%d", url.QueryEscape(quality), url.QueryEscape(ctxID), index)
	})
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *FileService) servePreviewTS(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	absPath, ok := s.resolvePreviewVideoPath(w, r, info)
	if !ok {
		return
	}
	q := r.URL.Query()
	index, err := strconv.Atoi(q.Get("index"))
	if err != nil || index < 0 {
		mediaResult(w, nil, media.ErrSession)
		return
	}
	chunk, err := media.HLSChunkFromFile(s.videoService(), absPath, q.Get("ctx"), q.Get("quality"), index)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer chunk.Close()
	w.Header().Set("Content-Type", "video/MP2T")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, chunk)
}

func setPreviewHeaders(w http.ResponseWriter, name, mediaType string) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if mediaType == "application/pdf" {
		// Browsers render PDFs with their built-in viewer plugin, which is blocked by CSP sandbox/default-src 'none'.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
}
