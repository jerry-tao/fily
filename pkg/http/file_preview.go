package http

import (
	"bufio"
	"bytes"
	"errors"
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
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/jerry-tao/fily/pkg/video"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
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

var fallbackTextEncodings = []encoding.Encoding{
	simplifiedchinese.GB18030,
	japanese.ShiftJIS,
	traditionalchinese.Big5,
}

func hasUTFBOM(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) ||
		bytes.HasPrefix(data, []byte{0xff, 0xfe}) ||
		bytes.HasPrefix(data, []byte{0xfe, 0xff})
}

func trimIncompleteUTF8(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	start := len(data) - 1
	for start > 0 && start > len(data)-utf8.UTFMax && !utf8.RuneStart(data[start]) {
		start--
	}
	if !utf8.FullRune(data[start:]) {
		return data[:start]
	}
	return data
}

func decodeFallbackText(raw []byte, enc encoding.Encoding, truncated bool) ([]byte, bool) {
	dec := enc.NewDecoder()
	var dst []byte
	buf := make([]byte, 4096)
	src := raw
	for len(src) > 0 {
		nDst, nSrc, err := dec.Transform(buf, src, !truncated)
		if nDst > 0 {
			if bytes.ContainsRune(buf[:nDst], utf8.RuneError) {
				return nil, false
			}
			dst = append(dst, buf[:nDst]...)
		}
		src = src[nSrc:]
		if err == nil {
			break
		}
		if err == transform.ErrShortDst {
			continue
		}
		if err == transform.ErrShortSrc && truncated {
			break
		}
		return nil, false
	}
	return dst, true
}

func readTextPreview(file io.Reader) ([]byte, bool, error) {
	br := bufio.NewReader(file)
	head, err := br.Peek(3)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	if hasUTFBOM(head) {
		// Strip a UTF-8 BOM and decode UTF-16 only when the BOM identifies it.
		reader := transform.NewReader(br, textunicode.BOMOverride(transform.Nop))
		data, err := io.ReadAll(io.LimitReader(reader, maxTextPreviewBytes+1))
		if err != nil || len(data) <= maxTextPreviewBytes {
			return data, false, err
		}
		return trimIncompleteUTF8(data[:maxTextPreviewBytes]), true, nil
	}

	raw, err := io.ReadAll(io.LimitReader(br, maxTextPreviewBytes+1))
	if err != nil {
		return nil, false, err
	}
	truncated := len(raw) > maxTextPreviewBytes
	if truncated {
		raw = raw[:maxTextPreviewBytes]
	}

	// Drop only an incomplete final character at the truncation boundary, never malformed UTF-8.
	candidate := raw
	if truncated {
		candidate = trimIncompleteUTF8(raw)
	}
	if utf8.Valid(candidate) {
		return candidate, truncated, nil
	}
	if !strings.HasPrefix(http.DetectContentType(raw), "text/") {
		return candidate, truncated, nil
	}
	for _, enc := range fallbackTextEncodings {
		decoded, ok := decodeFallbackText(raw, enc, truncated)
		if !ok {
			continue
		}
		if len(decoded) > maxTextPreviewBytes {
			decoded = trimIncompleteUTF8(decoded[:maxTextPreviewBytes])
			truncated = true
		}
		return decoded, truncated, nil
	}
	return candidate, truncated, nil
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

func (s *FileService) remuxManager() *video.RemuxManager {
	s.remuxOnce.Do(func() {
		vs := s.videoService()
		if vs != nil {
			s.remux = video.NewRemuxManager(vs, filepath.Join(os.TempDir(), "fily-preview-remux"))
		}
	})
	return s.remux
}

func (s *FileService) openPreviewVideoFile(virtualPath string) (*os.File, fs.FileInfo, error) {
	info, err := s.fs.Stat(virtualPath)
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() || !info.Mode().IsRegular() || !strings.HasPrefix(previewFor(info.Name()).mediaType, "video/") {
		return nil, nil, media.ErrNotPlayable
	}
	absPath := info.AbsPath()
	if absPath == "" {
		return nil, nil, media.ErrNotPlayable
	}
	observed, err := os.Lstat(absPath)
	if err != nil {
		return nil, nil, err
	}
	if !observed.Mode().IsRegular() {
		return nil, nil, media.ErrNotPlayable
	}
	f, err := fs.OpenFileVersion(absPath, observed)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}

func (s *FileService) servePreviewPlayTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	virtualPath := r.URL.Path
	if virtualPath == "" || virtualPath == "/" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f, _, err := s.openPreviewVideoFile(virtualPath)
	if err != nil {
		if errors.Is(err, fs.ErrBucketOffline) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		mediaResult(w, nil, err)
		return
	}
	_ = f.Close()
	token, expiresAt, err := s.tickets.Issue(virtualPath, defaultMediaTicketTTL)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	JSONResponse(map[string]any{
		"ticket":    token,
		"expiresAt": expiresAt.Format(time.RFC3339),
		"directUrl": "/api/files/play/" + token + "/file",
		"remuxUrl":  "/api/files/play/" + token + "/remux/index.m3u8",
	}, w)
}

