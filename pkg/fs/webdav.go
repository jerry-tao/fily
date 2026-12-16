package fs

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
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
func (w *bucketDAV) Mkdir(ctx context.Context, name string, perm os.FileMode) (err error) {
	event := audit.File(w.buckets.actor, "mkdir", name)
	defer func() { event.Record(err) }()
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := w.buckets.transferTarget(name, false)
	if err != nil {
		return err
	}
	parent, err := os.Stat(filepath.Dir(target.disk))
	if err != nil {
		return err
	}
	event.BucketID = target.index.BucketID
	if !parent.IsDir() {
		return os.ErrNotExist
	}
	if err := os.Mkdir(target.disk, perm); err != nil {
		return err
	}
	info, err := os.Stat(target.disk)
	if err == nil {
		dir := target.index.Path
		err = target.bucket.db.CreateFile(&db.File{
			BucketID: target.index.BucketID, Path: dir, Directory: path.Dir(dir),
			Name: path.Base(dir), IsDir: true, Mod: info.Mode(), ModTime: info.ModTime(),
		})
	}
	if err != nil {
		return errors.Join(err, os.Remove(target.disk))
	}
	treeRevision.Add(1)
	recordFileEvents(target.bucket.db, fileEventFromInfo(
		db.FileEventCreated,
		w.buckets.actor.Source,
		target.index.BucketID,
		target.bucket.bucket.Name,
		target.index.Path,
		info,
		nil,
	))
	return nil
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

func (w *webDAVFileSystem) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if IsHidden(name) {
		return nil, os.ErrNotExist
	}

	return w.fs.Stat(name)
}
