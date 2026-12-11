package http

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/photos"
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

func (s *FileService) servePreview(w http.ResponseWriter, r *http.Request, info fs.FileInfo) {
	name := info.Name()
	format := previewFor(name)
	if format.mediaType == "" {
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
		content = file
	}
	w.Header().Set("Content-Type", format.mediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	http.ServeContent(w, r, name, info.ModTime(), content)
}
