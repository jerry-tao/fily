package fs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestFS(t *testing.T) (FileSystem, string) {
	t.Helper()
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })
	root := t.TempDir()
	for _, b := range []db.Bucket{{Name: "test", Location: root}, {Name: "test2", Location: t.TempDir()}} {
		b.MarkerID, err = BindBucketMarker(b.Location, "")
		require.NoError(t, err)
		require.NoError(t, database.CreateBucket(&b))
	}
	return NewFSWithHashPolicy(database, func() bool { return true }), root
}

func TestIndex(t *testing.T) {
	tf, _ := newTestFS(t)
	err := tf.Index()
	if err != nil {
		t.Error(err)
	}
	var c int
	tf.Walk("/", func(path string, info *db.File, err error) error {
		c++
		return nil
	})
	t.Log(c)
	if c == 0 {
		t.Error("No files found")
	}
}

func TestFsDB_Create(t *testing.T) {
	tf, _ := newTestFS(t)
	f, err := tf.Create("/test/test.txt")
	if err != nil {
		t.Error(err)
	}
	_, err = f.Write([]byte("test"))
	if err != nil {
		t.Error(err)
	}
	err = f.Close()
	if err != nil {
		t.Error(err)
	}
	rf, err := tf.Open("/test/test.txt")
	if err != nil {
		t.Error(err)
	}
	checksum := rf.Checksum()
	if len(checksum) == 0 {
		t.Error("checksum is empty")
	}
	b, err := io.ReadAll(rf)
	if err != nil {
		t.Error(err)
	}
	if string(b) != "test" {
		t.Error("content not match")
	}
	err = rf.Close()
	if err != nil {
		t.Error(err)
	}
}

func TestFsDB_Walk(t *testing.T) {
	tf, root := newTestFS(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "sample.txt"), []byte("sample"), 0o600))
	require.NoError(t, tf.Index())
	var found bool
	require.NoError(t, tf.Walk("/", func(path string, info *db.File, err error) error {
		if err == nil && info.Name == "sample.txt" {
			found = true
		}
		return err
	}))
	require.True(t, found)
}

