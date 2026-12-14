package http

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/photos"
	textunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

type previewFormat struct {
	mediaType     string
	convertToJPEG bool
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
	".mp4":  {mediaType: "video/mp4"},
	".mov":  {mediaType: "video/quicktime"},
	".webm": {mediaType: "video/webm"},
}

func previewFor(name string) previewFormat {
	return filePreviews[strings.ToLower(filepath.Ext(name))]
}

// Directory listings are polled. Only probe unknown files when opened.
func writeFileInfo(info *db.File, writer http.ResponseWriter) {
	if !info.IsDir {
		info.PreviewType = previewFor(info.Name).mediaType
		info.PlayableAudio = music.IsAudio(info.Name)
	}
	for _, child := range info.Files {
		if !child.IsDir {
			child.PreviewType = previewFor(child.Name).mediaType
			child.PlayableAudio = music.IsAudio(child.Name)
		}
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

func setPreviewHeaders(w http.ResponseWriter, name, mediaType string) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
}
