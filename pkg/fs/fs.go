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

// touch will trigger a create event but no write event
// mkdir will trigger a create event but no write event
// mv will trigger a create event(new name) and a rename event(old name)
// big file will trigger a create->chmod->write*n->chmod event
// more to trash will trigger rename event(on mac)
// no sub dir support
// so watch the dir and check the file status may not a good idea

// func (b *Bucket) watch() {
// 	watcher, err := fsnotify.NewWatcher()
// 	if err != nil {
// 		log.Fatal(err)
// 	}
// 	defer watcher.Close()

// 	done := make(chan bool)
// 	go func() {
// 		for {
// 			select {
// 			case event, ok := <-watcher.Events:
// 				if !ok {
// 					return
// 				}
// 				fmt.Println("event:", event)
// 				fmt.Println("event.Op:", event.Op)

// 				if event.Op&fsnotify.Write == fsnotify.Write {
// 					fmt.Println("modified file:", event.Name)
// 				}
// 			case err, ok := <-watcher.Errors:
// 				if !ok {
// 					return
// 				}
// 				log.Println("error:", err)
// 			}
// 		}
// 	}()

// 	err = watcher.Add("/path/to/directory")
// 	if err != nil {
// 		log.Fatal(err)
// 	}
// 	<-done
// 	return
// }
