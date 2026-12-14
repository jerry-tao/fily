package audit

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type FileInfo struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Only expose the current file and the timestamped files produced by lumberjack.
// Other logs and subdirectories under logs/ are private to the service.
func validName(name string) bool {
	if name == "audit.log" {
		return true
	}
	const layout = "audit-2006-01-02T15-04-05.000.log"
	stamp, err := time.Parse(layout, name)
	return err == nil && stamp.Format(layout) == name
}

func logDir(root string) (string, error) {
	dir := filepath.Join(root, "logs")
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", os.ErrNotExist
	}
	return dir, nil
}

func List(root string) ([]FileInfo, error) {
	files := []FileInfo{}
	dir, err := logDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !validName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) { // Pruned during rotation.
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			files = append(files, FileInfo{entry.Name(), info.Size(), info.ModTime().UTC()})
		}
	}
	// ReadDir sorts by name. In descending order audit.log precedes audit-<time>.log.
	slices.Reverse(files)
	return files, nil
}

func Open(root, name string) (*os.File, error) {
	if !validName(name) {
		return nil, os.ErrNotExist
	}
	dir, err := logDir(root)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		f.Close()
		return nil, os.ErrNotExist
	}
	return f, nil
}
