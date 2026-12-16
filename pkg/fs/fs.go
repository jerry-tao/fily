//go:build !windows

package fs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

func MakeHidden(path string) error {
	return nil
}

func openStableFile(filename string) (*os.File, error) {
	return os.Open(filename)
}

func isCrossDeviceError(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}
