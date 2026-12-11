//go:build windows

package fs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jerry-tao/fily/pkg/log"
	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/windows"
)

func IsHidden(path string) bool {
	pointer, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attributes, err := syscall.GetFileAttributes(pointer)
	if err != nil {
		return false
	}
	return attributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

// ValidatePath validates the given filepath and returns the cleaned filepath.
func ValidatePath(p string) (string, error) {
	if p == "" {
		p = "/"
	}
	if !filepath.IsAbs(p) {
		return "", ErrInvalidPath
	}
	return filepath.Clean(p), nil
}

func Dirs(p string) ([]Dir, error) {
	var res []Dir
	if p == "/" {
		p = ""
	}
	if p == "" {
		partitions, err := disk.Partitions(true)
		if err != nil {
			return nil, err
		}
		for _, pa := range partitions {
			more, _ := os.ReadDir(pa.Mountpoint)
			res = append(res, Dir{
				Name: pa.Mountpoint,
				Path: pa.Mountpoint + "\\",
				More: len(more) > 0,
			})
		}
	} else {
		dirs, err := os.ReadDir(p)
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			if d.IsDir() && !IsHidden(filepath.Join(p, d.Name())) {
				more, _ := os.ReadDir(filepath.Join(p, d.Name()))
				var leaf bool
				for _, m := range more {
					if m.IsDir() {
						leaf = true
					}
				}
				res = append(res, Dir{
					Name: d.Name(),
					Path: filepath.Join(p, d.Name()),
					More: leaf,
				})
			}
		}
	}

	return res, nil
}

func CopyFile(src, dst string) error {
	var cmd *exec.Cmd
	cmd = exec.Command("cmd", "/c", "copy", src, dst)

	log.Println("copy", src, dst)

	// 执行复制命令
	if err := cmd.Run(); err != nil {
		log.Errorf("Failed to copy file: %v", err)
	}
	return nil
}

func MakeHidden(path string) error {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return err
	}
	return syscall.SetFileAttributes(p, attrs|syscall.FILE_ATTRIBUTE_HIDDEN)
}

// Omit FILE_SHARE_WRITE to detect an open writer even while a copy is paused.
func openStableFile(filename string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			err = errors.Join(ErrFileChanging, err)
		}
		return nil, &os.PathError{Op: "open", Path: filename, Err: err}
	}
	return os.NewFile(uintptr(handle), filename), nil
}