func TestFsDB_WalkFile(t *testing.T) {
	tf, root := newTestFS(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, "walk"), 0o700))
	var fw, fwf bool

	err := tf.WalkFile("/test", func(path string, info os.FileInfo, err error) error {
		assert.NoError(t, err)
		// /walk and \walk
		if strings.Contains(path, "walk") {
			fwf = true
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	err = tf.Walk("/test", func(path string, info *db.File, err error) error {
		assert.NoError(t, err)
		if path == "/walk" {
			fw = true
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	if fw || !fwf {
		t.Error("WalkFile failed", fw, fwf)
	}
}

func TestFsDB_WalkFileRoot(t *testing.T) {
	tf, root := newTestFS(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, "walk"), 0o700))
	var fw, fwf bool
	err := tf.WalkFile("/", func(path string, info os.FileInfo, err error) error {
		t.Log(path)
		if strings.Contains(path, "walk") {
			fwf = true
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	err = tf.Walk("/", func(path string, info *db.File, err error) error {
		t.Log(path)
		if path == "/walk" {
			fw = true
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	if fw || !fwf {
		t.Error("WalkFile failed", fw, fwf)
	}
}

func TestMkdirAllCreatesNestedDirectories(t *testing.T) {
	tf, root := newTestFS(t)
	path := "/test/nested/dir"

	err := tf.MkdirAll(path, 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	s, err := os.Stat(filepath.Join(root, "nested", "dir"))
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsDir() {
		t.Error("expected directory, got file")
	}
	ts, err := tf.Stat(path)
	if err != nil {
		t.Error(err)
	}
	if !ts.IsDir() {
		t.Error("expected directory, got file")
	}
}

func TestMkdirAllReturnsErrorForInvalidPath(t *testing.T) {
	tf, _ := newTestFS(t)
	path := ""

	err := tf.MkdirAll(path, 0o755)
	pe := &os.PathError{}
	if err == nil || !errors.As(err, &pe) {
		t.Error("expected error for invalid path, got nil")
	}
}

func TestMkdirAllHandlesExistingDirectory(t *testing.T) {
	tf, _ := newTestFS(t)
	path := "/test/existing/dir"

	// Create the directory first
	err := tf.MkdirAll(path, 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	// Existing directory should not return an error
	// Try creating the same directory again
	err = tf.MkdirAll(path, 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestMoveFileToFile(t *testing.T) {
	tf, root := newTestFS(t)
	source := "/test/source.txt"
	target := "/test/newdir"

	cf, err := tf.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	cf.Write([]byte("test"))
	cf.Close()

	err = tf.MkdirAll(target, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	// Same bucket move
	err = tf.Move(source, target)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	_, err = tf.Stat(source)
	if err == nil {
		t.Error("expected error for source file, got nil")
	}
	s, err := tf.Stat(path.Join(target, "source.txt"))
	assert.NoError(t, err)
	assert.NotNil(t, s)
	if s.Size() == 0 {
		t.Error("File not moved")
	}

	_, err = os.Stat(filepath.Join(root, "source.txt"))
	if err == nil {
		t.Error("source file not removed")
	}
	ss, err := os.Stat(filepath.Join(root, "newdir", "source.txt"))
	if err != nil {
		t.Error(err)
	}
	if ss.Size() == 0 {
		t.Error("File not moved")
	}

	// Add assertions to verify the file was moved correctly
}

func TestMoveDirectoryToDirectory(t *testing.T) {
	tf, root := newTestFS(t)
	source := "/test/dir"
	sourceFile := "/test/dir/file.txt"
	target := "/test/newdir"
	err := tf.MkdirAll(source, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	cf, err := tf.Create(sourceFile)
	if err != nil {
		t.Fatal(err)
	}
	cf.Write([]byte("test"))
	cf.Close()
	err = tf.MkdirAll(target, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	err = tf.Move(source, target)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	_, err = tf.Stat(source)
	if err == nil {
		t.Error("expected error for source file, got nil")
	}
	_, err = tf.Stat(sourceFile)
	if err == nil {
		t.Error("expected error for source file, got nil")
	}
	s, err := tf.Stat(path.Join(target, "dir", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Size() == 0 {
		t.Error("File not moved")
	}

	ds, err := tf.Stat(path.Join(target, "dir"))
	if err != nil {
		t.Error(err)
	}
	if !ds.IsDir() {
		t.Error("Directory not moved")
	}

	_, err = os.Stat(filepath.Join(root, "dir"))
	if err == nil {
		t.Error("source file not removed")
	}
	ss, err := os.Stat(filepath.Join(root, "newdir", "dir", "file.txt"))
	if err != nil {
		t.Error(err)
	}
	if ss.Size() == 0 {
		t.Error("File not moved")
	}
}

func TestMoveFileToNonExistentDirectory(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/source/file.txt"
	target := "/nonexistent/dir/file.txt"

	err := tf.Move(source, target)
	if err == nil {
		t.Error("expected error for moving file to non-existent directory, got nil")
	}
}

func TestMoveNonExistentFile(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/nonexistent/file.txt"
	target := "/target/file.txt"

	err := tf.Move(source, target)
	if err == nil {
		t.Error("expected error for moving non-existent file, got nil")
	}
}

func TestFsDB_Root(t *testing.T) {
	tf, _ := newTestFS(t)
	file, err := tf.OpenFile("/", 0, 0)
	if err != nil {
		t.Error(err)
	}
	stat, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if stat.Name() != "/" {
		t.Error("Root name not match")
	}
	if stat.Mode() != ModeReadonly {
		t.Error("Root mode not match", stat.Mode())
	}
	if !stat.ModTime().Equal(time.Unix(0, 0)) {
		t.Error("Root modtime not match", stat.ModTime())
	}
	if !stat.IsDir() {
		t.Error("Root is not directory")
	}

	s2, err := tf.Stat("/")
	if err != nil {
		t.Error(err)
	}
	if stat.Name() != s2.Name() || !stat.ModTime().Equal(s2.ModTime()) || stat.IsDir() != s2.IsDir() || stat.Mode() != s2.Mode() {
		t.Error("Stat not match")
	}
}

func TestFsDB_Index(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "buckets", "tb", "dir"), os.ModePerm)
	file, err := os.Create(filepath.Join(base, "buckets", "tb", "dir", "file.txt"))
	file.Write([]byte("test"))
	file.Close()
	file, err = os.Create(filepath.Join(base, "buckets", "tb", "read.txt"))
	file.Write([]byte("read"))
	file.Close()
	file, err = os.Create(filepath.Join(base, "buckets", "tb", "dirprefix.txt"))
	file.Write([]byte("prefix"))
	file.Close()
	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	bucket := &db.Bucket{
		Name:     "test",
		Location: filepath.Join(base, "buckets", "tb"),
	}
	bucket.MarkerID, err = BindBucketMarker(bucket.Location, "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	require.NoError(t, database.CreateBucket(bucket))
	fileSystem := NewFS(database)
	err = fileSystem.Index()
	if err != nil {
		t.Error(err)
	}

	_, err = database.GetFile(bucket.ID, "/")
	if err != nil {
		t.Error(err)
	}
	_, err = database.GetFile(bucket.ID, "/dir")
	if err != nil {
		t.Error(err)
	}
	_, err = database.GetFile(bucket.ID, "/dir/file.txt")
	if err != nil {
		t.Error(err)
	}
	_, err = database.GetFile(bucket.ID, "/read.txt")
	if err != nil {
		t.Error(err)
	}
	_, err = database.GetFile(bucket.ID, "/dirprefix.txt")
	if err != nil {
		t.Error(err)
	}
	_, total, err := database.ListFile(bucket.ID, "", "", 0, 0)
	if err != nil {
		t.Error(err)
	}
	if total != 5 {
		t.Error("Total not match", total)
	}
	_, total, err = database.ListFile(bucket.ID, "/dir", "", 0, 0)
	if err != nil {
		t.Error(err)
	}
	if total != 1 {
		t.Error("Total not match", total)
	}
	_, total, err = database.ListFile(bucket.ID, "", "/dir", 0, 0)
	if err != nil {
		t.Error(err)
	}
	if total != 3 {
		t.Error("Total not match", total)
	}
	_, total, err = database.ListFile(bucket.ID, "", "/dir/", 0, 0)
	if err != nil {
		t.Error(err)
	}
	if total != 1 {
		t.Error("Total not match", total)
	}
}

func TestRenameHandlesValidSourceAndTarget(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/source.txt"
	target := "/test/target.txt"
	f, err := tf.Create(source)
	f.Close()
	assert.NoError(t, err)
	err = tf.Rename(source, target)
	assert.NoError(t, err)
	_, err = tf.Stat(target)
	assert.NoError(t, err)
	_, err = tf.Stat(source)
	assert.Error(t, err)
}

func TestRenameHandlesNonExistentSource(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/nonexistent.txt"
	target := "/test/target.txt"
	err := tf.Rename(source, target)
	assert.Error(t, err)
}

func TestRenameHandlesExistingTargetFile(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/source.txt"
	target := "/test/target.txt"
	f, err := tf.Create(source)
	assert.NoError(t, err)
	err = f.Close()
	assert.NoError(t, err)
	targetFile, err := tf.Create(target)
	assert.NoError(t, err)
	targetFile.Close()
	err = tf.Rename(source, target)
	assert.NoError(t, err)
	_, err = tf.Stat(target)
	assert.NoError(t, err)
	_, err = tf.Stat(source)
	assert.Error(t, err)
}

func TestRenameHandlesExistingTargetDirectory(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/source.txt"
	target := "/test/target"
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.MkdirAll(target, 0o755)
	assert.NoError(t, err)
	err = tf.Rename(source, target)
	assert.NoError(t, err)
	_, err = tf.Stat(path.Join(target, "source.txt"))
	assert.NoError(t, err)
	_, err = tf.Stat(source)
	assert.Error(t, err)
}

func TestRenameHandlesInvalidSourcePath(t *testing.T) {
	tf, _ := newTestFS(t)
	source := ""
	target := "/test/target.txt"
	err := tf.Rename(source, target)
	assert.Error(t, err)
}

func TestRenameHandlesInvalidTargetPath(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/source.txt"
	target := ""
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.Rename(source, target)
	assert.Error(t, err)
}

func TestMkdirCreatesDirectory(t *testing.T) {
	tf, _ := newTestFS(t)
	path := "/test/dir"
	err := tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
	s, err := tf.Stat(path)
	assert.NoError(t, err)
	assert.True(t, s.IsDir())
}

func TestMkdirHandlesExistingDirectory(t *testing.T) {
	tf, _ := newTestFS(t)
	path := "/test/existing/dir"
	err := tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
	err = tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
}

func TestMkdirHandlesInvalidPath(t *testing.T) {
	tf, _ := newTestFS(t)
	path := ""
	err := tf.Mkdir(path, 0o755)
	assert.Error(t, err)
}

func TestIndexBucketIndexesBucket(t *testing.T) {
	tf, _ := newTestFS(t)
	bucket := "test"
	err := tf.IndexBucket(bucket)
	assert.NoError(t, err)
}

func TestIndexBucketHandlesNonExistentBucket(t *testing.T) {
	tf, _ := newTestFS(t)
	bucket := "nonexistent"
	err := tf.IndexBucket(bucket)
	assert.Error(t, err)
}

func TestCopyHandlesValidSourceAndTarget(t *testing.T) {
	for _, state := range []string{"new", "indexed", "unindexed"} {
		t.Run(state, func(t *testing.T) {
			tf, root := newTestFS(t)
			src := filepath.Join(root, "source.txt")
			dst := filepath.Join(root, "target.txt")
			require.NoError(t, os.WriteFile(src, []byte("new contents"), 0o600))
			if state == "indexed" {
				require.NoError(t, os.WriteFile(dst, []byte("old"), 0o600))
			}
			require.NoError(t, tf.Index())
			if state == "unindexed" {
				require.NoError(t, os.WriteFile(dst, []byte("keep"), 0o600))
				require.ErrorIs(t, tf.Copy("/test/source.txt", "/test/target.txt"), os.ErrExist)
				data, err := os.ReadFile(dst)
				require.NoError(t, err)
				require.Equal(t, "keep", string(data))
				return
			}
			require.NoError(t, tf.Copy("/test/source.txt", "/test/target.txt"))
			info, err := tf.Stat("/test/target.txt")
			require.NoError(t, err)
			require.Equal(t, int64(len("new contents")), info.Size())
			data, err := os.ReadFile(dst)
			require.NoError(t, err)
			require.Equal(t, "new contents", string(data))
		})
	}
}

func TestCopyHandlesNonExistentSource(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/nonexistent.txt"
	target := "/test/target.txt"
	err := tf.Copy(source, target)
	assert.Error(t, err)
}

func TestCopyHandlesInvalidSourcePath(t *testing.T) {
	tf, _ := newTestFS(t)
	source := ""
	target := "/test/target.txt"
	err := tf.Copy(source, target)
	assert.Error(t, err)
}

func TestCopyHandlesInvalidTargetPath(t *testing.T) {
	tf, _ := newTestFS(t)
	source := "/test/source.txt"
	target := ""
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.Copy(source, target)
	assert.Error(t, err)
}

func TestRenameExactFileFolderAndCaseOnly(t *testing.T) {
	tf, root := newTestFS(t)
	store := tf.(*fsDB).db
	renamer := tf.(StrictRenamer)
	b, err := store.GetBucketByName("test")
	require.NoError(t, err)

	// Create files and nested folder.
	f, err := tf.Create("/test/notes.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	f2, err := tf.Create("/test/other.txt")
	require.NoError(t, err)
	_, err = f2.Write([]byte("keep"))
	require.NoError(t, err)
	require.NoError(t, f2.Close())

	require.NoError(t, tf.MkdirAll("/test/folder", 0o755))
	cf, err := tf.Create("/test/folder/child.txt")
	require.NoError(t, err)
	_, err = cf.Write([]byte("nested"))
	require.NoError(t, err)
	require.NoError(t, cf.Close())

	origFile, err := store.GetFile(b.ID, "/notes.txt")
	require.NoError(t, err)
	origDir, err := store.GetFile(b.ID, "/folder")
	require.NoError(t, err)
	origChild, err := store.GetFile(b.ID, "/folder/child.txt")
	require.NoError(t, err)

	// Cannot overwrite existing file or descend into existing directory.
	require.ErrorIs(t, renamer.RenameExact("/test/notes.txt", "/test/other.txt"), os.ErrExist)
	require.ErrorIs(t, renamer.RenameExact("/test/notes.txt", "/test/folder"), os.ErrExist)
	require.ErrorIs(t, renamer.RenameExact("/test/notes.txt", "/test/notes.txt"), ErrSamePath)

	// Rename file preserves file ID and updates extension.
	require.NoError(t, renamer.RenameExact("/test/notes.txt", "/test/readme.md"))
	renamed, err := store.GetFile(b.ID, "/readme.md")
	require.NoError(t, err)
	require.Equal(t, origFile.ID, renamed.ID)
	require.Equal(t, "readme.md", renamed.Name)
	require.Equal(t, ".md", renamed.Ext)
	data, err := os.ReadFile(filepath.Join(root, "readme.md"))
	require.NoError(t, err)
	require.Equal(t, "hello", string(data))

	// Case-only rename of a file succeeds on both case-sensitive and case-insensitive filesystems.
	require.NoError(t, renamer.RenameExact("/test/readme.md", "/test/Readme.MD"))
	cased, err := store.GetFile(b.ID, "/Readme.MD")
	require.NoError(t, err)
	require.Equal(t, origFile.ID, cased.ID)
	require.Equal(t, "Readme.MD", cased.Name)
	require.Equal(t, ".md", cased.Ext)

	// Rename folder updates descendants and preserves IDs.
	require.NoError(t, renamer.RenameExact("/test/folder", "/test/archive"))
	renamedDir, err := store.GetFile(b.ID, "/archive")
	require.NoError(t, err)
	require.Equal(t, origDir.ID, renamedDir.ID)
	renamedChild, err := store.GetFile(b.ID, "/archive/child.txt")
	require.NoError(t, err)
	require.Equal(t, origChild.ID, renamedChild.ID)
	require.Equal(t, "/archive", renamedChild.Directory)

	// Case-only rename of a folder updates folder and children.
	require.NoError(t, renamer.RenameExact("/test/archive", "/test/Archive"))
	casedDir, err := store.GetFile(b.ID, "/Archive")
	require.NoError(t, err)
	require.Equal(t, origDir.ID, casedDir.ID)
	casedChild, err := store.GetFile(b.ID, "/Archive/child.txt")
	require.NoError(t, err)
	require.Equal(t, origChild.ID, casedChild.ID)
	require.Equal(t, "/Archive", casedChild.Directory)
}

func TestMoveCrossBucketProtectionAndCrossDeviceFallback(t *testing.T) {
	tf, root1 := newTestFS(t)
	store := tf.(*fsDB).db
	b1, err := store.GetBucketByName("test")
	require.NoError(t, err)
	b2, err := store.GetBucketByName("test2")
	require.NoError(t, err)

	require.NoError(t, tf.MkdirAll("/test/sub/deep", 0o755))
	f, err := tf.Create("/test/sub/deep/doc.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("cross-bucket-content"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	origDir, err := store.GetFile(b1.ID, "/sub")
	require.NoError(t, err)
	origFile, err := store.GetFile(b1.ID, "/sub/deep/doc.txt")
	require.NoError(t, err)

	// Cannot move folder into itself or its descendant, or into its current directory.
	require.ErrorIs(t, tf.Move("/test/sub", "/test/sub"), ErrMoveIntoSelf)
	require.ErrorIs(t, tf.Move("/test/sub", "/test/sub/deep"), ErrMoveIntoSelf)
	require.ErrorIs(t, tf.Move("/test/sub", "/test"), ErrSamePath)

	// Simulate EXDEV on cross-bucket direct rename (Unix only; Windows uses ERROR_NOT_SAME_DEVICE).
	exdevTriggered := false
	if runtime.GOOS != "windows" {
		evalRoot1, err := filepath.EvalSymlinks(root1)
		require.NoError(t, err)
		evalRoot2, err := filepath.EvalSymlinks(b2.Location)
		require.NoError(t, err)
		origRename := renameFile
		t.Cleanup(func() { renameFile = origRename })
		renameFile = func(oldpath, newpath string) error {
			if strings.HasPrefix(oldpath, evalRoot1) && strings.HasPrefix(newpath, evalRoot2) {
				exdevTriggered = true
				return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
			}
			return origRename(oldpath, newpath)
		}
	}

	// Move directory tree across buckets to bucket2 root.
	require.NoError(t, tf.Move("/test/sub", "/test2"))
	if runtime.GOOS != "windows" {
		require.True(t, exdevTriggered)
	}
	movedDir, err := store.GetFile(b2.ID, "/sub")
	require.NoError(t, err)
	require.Equal(t, origDir.ID, movedDir.ID)
	movedFile, err := store.GetFile(b2.ID, "/sub/deep/doc.txt")
	require.NoError(t, err)
	require.Equal(t, origFile.ID, movedFile.ID)
	require.Equal(t, b2.ID, movedFile.BucketID)
	require.Equal(t, "/sub/deep", movedFile.Directory)

	_, err = os.Stat(filepath.Join(root1, "sub"))
	require.ErrorIs(t, err, os.ErrNotExist)
	got, err := os.ReadFile(filepath.Join(b2.Location, "sub", "deep", "doc.txt"))
	require.NoError(t, err)
	require.Equal(t, "cross-bucket-content", string(got))

	// Conflict check when destination already exists.
	require.NoError(t, tf.MkdirAll("/test/sub", 0o755))
	require.ErrorIs(t, tf.Move("/test/sub", "/test2"), os.ErrExist)
}

func TestStartMoveCrossDeviceProgressAndCancelCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulated EXDEV rename hook uses unix syscall.EXDEV")
	}
	tf, root1 := newTestFS(t)
	store := tf.(*fsDB).db
	b1, err := store.GetBucketByName("test")
	require.NoError(t, err)
	b2, err := store.GetBucketByName("test2")
	require.NoError(t, err)

	payload := bytes.Repeat([]byte("0123456789abcdef"), 64*1024) // 1 MiB
	f, err := tf.Create("/test/big.bin")
	require.NoError(t, err)
	_, err = f.Write(payload)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	orig, err := store.GetFile(b1.ID, "/big.bin")
	require.NoError(t, err)

	evalRoot1, err := filepath.EvalSymlinks(root1)
	require.NoError(t, err)
	evalRoot2, err := filepath.EvalSymlinks(b2.Location)
	require.NoError(t, err)
	origRename := renameFile
	t.Cleanup(func() { renameFile = origRename })
	renameFile = func(oldpath, newpath string) error {
		if strings.HasPrefix(oldpath, evalRoot1) && strings.HasPrefix(newpath, evalRoot2) {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
		}
		return origRename(oldpath, newpath)
	}

	mover := tf.(AsyncMover)

	// 1. Cancel during copying cleans up .tmp and leaves source & destination intact.
	pending, err := mover.StartMove("/test/big.bin", "/test2")
	require.NoError(t, err)
	require.NotNil(t, pending)
	require.Equal(t, int64(len(payload)), pending.BytesTotal)
	require.Equal(t, 1, pending.FilesTotal)

	ctx, cancel := context.WithCancel(context.Background())
	err = pending.Run(ctx, func(p MoveProgress) {
		if p.Phase == MovePhaseCopying {
			cancel()
		}
	})
	require.ErrorIs(t, err, context.Canceled)
	require.FileExists(t, filepath.Join(root1, "big.bin"))
	_, err = os.Stat(filepath.Join(b2.Location, "big.bin"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = store.GetFile(b1.ID, "/big.bin")
	require.NoError(t, err)
	_, err = store.GetFile(b2.ID, "/big.bin")
	require.Error(t, err)
	tmpEntries, err := os.ReadDir(filepath.Join(b2.Location, ".tmp"))
	require.NoError(t, err)
	require.Empty(t, tmpEntries, "cancelled cross-device move must clean up staging directory")

	// 2. Complete run reports copying -> committing and preserves file ID.
	pending, err = mover.StartMove("/test/big.bin", "/test2")
	require.NoError(t, err)
	require.NotNil(t, pending)

	var phases []MovePhase
	var lastProgress MoveProgress
	require.NoError(t, pending.Run(context.Background(), func(p MoveProgress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
		lastProgress = p
	}))
	require.Equal(t, []MovePhase{MovePhaseCopying, MovePhaseCommitting}, phases)
	require.Equal(t, int64(len(payload)), lastProgress.BytesCopied)
	require.Equal(t, 1, lastProgress.FilesCopied)

	moved, err := store.GetFile(b2.ID, "/big.bin")
	require.NoError(t, err)
	require.Equal(t, orig.ID, moved.ID)
	_, err = os.Stat(filepath.Join(root1, "big.bin"))
	require.ErrorIs(t, err, os.ErrNotExist)
	got, err := os.ReadFile(filepath.Join(b2.Location, "big.bin"))
	require.NoError(t, err)
	require.Equal(t, payload, got)
	tmpEntries, err = os.ReadDir(filepath.Join(b2.Location, ".tmp"))
	require.NoError(t, err)
	require.Empty(t, tmpEntries)
}
