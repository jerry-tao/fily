//go:build darwin || linux

package fs

import (
	"bytes"
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// A replacement inode should retain the source permissions and extended
// attributes (including Finder tags). Abort rather than silently lose them.
func CopyEditAttributes(name string, expected os.FileInfo, dst *os.File) error {
	src, err := OpenFileVersion(name, expected)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = unix.Access(name, unix.W_OK); err != nil {
		return err
	}
	info, err := dst.Stat()
	if err != nil {
		return err
	}
	from, to := expected.Sys().(*syscall.Stat_t), info.Sys().(*syscall.Stat_t)
	if from.Uid != to.Uid || from.Gid != to.Gid {
		if err = dst.Chown(int(from.Uid), int(from.Gid)); err != nil {
			return err
		}
	}
	if err = dst.Chmod(expected.Mode().Perm()); err != nil {
		return err
	}
	fromFD, toFD := int(src.Fd()), int(dst.Fd())
	keys := make([]byte, 65536)
	n, err := unix.Flistxattr(fromFD, keys)
	if errors.Is(err, unix.ENOTSUP) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, key := range bytes.Split(keys[:n], []byte{0}) {
		if len(key) == 0 {
			continue
		}
		name := string(key)
		size, e := unix.Fgetxattr(fromFD, name, nil)
		if e != nil {
			return e
		}
		if size > 32<<20 {
			return errors.New("扩展属性过大，无法保留原文件属性")
		}
		value := make([]byte, size)
		got, e := unix.Fgetxattr(fromFD, name, value)
		if e != nil {
			return e
		}
		if got != size {
			return ErrFileChanging
		}
		if e = unix.Fsetxattr(toFD, name, value, 0); e != nil {
			return e
		}
	}
	return nil
}
