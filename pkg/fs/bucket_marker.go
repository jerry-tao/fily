package fs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const BucketMarkerName = ".fily-bucket-id"

var ErrBucketOffline = errors.New("存储桶目录身份未确认，已暂停同步")
var ErrMarkerMissing = errors.New("缺少存储桶标记")
var ErrMarkerMismatch = errors.New("存储桶标记不匹配")

func IsBucketMarker(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && strings.EqualFold(rel, BucketMarkerName)
}

// IsBucketStagingPath covers the private upload tree even before Windows has
// applied its hidden attribute.
func IsBucketStagingPath(rel string) bool {
	top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	return strings.EqualFold(top, ".tmp")
}

func ReadBucketMarker(root string) (string, error) {
	path := filepath.Join(root, BucketMarkerName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// A missing mount and a missing marker on an accessible directory have
		// different recovery actions. Binding must never create the root.
		dir, statErr := os.Stat(root)
		if statErr == nil && dir.IsDir() {
			return "", ErrMarkerMissing
		}
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", ErrMarkerMismatch
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 34))
	if err != nil {
		return "", err
	}
	id := strings.TrimSuffix(string(data), "\n")
	if len(id) != 32 {
		return "", ErrMarkerMismatch
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", ErrMarkerMismatch
	}
	return id, nil
}

func CheckBucketMarker(root, expected string) error {
	id, err := ReadBucketMarker(root)
	if err == nil && id != expected {
		err = ErrMarkerMismatch
	}
	if err != nil {
		return fmt.Errorf("%w：%w", ErrBucketOffline, err)
	}
	return nil
}

// BindBucketMarker is called only when the user creates or explicitly binds
// a bucket. An existing marker is never overwritten. A new registration can
// reuse the identity left on disk by a previously removed registration.
func BindBucketMarker(root, expected string) (string, error) {
	id, err := ReadBucketMarker(root)
	if err == nil {
		if expected != "" && id != expected {
			return "", ErrMarkerMismatch
		}
		return id, MakeHidden(filepath.Join(root, BucketMarkerName))
	}
	if !errors.Is(err, ErrMarkerMissing) {
		return "", err
	}
	if expected == "" {
		var token [16]byte
		if _, err := rand.Read(token[:]); err != nil {
			return "", err
		}
		expected = hex.EncodeToString(token[:])
	}
	path := filepath.Join(root, BucketMarkerName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	created, err := f.Stat()
	if err == nil {
		err = MakeHidden(path)
	}
	if err == nil {
		_, err = io.WriteString(f, expected+"\n")
	}
	if err = errors.Join(err, f.Close()); err != nil {
		// Do not remove a marker on a different disk mounted during the write.
		if current, statErr := os.Lstat(path); statErr == nil && os.SameFile(created, current) {
			err = errors.Join(err, os.Remove(path))
		}
		return "", err
	}
	return expected, CheckBucketMarker(root, expected)
}

// WalkBucketFiles follows the configured root if it is a symlink. A full
// managed scan must see the marker in the directory listing itself.
func WalkBucketFiles(root, start string, marker *string, visit func(string, os.FileInfo) error) error {
	if marker != nil {
		if err := CheckBucketMarker(root, *marker); err != nil {
			return err
		}
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	fullScan := filepath.Join(resolved, start) == resolved
	sawMarker := false
	err = filepath.Walk(filepath.Join(resolved, start), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(resolved, path)
		if err != nil {
			return err
		}
		if strings.EqualFold(rel, BucketMarkerName) {
			sawMarker = true
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if rel != "." && (IsHidden(path) || (marker != nil && IsBucketStagingPath(rel))) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return visit(rel, info)
	})
	if err != nil || marker == nil {
		return err
	}
	if fullScan && !sawMarker {
		return fmt.Errorf("%w：%w", ErrBucketOffline, ErrMarkerMissing)
	}
	return CheckBucketMarker(root, *marker)
}
