package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/music"
)

// Classify from the index even for formats the browser cannot preview.
var searchExtensions = map[string][]string{
	"image":    {".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".bmp", ".ico", ".svg", ".heic", ".heif", ".tif", ".tiff", ".dng", ".raw", ".arw", ".cr2", ".cr3", ".nef"},
	"video":    {".mp4", ".mov", ".webm", ".mkv", ".m4v", ".avi", ".ts", ".m2ts", ".wmv", ".mpg", ".mpeg", ".flv", ".3gp"},
	"audio":    music.AudioExtensions(),
	"document": {".pdf", ".txt", ".md", ".rtf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".csv", ".odt", ".ods", ".odp", ".pages", ".key", ".numbers", ".epub"},
	"archive":  {".zip", ".7z", ".rar", ".tar", ".gz", ".bz2", ".xz", ".tgz", ".zst"},
}

func parseFileSearch(q url.Values) (db.FileSearch, error) {
	search := db.FileSearch{Query: q.Get("q"), Directory: q.Get("dir"), Limit: 50}
	switch kind := q.Get("type"); kind {
	case "":
	case "folder":
		search.FoldersOnly = true
	default:
		search.Extensions = searchExtensions[kind]
		if len(search.Extensions) == 0 {
			return search, ErrInvalidParam
		}
	}
	for key, dest := range map[string]*int{"bucketId": &search.BucketID, "offset": &search.Offset, "limit": &search.Limit} {
		if q.Has(key) {
			n, err := strconv.Atoi(q.Get(key))
			if err != nil || n < 0 || (key != "offset" && n == 0) {
				return search, ErrInvalidParam
			}
			*dest = n
		}
	}
	for key, dest := range map[string]**int64{"minSize": &search.MinSize, "maxSize": &search.MaxSize, "modifiedSince": &search.ModifiedSince} {
		if q.Has(key) {
			n, err := strconv.ParseInt(q.Get(key), 10, 64)
			if err != nil || n < 0 {
				return search, ErrInvalidParam
			}
			*dest = &n
		}
	}
	return search, nil
}

func (s *APIService) searchFiles(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	search, err := parseFileSearch(q)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	page, err := s.impl.SearchFiles(r.Context(), search)
	switch {
	case errors.Is(err, db.ErrInvalidValue):
		err = ErrInvalidParam
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		err = NewHTTPError(http.StatusRequestTimeout, http.StatusRequestTimeout, err.Error())
	}
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	for _, item := range page.Items {
		setFileCapabilities(item)
	}
	JSONResponse(page, w)
}
