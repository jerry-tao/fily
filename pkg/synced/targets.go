package synced

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ResolveDirectory resolves the existing prefix as a backup can point to a directory that the
// first sync will create. This also handles paths below a symlinked mount.
func ResolveDirectory(path string) (string, error) {
	if path == "" {
		return "", errors.New("missing backup directory")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(dir)
		if err == nil {
			root, err := filepath.EvalSymlinks(dir)
			if err != nil {
				return "", err
			}
			info, err := os.Stat(root)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("请选择目录：%s", dir)
			}
			tail, err := filepath.Rel(dir, path)
			if err != nil {
				return "", err
			}
			return filepath.Join(root, tail), nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", err
		}
	}
}

func containsDirectory(parent, child string) bool {
	if rel, err := filepath.Rel(parent, child); err == nil && filepath.IsLocal(rel) {
		return true
	}
	// Some volumes accept more than one spelling of an existing directory.
	info, err := os.Stat(parent)
	if err != nil {
		return false
	}
	for dir := child; ; dir = filepath.Dir(dir) {
		if other, err := os.Stat(dir); err == nil && os.SameFile(info, other) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

// OverlappingDirectories also catches alternate spellings on the same volume.
func OverlappingDirectories(a, b string) bool {
	return containsDirectory(a, b) || containsDirectory(b, a)
}

// Validate every target before the first write, including CLI-only configurations.
func validateTargets(source string, targets []Target) error {
	root, err := ResolveDirectory(source)
	if err != nil {
		return err
	}
	used := []string{root}
	for _, target := range targets {
		if target.Version < -1 {
			return errors.New("invalid backup retention")
		}
		dir, err := ResolveDirectory(target.Location)
		if err != nil {
			return err
		}
		for _, other := range used {
			if OverlappingDirectories(dir, other) {
				return fmt.Errorf("overlapping backup directories: %s and %s", dir, other)
			}
		}
		used = append(used, dir)
	}
	return nil
}
