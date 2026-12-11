package fs

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// FileQuietPeriod separates the metadata walk from the second observation.
// All candidates in an indexing or backup batch share this wait.
const FileQuietPeriod = time.Second

var ErrFileChanging = errors.New("文件正在变化，请稍后重试")

// DeferredPaths are index entries that changed between observations.
type DeferredPaths []string

func (p DeferredPaths) Error() string {
	return fmt.Sprintf("%d 个文件正在写入，稍后重试", len(p))
}
func (p DeferredPaths) Unwrap() error { return ErrFileChanging }

func CheckFileVersion(filename string, expected os.FileInfo) error {
	current, err := os.Lstat(filename)
	if err != nil {
		return err
	}
	if !sameVersion(expected, current) {
		return fmt.Errorf("%w：%s", ErrFileChanging, filename)
	}
	return nil
}

func sameVersion(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// OpenFileVersion pins the observed regular file while it is being read.
func OpenFileVersion(filename string, expected os.FileInfo) (*os.File, error) {
	f, err := openStableFile(filename)
	if err != nil {
		return nil, err
	}
	current, err := f.Stat()
	if err == nil && !sameVersion(expected, current) {
		err = fmt.Errorf("%w：%s", ErrFileChanging, filename)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
