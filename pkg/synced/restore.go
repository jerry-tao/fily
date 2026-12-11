package synced

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Restore authenticates the entire snapshot in a private staging directory
// before publishing any plaintext into the destination.
func (s *Service) Restore(backup, destination string) (*Index, error) {
	index, err := s.ReadIndex(backup)
	if err != nil {
		return nil, fmt.Errorf("read backup index: %w", err)
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(destination, ".fily-restore-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)

	for _, item := range index.Items {
		rel, err := filepath.Localize(item.Path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return nil, fmt.Errorf("invalid backup path %q", item.Path)
		}
		staged := filepath.Join(stage, rel)
		if item.IsDir {
			if err := os.MkdirAll(staged, 0o700); err != nil {
				return nil, err
			}
			continue
		}
		if !validObject(item.Target) {
			return nil, fmt.Errorf("invalid backup object for %q", item.Path)
		}
		if err := os.MkdirAll(filepath.Dir(staged), 0o700); err != nil {
			return nil, err
		}
		meta, _, err := s.DecryptCopy(filepath.Join(backup, item.Target), staged)
		if err != nil {
			return nil, fmt.Errorf("verify %q: %w", item.Path, err)
		}
		if meta.Object != item.Target || meta.Path != item.Path || meta.Size != item.Size || meta.Checksum != item.Checksum {
			return nil, fmt.Errorf("authenticated file does not match index entry %q", item.Path)
		}
	}
	err = filepath.WalkDir(stage, func(staged string, entry fs.DirEntry, err error) error {
		if err != nil || staged == stage {
			return err
		}
		rel, err := filepath.Rel(stage, staged)
		if err != nil {
			return err
		}
		dst := filepath.Join(destination, rel)
		if entry.IsDir() {
			err := os.Mkdir(dst, 0o755)
			if errors.Is(err, os.ErrExist) {
				info, statErr := os.Lstat(dst)
				if statErr != nil {
					return statErr
				}
				if info.IsDir() {
					return nil
				}
			}
			return err
		}
		return os.Rename(staged, dst)
	})
	if err != nil {
		return nil, err
	}
	return index, nil
}
