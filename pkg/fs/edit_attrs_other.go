//go:build !darwin && !linux

package fs

import "os"

func CopyEditAttributes(_ string, expected os.FileInfo, dst *os.File) error {
	return dst.Chmod(expected.Mode().Perm())
}
