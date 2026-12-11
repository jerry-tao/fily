//go:build !windows

package fs

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jerry-tao/fily/pkg/log"
)

func IsHidden(name string) bool {
	// what about windows?
	base := filepath.Base(name)

	return strings.HasPrefix(base, ".")
}

func ValidatePath(path string) (string, error) {
	if path == "" {
		path = "/"
	}

	if !filepath.IsAbs(path) {
		return "", ErrInvalidPath
	}

	return filepath.Clean(path), nil
}

// should not use it
func Dirs(path string) ([]Dir, error) {
	if path == "" {
		path = "/"
	}

	dirs, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var res []Dir
	if path == "/" {
		res = append(res, Dir{
			Name: "/",
			Path: "/",
		})
	}

	for _, dir := range dirs {
		if dir.IsDir() && !IsHidden(dir.Name()) {
			more, _ := os.ReadDir(filepath.Join(path, dir.Name()))

			var leaf bool

			for _, m := range more {
				if m.IsDir() {
					leaf = true
				}
			}

			res = append(res, Dir{
				Name: dir.Name(),
				Path: filepath.Join(path, dir.Name()),
				More: leaf,
			})
		}
	}

	return res, nil
}

func CopyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		log.Errorf("Failed to open source file: %v", err)
		return err
	}

	defer srcFile.Close()

	dstFile, err := os.Create(dst)
	if err != nil {
		log.Errorf("Failed to create destination file: %v", err)
		return err
	}

	defer dstFile.Close()

	if _, err = io.Copy(dstFile, srcFile); err != nil {
		log.Errorf("Failed to copy file: %v", err)
		return err
	}

	srcStat, err := srcFile.Stat()
	if err != nil {
		log.Errorf("Failed to get file stat: %v", err)
		return err
	}

	return dstFile.Chmod(srcStat.Mode())
}

func MakeHidden(path string) error {
	return nil
}

func openStableFile(filename string) (*os.File, error) {
	return os.Open(filename)
}
