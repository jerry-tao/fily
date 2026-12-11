package db

import (
	"path"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPhotoFoldersStayWithinSourceAndDirectory(t *testing.T) {
	database, err := Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	makeBucket := func(name string) int {
		t.Helper()
		bucket := &Bucket{Name: name, Location: t.TempDir()}
		require.NoError(t, database.CreateBucket(bucket))
		return bucket.ID
	}
	add := func(bucket int, filePath string, isDir bool) {
		t.Helper()
		file := &File{BucketID: bucket, Path: filePath, Name: path.Base(filePath), Directory: path.Dir(filePath), IsDir: isDir}
		require.NoError(t, database.CreateFile(file))
		if !isDir {
			require.NoError(t, database.CreatePhoto(&Photo{FileID: &file.ID}))
		}
	}

	first, second, empty := makeBucket("Photos"), makeBucket("Phone"), makeBucket("Empty")
	const dir = "/2023/10%_"
	add(first, "/", true)
	add(first, "/cover.jpg", false)
	add(first, "/empty", true)
	add(first, dir+"/same.jpg", false)
	add(first, dir+"/clip.mov", false)
	add(first, dir+"/child/same.jpg", false)
	add(first, "/2023/1001/same.jpg", false)
	add(second, dir+"/same.jpg", false)
	library := database.PhotosInBuckets([]int{first, empty})
	folders, err := library.ListPhotoFolders()
	require.NoError(t, err)
	require.ElementsMatch(t, []PhotoFolder{
		{first, "Photos", "/", 1}, {first, "Photos", "/empty", 0},
		{first, "Photos", dir, 2}, {first, "Photos", dir + "/child", 1},
		{first, "Photos", "/2023/1001", 1}, {empty, "Empty", "/", 0},
	}, folders)
	for i := 0; i < 2; i++ {
		page, total, err := library.ListFolderPhotos(first, dir, uint64(i), 1)
		require.NoError(t, err)
		require.EqualValues(t, 2, total)
		require.Len(t, page, 1)
		require.Equal(t, first, page[0].BucketID)
		require.Equal(t, []string{dir + "/clip.mov", dir + "/same.jpg"}[i], page[0].FilePath)
	}
	page, total, err := library.ListFolderPhotos(second, dir, 0, 0)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, page)
}
