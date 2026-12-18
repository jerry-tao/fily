package fs

import (
	"context"
	"os"
	"path"
	"strings"

	"github.com/jerry-tao/fily/pkg/audit"
	"golang.org/x/net/webdav"
)

func ToWebDAVFileSystem(fs FileSystem) webdav.FileSystem {
	adapter := &webDAVFileSystem{fs: fs}
	if buckets, ok := fs.(*fsDB); ok {
		return &bucketDAV{webDAVFileSystem: adapter, buckets: buckets}
	}
	return adapter
}

// DAVBuckets extends the standard adapter with staged transfers and a
// request-local view of the same buckets.
type DAVBuckets interface {
	webdav.FileSystem
	BeginTransfer(method, source, destination string) (*DAVTransfer, error)
	WithActor(audit.Actor) DAVBuckets
}

func (w *bucketDAV) WithActor(actor audit.Actor) DAVBuckets {
	scoped := *w.buckets
	scoped.actor = actor
	return &bucketDAV{webDAVFileSystem: &webDAVFileSystem{fs: &scoped}, buckets: &scoped}
}

var _ webdav.FileSystem = &webDAVFileSystem{}

type webDAVFileSystem struct {
	fs FileSystem
}

func (w *webDAVFileSystem) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	return w.fs.Mkdir(name, perm)
}

// MKCOL creates exactly one directory. Other Fily callers use recursive Mkdir.
func (w *bucketDAV) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	return w.buckets.mkdirExact(ctx, name, perm)
}

func (w *webDAVFileSystem) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	return w.fs.OpenFile(name, flag, perm)
}

func (w *webDAVFileSystem) RemoveAll(ctx context.Context, name string) error {
	return w.fs.RemoveAll(name)
}

func (w *webDAVFileSystem) Rename(ctx context.Context, oldName, newName string) error {
	return w.fs.Rename(oldName, newName)
}

func isHiddenWebDAVPath(name string) bool {
	cleaned := strings.Trim(path.Clean("/"+name), "/")
	if cleaned == "" {
		return false
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func (w *webDAVFileSystem) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if isHiddenWebDAVPath(name) {
		return nil, os.ErrNotExist
	}

	return w.fs.Stat(name)
}
