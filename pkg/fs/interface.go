package fs

import (
	"os"
	"path/filepath"
)

type FS interface {
	Walk(root string, walkFn filepath.WalkFunc) error
	Stat(path string) (os.FileInfo, error)
	Readdir(path string) ([]os.FileInfo, error)
	// AppendWalkFn(bucket string, walkFn filepath.WalkFunc)
}
