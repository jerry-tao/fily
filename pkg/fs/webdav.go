package fs

import (
	"context"
	"os"

	"golang.org/x/net/webdav"
)

func ToWebDAVFileSystem(fs FileSystem) webdav.FileSystem {
	return &webDAVFileSystem{fs: fs}
}

var _ webdav.FileSystem = &webDAVFileSystem{}

type webDAVFileSystem struct {
	fs FileSystem
}

func (w *webDAVFileSystem) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	return w.fs.Mkdir(name, perm)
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
