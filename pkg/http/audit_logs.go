package http

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"

	"github.com/jerry-tao/fily/pkg/audit"
)

func (s *Service) RegisterAuditLogs(auth *Auth, root string) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := serveAuditLogs(w, r, root); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			jsonResponse(500, Error{Code: 500, Err: "无法读取审计日志"}, w)
		}
	})
	s.router.Handle("/api/system/audit-logs", auth.protect(handler, true)).Methods(http.MethodGet)
}

func serveAuditLogs(w http.ResponseWriter, r *http.Request, root string) error {
	q := r.URL.Query()
	if !q.Has("file") {
		files, err := audit.List(root)
		if err != nil {
			return err
		}
		JSONResponse(map[string]any{"enabled": audit.Enabled(), "files": files}, w)
		return nil
	}
	name := q.Get("file")
	f, err := audit.Open(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	// Freeze the length while the current file can still grow.
	size := info.Size()
	const plain = "text/plain; charset=utf-8"
	if q.Get("preview") != "1" {
		w.Header().Set("Content-Type", plain)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		http.ServeContent(w, r, name, info.ModTime(), io.NewSectionReader(f, 0, size))
		return nil
	}
	end := size
	if q.Has("before") {
		end, err = strconv.ParseInt(q.Get("before"), 10, 64)
		if err != nil || end <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return nil
		}
		if end > size { // The active log rotated after the directory was read.
			w.WriteHeader(http.StatusConflict)
			return nil
		}
	}
	// Read backwards one page at a time. The extra byte tells us whether the
	// first byte of the page is already at the start of a complete JSON line.
	start := max(int64(0), end-maxTextPreviewBytes-1)
	data, err := io.ReadAll(io.NewSectionReader(f, start, end-start))
	if err != nil {
		return err
	}
	if int64(len(data)) != end-start || (end < size && !bytes.HasSuffix(data, []byte("\n"))) {
		// A cursor from a previous log must not split a new record.
		w.WriteHeader(http.StatusConflict)
		return nil
	}
	if len(data) > maxTextPreviewBytes {
		skip := bytes.IndexByte(data, '\n') + 1
		if skip == 0 || skip == len(data) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return nil
		}
		data = data[skip:]
		w.Header().Set("X-Preview-Before", strconv.FormatInt(start+int64(skip), 10))
	}
	if !isPreviewText(data) {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return nil
	}
	setPreviewHeaders(w, name, plain)
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
	return nil
}
