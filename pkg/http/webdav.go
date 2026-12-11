package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"golang.org/x/net/webdav"
)

func NewWebDAVServer(prefix string, files webdav.FileSystem) http.Handler {
	handler := webdav.Handler{
		FileSystem: files,
		Prefix:     prefix,
		Logger: func(request *http.Request, err error) {
			log.Info("WebDAV request: ", request.URL, err)
		},
		LockSystem: webdav.NewMemLS(),
	}
	buckets, ok := files.(interface {
		BeginTransfer(method, source, destination string) (*fs.DAVTransfer, error)
	})
	if !ok {
		return &handler
	}
	handler.Prefix = strings.TrimSuffix(prefix, "/")
	var mkdirMu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "MKCOL" {
			// Let concurrent creates observe the prior result before x/net takes
			// its temporary DAV lock. Explicit LOCK tokens are still checked.
			mkdirMu.Lock()
			defer mkdirMu.Unlock()
		}
		if r.Method == http.MethodPut {
			local := handler
			put := &davPut{FileSystem: files, ResponseWriter: w}
			local.FileSystem = put
			// Always stream through the staged file's ReadFrom so an interrupted
			// request body is recorded even when its reader implements WriterTo.
			r = r.Clone(r.Context())
			r.Body = struct{ io.ReadCloser }{r.Body}
			local.ServeHTTP(put, r)
			return
		}
		if r.Method != "COPY" && r.Method != "MOVE" {
			handler.ServeHTTP(w, r)
			return
		}
		dst, err := url.Parse(r.Header.Get("Destination"))
		if err != nil || dst.Path == "" {
			http.Error(w, "Invalid Destination", http.StatusBadRequest)
			return
		}
		if dst.Host != "" && dst.Host != r.Host {
			http.Error(w, "Destination belongs to another server", http.StatusBadGateway)
			return
		}
		mount := strings.TrimSuffix(prefix, "/") + "/"
		if !strings.HasPrefix(dst.Path, mount) || !strings.HasPrefix(r.URL.Path, mount) {
			http.NotFound(w, r)
			return
		}
		source := "/" + strings.TrimPrefix(r.URL.Path, mount)
		destination := "/" + strings.TrimPrefix(dst.Path, mount)
		if path.Clean(source) != strings.TrimSuffix(source, "/") || path.Clean(destination) != strings.TrimSuffix(destination, "/") {
			http.Error(w, "Invalid resource path", http.StatusForbidden)
			return
		}
		transfer, err := buckets.BeginTransfer(r.Method, source, destination)
		if err != nil {
			writeTransferError(w, err)
			return
		}
		defer transfer.Close()
		local := handler
		local.FileSystem = transfer
		if r.Method == "MOVE" {
			local.ServeHTTP(w, r)
			return
		}

		// Keep the destination lock until the complete staged tree is published.
		locks := &copyLocks{LockSystem: handler.LockSystem}
		defer locks.release()
		local.LockSystem = locks
		result := &copyStatus{}
		local.ServeHTTP(result, r)
		if result.code == http.StatusCreated || result.code == http.StatusNoContent {
			if err := transfer.CommitCopy(r.Context()); err != nil {
				writeTransferError(w, err)
				return
			}
		}
		w.WriteHeader(result.code)
		if result.code != http.StatusNoContent {
			_, _ = w.Write([]byte(webdav.StatusText(result.code)))
		}
	})
}

// x/net reports 201 for every PUT. Check existence while it holds the DAV
// lock, so clients can distinguish replacement from creation.
type davPut struct {
	webdav.FileSystem
	http.ResponseWriter
	replacing bool
}

func (p *davPut) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	_, err := p.FileSystem.Stat(ctx, name)
	p.replacing = err == nil
	return p.FileSystem.OpenFile(ctx, name, flag, perm)
}

func (p *davPut) WriteHeader(code int) {
	if code == http.StatusCreated && p.replacing {
		code = http.StatusNoContent
	}
	p.ResponseWriter.WriteHeader(code)
}

func writeTransferError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, os.ErrInvalid), errors.Is(err, os.ErrPermission), errors.Is(err, fs.ErrBucketOffline):
		status = http.StatusForbidden
	case errors.Is(err, os.ErrNotExist):
		status = http.StatusConflict
	case errors.Is(err, os.ErrExist):
		status = http.StatusPreconditionFailed
	}
	log.Error("WebDAV transfer: ", err)
	http.Error(w, http.StatusText(status), status)
}

// COPY responses carry only a status. Send it after the publish succeeds.
type copyStatus struct{ code int }

func (*copyStatus) Header() http.Header         { return http.Header{} }
func (r *copyStatus) WriteHeader(code int)      { r.code = code }
func (*copyStatus) Write(p []byte) (int, error) { return len(p), nil }

type copyLocks struct {
	webdav.LockSystem
	token     string
	confirmed func()
}

func (l *copyLocks) Unlock(_ time.Time, token string) error {
	l.token = token
	return nil
}

func (l *copyLocks) Confirm(now time.Time, src, dst string, conditions ...webdav.Condition) (func(), error) {
	release, err := l.LockSystem.Confirm(now, src, dst, conditions...)
	if err != nil {
		return nil, err
	}
	l.confirmed = release
	return func() {}, nil
}

func (l *copyLocks) release() {
	if l.confirmed != nil {
		l.confirmed()
	}
	if l.token != "" {
		_ = l.LockSystem.Unlock(time.Now(), l.token)
	}
}