func (s *FileService) serveFileRemuxPlaylist(virtualPath string, audioIdx int, w http.ResponseWriter, r *http.Request) {
	f, _, err := s.openPreviewVideoFile(virtualPath)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer f.Close()
	data, err := media.RemuxPlaylistFromFile(r.Context(), s.remuxManager(), f, audioIdx)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *FileService) serveFileRemuxSegment(virtualPath, filename string, audioIdx int, w http.ResponseWriter, r *http.Request) {
	f, _, err := s.openPreviewVideoFile(virtualPath)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	absPath := f.Name()
	if rendition, ok := remuxPlaylistRendition(filename); ok {
		_ = f.Close()
		data, err := media.RemuxRenditionPlaylistFromFile(r.Context(), s.remuxManager(), absPath, audioIdx, rendition)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return
	}
	if trackKey, kind, start, ok := media.ParseRemuxSubtitleFile(filename); ok {
		if kind == "playlist" {
			_ = f.Close()
			data, err := media.RemuxSubtitlePlaylistFromFile(r.Context(), s.remuxManager(), absPath, trackKey, audioIdx)
			if err != nil {
				mediaResult(w, nil, err)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
			return
		}
		defer f.Close()
		var data []byte
		if kind == "segment" {
			data, err = media.RemuxSubtitleSegmentVTTFromFile(r.Context(), s.remuxManager(), f, trackKey, start, audioIdx)
		} else {
			data, err = media.RemuxSubtitleVTTFromFile(r.Context(), s.remuxManager(), f, trackKey, audioIdx)
		}
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
		return
	}
	_ = f.Close()
	segFile, contentType, err := media.RemuxSegmentFromFile(r.Context(), s.remuxManager(), absPath, filename, audioIdx)
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	defer segFile.Close()
	st, err := segFile.Stat()
	if err != nil {
		mediaResult(w, nil, err)
		return
	}
	if st.Size() == 0 {
		w.Header().Set("Cache-Control", "no-store")
		jsonResponse(http.StatusServiceUnavailable, Error{Code: http.StatusServiceUnavailable, Err: "媒体片段尚未就绪"}, w)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filename, st.ModTime(), segFile)
}

// NewFilePlayAPI serves ticket-authenticated bucket video direct play, fMP4 HLS remux,
// and HLS transcode streams under /api/files/play/{ticket}/... using the exact same
// playback pipeline as /api/media/play/{ticket}/....
func NewFilePlayAPI(s *FileService, tickets *MediaTicketStore) http.Handler {
	m := http.NewServeMux()
	resolve := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		if tickets == nil {
			jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "播放凭证无效或已过期"}, w)
			return "", false
		}
		virtualPath, ok := tickets.Resolve(r.PathValue("ticket"))
		if !ok {
			jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "播放凭证无效或已过期"}, w)
			return "", false
		}
		return virtualPath, true
	}

	m.HandleFunc("GET /{ticket}/file", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		f, info, err := s.openPreviewVideoFile(virtualPath)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		defer f.Close()
		format := previewFor(info.Name())
		setPreviewHeaders(w, info.Name(), format.mediaType)
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
	m.HandleFunc("GET /{ticket}/remux/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		s.serveFileRemuxPlaylist(virtualPath, 0, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/{file}", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		s.serveFileRemuxSegment(virtualPath, r.PathValue("file"), 0, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/a/{audio}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		s.serveFileRemuxPlaylist(virtualPath, idx, w, r)
	})
	m.HandleFunc("GET /{ticket}/remux/a/{audio}/{file}", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		idx, err := strconv.Atoi(r.PathValue("audio"))
		if err != nil || idx < 0 {
			mediaResult(w, nil, media.ErrTrack)
			return
		}
		s.serveFileRemuxSegment(virtualPath, r.PathValue("file"), idx, w, r)
	})
	m.HandleFunc("GET /{ticket}/hls/{quality}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		f, _, err := s.openPreviewVideoFile(virtualPath)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		absPath := f.Name()
		_ = f.Close()
		data, err := media.StartHLSFromFile(s.videoService(), absPath, r.PathValue("quality"), func(ctxID string, index int) string {
			return fmt.Sprintf("ts/%s/%d.ts", ctxID, index)
		})
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	})
	m.HandleFunc("GET /{ticket}/hls/{quality}/ts/{ctx}/{segment}", func(w http.ResponseWriter, r *http.Request) {
		virtualPath, ok := resolve(w, r)
		if !ok {
			return
		}
		seg := strings.TrimSuffix(r.PathValue("segment"), ".ts")
		index, err := strconv.Atoi(seg)
		if err != nil || index < 0 {
			mediaResult(w, nil, media.ErrSession)
			return
		}
		f, _, err := s.openPreviewVideoFile(virtualPath)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		absPath := f.Name()
		_ = f.Close()
		chunk, err := media.HLSChunkFromFile(s.videoService(), absPath, r.PathValue("ctx"), r.PathValue("quality"), index)
		if err != nil {
			mediaResult(w, nil, err)
			return
		}
		defer chunk.Close()
		w.Header().Set("Content-Type", "video/MP2T")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.Copy(w, chunk)
	})
	return m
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
