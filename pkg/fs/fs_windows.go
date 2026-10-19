//go:build windows

package fs

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jerry-tao/fily/pkg/log"
	"github.com/shirou/gopsutil/v4/disk"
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
	cmd := exec.Command("attrib", "+h", path)
	if err := cmd.Run(); err != nil {
		log.Error("create hidden fold fail", err)
	}
	return nil
}
