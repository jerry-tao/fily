//go:build !windows

package media

import (
	"fmt"
	"os"
	"syscall"
)

func directoryID(f *os.File) (string, error) {
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	stat := st.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
