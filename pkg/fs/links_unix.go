//go:build !windows

package fs

import (
	"os"
	"syscall"
)

func SingleLink(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
