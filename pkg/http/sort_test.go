package http

import (
	"slices"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestCompareNaturalOrdering(t *testing.T) {
	items := []string{"12", "2", "11", "1", "3"}
	slices.SortFunc(items, compareNatural)
	require.Equal(t, []string{"1", "2", "3", "11", "12"}, items)

	mixed := []string{"file10.txt", "file2.txt", "File1.txt", "file20.txt", "file3.txt"}
	slices.SortFunc(mixed, compareNatural)
	require.Equal(t, []string{"File1.txt", "file2.txt", "file3.txt", "file10.txt", "file20.txt"}, mixed)

	// Equal numeric values keep a strict weak ordering and compare trailing text first.
	leadingZeros := []string{"01b", "1a", "01a", "1b", "001", "1", "01"}
	slices.SortFunc(leadingZeros, compareNatural)
	require.Equal(t, []string{"1", "01", "001", "1a", "01a", "1b", "01b"}, leadingZeros)

	// Huge numeric strings must not overflow int64.
	huge := []string{"item99999999999999999999999", "item99999999999999999999998", "item100000000000000000000000"}
	slices.SortFunc(huge, compareNatural)
	require.Equal(t, []string{
		"item99999999999999999999998",
		"item99999999999999999999999",
		"item100000000000000000000000",
	}, huge)
}

func TestFileByPathNaturalSortAndDirSizes(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	bucket := &db.Bucket{Name: "docs", Location: t.TempDir()}
	require.NoError(t, database.CreateBucket(bucket))

	entries := []*db.File{
		{BucketID: bucket.ID, Name: "/", Path: "/", Directory: "/", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Name: "11", Path: "/11", Directory: "/", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Name: "2", Path: "/2", Directory: "/", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Name: "1", Path: "/1", Directory: "/", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Name: "inside.bin", Path: "/2/inside.bin", Directory: "/2", Size: 250, IsDir: false},
		{BucketID: bucket.ID, Name: "12.txt", Path: "/12.txt", Directory: "/", Size: 10, IsDir: false},
		{BucketID: bucket.ID, Name: "2.txt", Path: "/2.txt", Directory: "/", Size: 20, IsDir: false},
		{BucketID: bucket.ID, Name: "1.txt", Path: "/1.txt", Directory: "/", Size: 30, IsDir: false},
		{BucketID: bucket.ID, Name: "11.txt", Path: "/11.txt", Directory: "/", Size: 40, IsDir: false},
	}
	for _, entry := range entries {
		require.NoError(t, database.CreateFile(entry))
	}

	api := NewAPIImpl(database)
	root, err := api.FileByPath(bucket.ID, "/")
	require.NoError(t, err)
	require.Equal(t, int64(350), root.Size)

	gotNames := make([]string, 0, len(root.Files))
	gotSizes := make(map[string]int64, len(root.Files))
	for _, f := range root.Files {
		gotNames = append(gotNames, f.Name)
		gotSizes[f.Name] = f.Size
	}
	require.Equal(t, []string{"1", "2", "11", "1.txt", "2.txt", "11.txt", "12.txt"}, gotNames)
	require.Equal(t, int64(0), gotSizes["1"])
	require.Equal(t, int64(250), gotSizes["2"])
	require.Equal(t, int64(0), gotSizes["11"])
}
