package fs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestLazyHashesWithExistingIndex(t *testing.T) {
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	b := &db.Bucket{Name: "docs", Location: t.TempDir()}
	b.MarkerID, err = BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(b))
	put := func(name string, data []byte) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(b.Location, name), data, 0600))
	}
	row := func(name string) *db.File {
		t.Helper()
		f, err := store.GetFile(b.ID, "/"+name)
		require.NoError(t, err)
		return f
	}
	// Seed an old fully hashed file before switching this library to lazy mode.
	full := true
	index := NewFSWithHashPolicy(store, func() bool { return full })
	base := bytes.Repeat([]byte{1}, 8*sampleBlock)
	put("original", base)
	require.NoError(t, index.IndexBucket(b.Name))
	old := row("original")
	require.Len(t, old.Checksum, 8)
	full = false
	put("copy", base)
	diff := bytes.Clone(base)
	diff[sampleBlock+1]++ // Identical first, middle and last blocks.
	put("different-between-samples", diff)
	put("different-sample", bytes.Repeat([]byte{2}, len(base)))
	put("unique", []byte("unique"))
	require.NoError(t, index.IndexBucket(b.Name))
	require.Equal(t, old.Checksum, row("original").Checksum)
	for _, name := range []string{"copy", "different-between-samples", "different-sample", "unique"} {
		require.Empty(t, row(name).Checksum)
	}

	require.NoError(t, ScanDuplicates(store))
	require.Equal(t, old.Checksum, row("copy").Checksum)
	require.Len(t, row("different-between-samples").Checksum, 8)
	require.NotEqual(t, old.Checksum, row("different-between-samples").Checksum)
	require.Empty(t, row("different-sample").Checksum)
	require.Empty(t, row("unique").Checksum)
	notices, err := store.RecentNotifications()
	require.NoError(t, err)
	report, err := store.Duplicates().Report(notices[0].ID)
	require.NoError(t, err)
	require.Len(t, report.Groups, 1)
	require.Len(t, report.Groups[0].Files, 2)
	require.Equal(t, old.ID, report.Groups[0].Files[0].ID)
	require.Equal(t, "/copy", report.Groups[0].Files[1].Path)
	for _, testFile := range []string{"different-sample", "copy"} {
		// A same-size edit invalidates both the sampled and full digest, independently.
		put(testFile, base)
		stamp := time.Unix(1620000000, 0)
		name := filepath.Join(b.Location, testFile)
		require.NoError(t, os.Chtimes(name, stamp, stamp))
	}
	require.NoError(t, index.IndexBucket(b.Name))
	require.Empty(t, row("copy").Checksum)
	require.NoError(t, ScanDuplicates(store))
	require.Equal(t, old.Checksum, row("different-sample").Checksum)
	require.Equal(t, old.Checksum, row("copy").Checksum)
	full = true
	require.NoError(t, index.IndexBucket(b.Name))
	require.Len(t, row("unique").Checksum, 8)
	full = false
	require.NoError(t, index.IndexBucket(b.Name))
	require.Len(t, row("unique").Checksum, 8)
	require.Equal(t, old.ID, row("original").ID)
}
