package fs

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TODO make mock under normal file
type mockFileSystem struct {
	mkdirErr     error
	openFileErr  error
	removeAllErr error
	renameErr    error
}

func (m *mockFileSystem) Open(name string) (File, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) OpenFile(name string, flag int, perm os.FileMode) (File, error) {
	if m.openFileErr != nil {
		return nil, m.openFileErr
	}
	return nil, nil
}

func (m *mockFileSystem) Create(name string) (File, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Stat(name string) (FileInfo, error) {
	return nil, nil
}

func (m *mockFileSystem) Mkdir(name string, perm os.FileMode) error {
	if m.mkdirErr != nil {
		return m.mkdirErr
	}
	return nil
}

func (m *mockFileSystem) MkdirAll(name string, perm fs.FileMode) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Walk(root string, walkFn WalkFunc) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) RemoveAll(file string) error {
	if m.removeAllErr != nil {
		return m.removeAllErr
	}
	return nil
}

func (m *mockFileSystem) Rename(src, dst string) error {
	if m.renameErr != nil {
		return m.renameErr
	}
	return nil
}

func (m *mockFileSystem) Copy(source string, target string) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Move(source string, target string) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) WalkFile(root string, walkFn filepath.WalkFunc) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Index() error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) IndexBucket(bucket string) error {
	//TODO implement me
	panic("implement me")
}

func TestNewWebdavFsReturnsInstance(t *testing.T) {
	fs := ToWebDAVFileSystem(nil)
	if fs == nil {
		t.Error("expected webdav.FileSystem instance, got nil")
	}
}
func TestWebdavMkdirCreatesDirectory(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.Mkdir(context.Background(), "newdir", 0755)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestMkdirHandlesError(t *testing.T) {
	fs := &mockFileSystem{mkdirErr: os.ErrPermission}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.Mkdir(context.Background(), "newdir", 0755)
	if err != os.ErrPermission {
		t.Errorf("expected permission error, got %v", err)
	}
}

func TestOpenFileOpensFile(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)
	_, err := webdavFS.OpenFile(context.Background(), "file.txt", os.O_RDONLY, 0644)
	assert.NoError(t, err)

}

func TestOpenFileHandlesError(t *testing.T) {
	fs := &mockFileSystem{openFileErr: os.ErrNotExist}
	webdavFS := ToWebDAVFileSystem(fs)
	_, err := webdavFS.OpenFile(context.Background(), "file.txt", os.O_RDONLY, 0644)
	if err != os.ErrNotExist {
		t.Errorf("expected not exist error, got %v", err)
	}
}

func TestRemoveAllRemovesDirectory(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.RemoveAll(context.Background(), "dir")
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestRemoveAllHandlesError(t *testing.T) {
	fs := &mockFileSystem{removeAllErr: os.ErrPermission}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.RemoveAll(context.Background(), "dir")
	if err != os.ErrPermission {
		t.Errorf("expected permission error, got %v", err)
	}
}

func TestRenameRenamesFile(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.Rename(context.Background(), "old.txt", "new.txt")
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestRenameHandlesError(t *testing.T) {
	fs := &mockFileSystem{renameErr: os.ErrNotExist}
	webdavFS := ToWebDAVFileSystem(fs)
	err := webdavFS.Rename(context.Background(), "old.txt", "new.txt")
	if err != os.ErrNotExist {
		t.Errorf("expected not exist error, got %v", err)
	}
}

func TestStatReturnsFileInfo(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)
	_, err := webdavFS.Stat(context.Background(), "file.txt")
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestStatHandlesHiddenFile(t *testing.T) {
	fs := &mockFileSystem{}
	webdavFS := ToWebDAVFileSystem(fs)

	for _, allowed := range []string{"", "/", "/Photos", "/Photos/file.txt"} {
		_, err := webdavFS.Stat(context.Background(), allowed)
		assert.NoError(t, err, "path %q should not be treated as hidden", allowed)
	}

	for _, hidden := range []string{".hiddenfile", "/.hiddenfile", "/Photos/.DS_Store", "/Photos/.hidden/file.txt"} {
		_, err := webdavFS.Stat(context.Background(), hidden)
		assert.ErrorIs(t, err, os.ErrNotExist, "path %q should be treated as hidden", hidden)
	}
}
