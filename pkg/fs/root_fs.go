package fs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// OpenBucketRoot opens a Go 1.24 os.Root handle confined to the bucket's
// resolved root directory. All operations performed through the returned Root
// are enforced by the OS/stdlib against ".." traversal and symlink/junction
// escapes outside the bucket.
func OpenBucketRoot(location string) (*os.Root, error) {
	resolved, err := filepath.EvalSymlinks(location)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(resolved)
}

func cleanBucketRelPath(rel string) (string, error) {
	cleaned := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"))
	trimmed := strings.TrimPrefix(cleaned, "/")
	if trimmed == "" || trimmed == "." {
		return ".", nil
	}
	local, err := filepath.Localize(trimmed)
	if err != nil || !filepath.IsLocal(local) {
		return "", fmt.Errorf("%w: %s", ErrInvalidPath, rel)
	}
	return local, nil
}

// OpenInBucket opens relPath inside bucket location through an os.Root handle.
func OpenInBucket(location, relPath string) (*os.File, error) {
	root, err := OpenBucketRoot(location)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	local, err := cleanBucketRelPath(relPath)
	if err != nil {
		return nil, err
	}
	return root.Open(local)
}

// StatInBucket stats relPath inside bucket location through an os.Root handle.
func StatInBucket(location, relPath string) (os.FileInfo, error) {
	root, err := OpenBucketRoot(location)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	local, err := cleanBucketRelPath(relPath)
	if err != nil {
		return nil, err
	}
	return root.Stat(local)
}

// LstatInBucket lstats relPath inside bucket location through an os.Root handle.
func LstatInBucket(location, relPath string) (os.FileInfo, error) {
	root, err := OpenBucketRoot(location)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	local, err := cleanBucketRelPath(relPath)
	if err != nil {
		return nil, err
	}
	return root.Lstat(local)
}

// MkdirAllInBucket creates relPath and any missing parents strictly inside
// bucket location using os.Root, preventing symlink-redirected creation outside
// the bucket.
func MkdirAllInBucket(location, relPath string, perm os.FileMode) error {
	root, err := OpenBucketRoot(location)
	if err != nil {
		return err
	}
	defer root.Close()
	local, err := cleanBucketRelPath(relPath)
	if err != nil {
		return err
	}
	if local == "." {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(local), "/")
	cur := ""
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		info, err := root.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return &os.PathError{Op: "mkdir", Path: cur, Err: os.ErrExist}
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(cur, perm); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return nil
}

// RemoveAllInBucket removes relPath and any children strictly inside bucket
// location using os.Root. It refuses to remove the bucket root itself and
// unlinks symlinks without descending into their targets.
func RemoveAllInBucket(location, relPath string) error {
	root, err := OpenBucketRoot(location)
	if err != nil {
		return err
	}
	defer root.Close()
	local, err := cleanBucketRelPath(relPath)
	if err != nil {
		return err
	}
	if local == "." {
		return os.ErrPermission
	}
	return removeAllInRoot(root, local)
}

func removeAllInRoot(root *os.Root, rel string) error {
	info, err := root.Lstat(rel)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Do not follow symlinks; unlink them directly.
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		err = root.Remove(rel)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	dir, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	names, readErr := dir.Readdirnames(-1)
	closeErr := dir.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	for _, name := range names {
		if err := removeAllInRoot(root, filepath.Join(rel, name)); err != nil {
			return err
		}
	}
	err = root.Remove(rel)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// HashInBucket hashes relPath inside bucket location using an os.Root handle.
func HashInBucket(location, relPath string) ([]byte, error) {
	f, err := OpenInBucket(location, relPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return XXHash(f)
}

// VerifyPathInBucket resolves symlinks and verifies that targetPath stays
// strictly within bucket location. Intended for external subprocesses (such as
// ffmpeg/vips) that require a filesystem path string rather than an *os.File.
func VerifyPathInBucket(location, targetPath string) (string, error) {
	root, err := filepath.EvalSymlinks(location)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(targetPath)
	if err != nil {
		return "", err
	}
	if !pathWithin(root, resolved) {
		return "", ErrPathNotAllowed
	}
	return resolved, nil
}
