package fs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"

	"github.com/jerry-tao/fily/pkg/db"
)

// Stage an edit outside the indexed tree, on the same volume as the bucket.
func StageEdit(b *db.Bucket, ext string) (*os.File, error) {
	if err := CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return nil, err
	}
	d := dbb{bucket: b}
	if err := d.makeSureTmpDirExist(); err != nil {
		return nil, err
	}
	info, err := os.Lstat(d.TmpDir())
	if err != nil || !info.IsDir() {
		return nil, ErrInvalidPath
	}
	return os.CreateTemp(d.TmpDir(), "music-*"+ext)
}

// PublishEdit serializes the final compare and rename with uploads, moves and
// indexing. Never fall back to truncating the destination or copying across volumes.
func PublishEdit(ctx context.Context, b *db.Bucket, target string, expected os.FileInfo, checksum []byte, staged string, check func() error) error {
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return err
	}
	actual, err := filepath.EvalSymlinks(target)
	if err != nil || actual != target {
		return ErrFileChanging
	}
	sum, err := HashFileVersion(target, expected)
	if err != nil {
		return err
	}
	if !bytes.Equal(sum, checksum) {
		return ErrFileChanging
	}
	if err := check(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckFileVersion(target, expected); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	treeRevision.Add(1)
	return nil
}

// PublishNewEdit atomically creates a new file that did not exist when staging began.
func PublishNewEdit(ctx context.Context, b *db.Bucket, target string, staged string, check func() error) error {
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return err
	}
	dir := filepath.Dir(target)
	actualDir, err := filepath.EvalSymlinks(dir)
	if err != nil || actualDir != dir {
		return ErrFileChanging
	}
	if _, err := os.Lstat(target); err == nil {
		return ErrFileChanging
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	treeRevision.Add(1)
	return nil
}
