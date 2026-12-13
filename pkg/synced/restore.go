package synced

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (item IndexItem) restorePath() (string, error) {
	rel, err := filepath.Localize(item.Path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", fmt.Errorf("invalid backup path %q", item.Path)
	}
	if !item.IsDir && !validObject(item.Target) {
		return "", fmt.Errorf("invalid backup object for %q", item.Path)
	}
	return rel, nil
}

func (item IndexItem) verify(meta *Metadata) error {
	if meta.Object != item.Target || meta.Path != item.Path || meta.Size != item.Size || meta.Checksum != item.Checksum {
		return fmt.Errorf("authenticated file does not match index entry %q", item.Path)
	}
	return nil
}

var ErrInvalidZIPPath = errors.New("invalid ZIP path")

// RestoreItem checks the authenticated object against its entry in the index.
// The destination must remain private until verification completes.
func (s *Service) RestoreItem(backup string, item IndexItem, dst io.Writer) (*Metadata, error) {
	if item.IsDir {
		return nil, errors.New("cannot restore a directory as a file")
	}
	if _, err := item.restorePath(); err != nil {
		return nil, err
	}
	meta, err := s.DecryptTo(filepath.Join(backup, item.Target), dst)
	if err != nil {
		return nil, err
	}
	if err := item.verify(meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// RestoreZIP stages the verified snapshot directly in a ZIP, without a second
// plaintext copy. The caller must not publish the archive until this succeeds.
func (s *Service) RestoreZIP(backup string, dst io.Writer) (int, error) {
	index, err := s.ReadIndex(backup)
	if err != nil {
		return 0, err
	}
	archive := zip.NewWriter(dst)
	files := 0
	for _, item := range index.Items {
		if _, err := item.restorePath(); err != nil {
			return 0, err
		}
		// ZIPs may be extracted on Windows even when created on Unix.
		if strings.ContainsRune(item.Path, '\\') || (len(item.Path) > 1 && item.Path[1] == ':') {
			return 0, fmt.Errorf("%w: %q", ErrInvalidZIPPath, item.Path)
		}
		header := &zip.FileHeader{Name: item.Path, Method: zip.Store, Modified: item.ModTime}
		if item.IsDir {
			header.Name += "/"
		}
		w, err := archive.CreateHeader(header)
		if err != nil {
			return 0, err
		}
		if item.IsDir {
			continue
		}
		if _, err := s.RestoreItem(backup, item, w); err != nil {
			return 0, err
		}
		files++
	}
	return files, archive.Close()
}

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

	// Reserve names on the actual destination volume. Case folding and Unicode
	// normalization can otherwise merge distinct names from the source.
	dirs := map[string]bool{".": true}
	var mkdir func(string) error
	mkdir = func(rel string) error {
		if dirs[rel] {
			return nil
		}
		if err := mkdir(filepath.Dir(rel)); err != nil {
			return err
		}
		if err := os.Mkdir(filepath.Join(stage, rel), 0700); err != nil {
			return fmt.Errorf("restore directory %q: %w", rel, err)
		}
		dirs[rel] = true
		return nil
	}
	for _, item := range index.Items {
		rel, err := item.restorePath()
		if err != nil {
			return nil, err
		}
		if item.IsDir {
			if err := mkdir(rel); err != nil {
				return nil, err
			}
			continue
		}
		if err := mkdir(filepath.Dir(rel)); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(filepath.Join(stage, rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, fmt.Errorf("restore file %q: %w", rel, err)
		}
		_, err = s.RestoreItem(backup, item, f)
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, fmt.Errorf("verify %q: %w", item.Path, err)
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
