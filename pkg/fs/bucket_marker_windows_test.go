package fs

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMarkerExcludedAfterWindowsHiddenAttributeIsCleared(t *testing.T) {
	root := t.TempDir()
	id, err := BindBucketMarker(root, "")
	require.NoError(t, err)
	file := filepath.Join(root, BucketMarkerName)
	require.True(t, IsHidden(file))
	p, err := syscall.UTF16PtrFromString(file)
	require.NoError(t, err)
	attrs, err := syscall.GetFileAttributes(p)
	require.NoError(t, err)
	require.NoError(t, syscall.SetFileAttributes(p, attrs&^syscall.FILE_ATTRIBUTE_HIDDEN))
	var paths []string
	require.NoError(t, WalkBucketFiles(root, ".", &id, func(rel string, _ os.FileInfo) error {
		paths = append(paths, rel)
		return nil
	}))
	require.Equal(t, []string{"."}, paths)
}
