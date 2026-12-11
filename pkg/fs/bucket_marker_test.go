package fs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBucketWalkRechecksMarkerAfterScan(t *testing.T) {
	root := t.TempDir()
	id, err := BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "sample"), nil, 0600))
	err = WalkBucketFiles(root, ".", &id, func(rel string, _ os.FileInfo) error {
		if rel == "sample" {
			return os.Remove(filepath.Join(root, BucketMarkerName))
		}
		return nil
	})
	require.ErrorIs(t, err, ErrBucketOffline)
	require.ErrorIs(t, err, ErrMarkerMissing)
}

func TestMarkerRejectsSymlink(t *testing.T) {
	root, foreign := t.TempDir(), t.TempDir()
	id, err := BindBucketMarker(foreign, "")
	require.NoError(t, err)
	if err := os.Symlink(filepath.Join(foreign, BucketMarkerName), filepath.Join(root, BucketMarkerName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.ErrorIs(t, CheckBucketMarker(root, id), ErrMarkerMismatch)
	_, err = BindBucketMarker(root, id)
	require.ErrorIs(t, err, ErrMarkerMismatch)
}
