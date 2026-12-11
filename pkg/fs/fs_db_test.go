package fs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/assert"
)

var (
	tf FileSystem
	d  db.Database
)

func TestIndex(t *testing.T) {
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

func TestFsDB_WalkFile(t *testing.T) {
	os.MkdirAll("testdata/buckets/tb1/walk", os.ModePerm)
	var fw, fwf bool
	//w, err := filepath.Localize("/walk")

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
	os.MkdirAll("testdata/buckets/tb1/walk", os.ModePerm)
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
	path := "/test/nested/dir"

	err := tf.MkdirAll(path, 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	s, err := os.Stat(filepath.Join("testdata/buckets/tb1", "nested", "dir"))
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
	path := ""

	err := tf.MkdirAll(path, 0o755)
	pe := &os.PathError{}
	if err == nil || !errors.As(err, &pe) {
		t.Error("expected error for invalid path, got nil")
	}
}

func TestMkdirAllHandlesExistingDirectory(t *testing.T) {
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

	_, err = os.Stat(filepath.Join("testdata/buckets/tb1", "source.txt"))
	if err == nil {
		t.Error("source file not removed")
	}
	ss, err := os.Stat(filepath.Join("testdata/buckets/tb1/newdir", "source.txt"))
	if err != nil {
		t.Error(err)
	}
	if ss.Size() == 0 {
		t.Error("File not moved")
	}

	// Add assertions to verify the file was moved correctly
}

func TestMoveDirectoryToDirectory(t *testing.T) {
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

	_, err = os.Stat(path.Join("testdata/buckets/tb1", "dir"))
	if err == nil {
		t.Error("source file not removed")
	}
	ss, err := os.Stat(path.Join("testdata/buckets/tb1/newdir", "dir", "file.txt"))
	if err != nil {
		t.Error(err)
	}
	if ss.Size() == 0 {
		t.Error("File not moved")
	}
}

func TestMoveFileToNonExistentDirectory(t *testing.T) {
	source := "/source/file.txt"
	target := "/nonexistent/dir/file.txt"

	err := tf.Move(source, target)
	if err == nil {
		t.Error("expected error for moving file to non-existent directory, got nil")
	}
}

func TestMoveNonExistentFile(t *testing.T) {
	source := "/nonexistent/file.txt"
	target := "/target/file.txt"

	err := tf.Move(source, target)
	if err == nil {
		t.Error("expected error for moving non-existent file, got nil")
	}
}

func TestFsDB_Root(t *testing.T) {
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
	base := filepath.Join("testdata", t.Name())
	t.Log(base)
	defer os.RemoveAll(base)
	os.MkdirAll(base, os.ModePerm)
	os.MkdirAll(filepath.Join(base, "buckets", "tb"), os.ModePerm)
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
	err = database.CreateBucket(bucket)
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

func TestMain(m *testing.M) {
	var err error
	// TODO does this run on Windows?
	os.MkdirAll("testdata/buckets", os.ModePerm)
	os.MkdirAll("testdata/buckets/tb1", os.ModePerm)
	os.MkdirAll("testdata/buckets/tb2", os.ModePerm)
	d, err = db.Initialize(":memory:")

	path, err := filepath.Abs("testdata/buckets/tb1")
	path2, err := filepath.Abs("testdata/buckets/tb2")
	defer os.RemoveAll("testdata")
	if err != nil {
		os.RemoveAll("testdata")
		fmt.Println("exit here", err)
		os.Exit(1)
	}
	for _, b := range []db.Bucket{{Name: "test", Location: path}, {Name: "test2", Location: path2}} {
		b.MarkerID, err = BindBucketMarker(b.Location, "")
		if err == nil {
			err = d.CreateBucket(&b)
		}
		if err != nil {
			panic(err)
		}
	}
	tf = NewFSWithHashPolicy(d, func() bool { return true })
	time.Sleep(1 * time.Second)
	m.Run()
}

func TestRenameHandlesValidSourceAndTarget(t *testing.T) {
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
	source := "/test/nonexistent.txt"
	target := "/test/target.txt"
	err := tf.Rename(source, target)
	assert.Error(t, err)
}

func TestRenameHandlesExistingTargetFile(t *testing.T) {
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
	source := ""
	target := "/test/target.txt"
	err := tf.Rename(source, target)
	assert.Error(t, err)
}

func TestRenameHandlesInvalidTargetPath(t *testing.T) {
	source := "/test/source.txt"
	target := ""
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.Rename(source, target)
	assert.Error(t, err)
}

func TestMkdirCreatesDirectory(t *testing.T) {
	path := "/test/dir"
	err := tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
	s, err := tf.Stat(path)
	assert.NoError(t, err)
	assert.True(t, s.IsDir())
}

func TestMkdirHandlesExistingDirectory(t *testing.T) {
	path := "/test/existing/dir"
	err := tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
	err = tf.Mkdir(path, 0o755)
	assert.NoError(t, err)
}

func TestMkdirHandlesInvalidPath(t *testing.T) {
	path := ""
	err := tf.Mkdir(path, 0o755)
	assert.Error(t, err)
}

func TestIndexBucketIndexesBucket(t *testing.T) {
	bucket := "test"
	err := tf.IndexBucket(bucket)
	assert.NoError(t, err)
}

func TestIndexBucketHandlesNonExistentBucket(t *testing.T) {
	bucket := "nonexistent"
	err := tf.IndexBucket(bucket)
	assert.Error(t, err)
}

func TestCopyHandlesValidSourceAndTarget(t *testing.T) {
	source := "/test/source.txt"
	target := "/test/target.txt"
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.Copy(source, target)
	assert.NoError(t, err)
	_, err = tf.Stat(target)
	assert.NoError(t, err)
}

func TestCopyHandlesNonExistentSource(t *testing.T) {
	source := "/test/nonexistent.txt"
	target := "/test/target.txt"
	err := tf.Copy(source, target)
	assert.Error(t, err)
}

func TestCopyHandlesExistingTargetFile(t *testing.T) {
	source := "/test/source.txt"
	target := "/test/target.txt"
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	targetFile, err := tf.Create(target)
	assert.NoError(t, err)
	targetFile.Close()
	err = tf.Copy(source, target)
	assert.NoError(t, err)
	_, err = tf.Stat(target)
	assert.NoError(t, err)
}

// TODO copy to dir
//func TestCopyHandlesExistingTargetDirectory(t *testing.T) {
//	source := "/test/source.txt"
//	target := "/test/target"
//	soureFile, err := tf.Create(source)
//	assert.NoError(t, err)
//	soureFile.Close()
//	err = tf.MkdirAll(target, 0o755)
//	assert.NoError(t, err)
//	err = tf.Copy(source, target)
//	assert.NoError(t, err)
//	_, err = tf.Stat(filepath.Join(target, "source.txt"))
//	assert.NoError(t, err)
//}

func TestCopyHandlesInvalidSourcePath(t *testing.T) {
	source := ""
	target := "/test/target.txt"
	err := tf.Copy(source, target)
	assert.Error(t, err)
}

func TestCopyHandlesInvalidTargetPath(t *testing.T) {
	source := "/test/source.txt"
	target := ""
	sourceFile, err := tf.Create(source)
	assert.NoError(t, err)
	sourceFile.Close()
	err = tf.Copy(source, target)
	assert.Error(t, err)
}
