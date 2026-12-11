package db

import (
	"database/sql"
	"path"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPhotoSourceVisibilityAndDeletion(t *testing.T) {
	database, err := Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	addPhoto := func(name string) (*Bucket, *File, *Photo) {
		t.Helper()
		bucket := &Bucket{Name: name, Location: t.TempDir()}
		require.NoError(t, database.CreateBucket(bucket))
		file := &File{BucketID: bucket.ID, Directory: "/", Path: "/photo.png", Name: "photo.png"}
		require.NoError(t, database.CreateFile(file))
		photo := &Photo{FileID: &file.ID, City: "Shanghai", Time: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}
		require.NoError(t, database.CreatePhoto(photo))
		return bucket, file, photo
	}
	first, file, hidden := addPhoto("first")
	second, _, visible := addPhoto("second")
	album := &Album{Name: "family", CoverID: hidden.ID}
	face := &Face{Name: "person", CoverID: hidden.ID}
	require.NoError(t, database.CreateAlbum(album))
	require.NoError(t, database.CreateFace(face))
	for _, photo := range []*Photo{hidden, visible} {
		require.NoError(t, database.AddToAlbum(album.ID, photo.ID))
		require.NoError(t, database.CreateRecognition(&Recognition{FaceID: face.ID, PhotoID: photo.ID}))
	}
	require.NoError(t, database.CreateFaceDetect(hidden.ID))

	library := database.PhotosInBuckets([]int{second.ID})
	_, err = library.GetPhoto(hidden.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	for _, group := range []string{"city", "date"} {
		items, err := library.GetPhotoGroup(group)
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.Equal(t, 1, items[0].Count)
		require.Equal(t, visible.ID, items[0].Cover.ID)
	}
	members, total, err := library.ListPhotos(0, album.ID, "", nil, PhotoTypeAll, nil, 0, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, visible.ID, members[0].ID)
	albums, err := library.ListAlbum()
	require.NoError(t, err)
	require.Zero(t, albums[0].CoverID)
	faces, err := library.ListFaces(0)
	require.NoError(t, err)
	require.Len(t, faces, 1)
	require.Zero(t, faces[0].CoverID)
	recognitions, err := library.ListRecognize(face.ID)
	require.NoError(t, err)
	require.Len(t, recognitions, 1)
	require.Equal(t, visible.ID, recognitions[0].PhotoID)
	restored := database.PhotosInBuckets([]int{first.ID, second.ID})
	albums, err = restored.ListAlbum()
	require.NoError(t, err)
	require.Equal(t, hidden.ID, albums[0].CoverID)

	require.NoError(t, database.DeleteFile(file.ID))
	require.NoError(t, database.DeleteBucket(second.ID))
	for _, group := range []string{"city", "date"} {
		items, err := restored.GetPhotoGroup(group)
		require.NoError(t, err)
		require.NotNil(t, items)
		require.Empty(t, items)
	}
	conn := database.(*sqliteDB).db
	for _, table := range []string{"photos", "album_photo", "face_recognition", "face_detected"} {
		var count int
		require.NoError(t, conn.Get(&count, "SELECT count(*) FROM "+table))
		require.Zero(t, count, table)
	}
	for _, table := range []string{"albums", "faces"} {
		var cover int
		require.NoError(t, conn.Get(&cover, "SELECT cover_id FROM "+table))
		require.Zero(t, cover, table)
	}
}

func TestDeleteFileTreeKeepsSiblingPhotos(t *testing.T) {
	database, err := Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	bucket := &Bucket{Name: "library", Location: t.TempDir()}
	require.NoError(t, database.CreateBucket(bucket))
	for _, name := range []string{"/Trip_1/a.png", "/Trip_10/b.png", "/TripX1/c.png"} {
		file := &File{BucketID: bucket.ID, Path: name, Name: path.Base(name), Directory: path.Dir(name)}
		require.NoError(t, database.CreateFile(file))
		require.NoError(t, database.CreatePhoto(&Photo{FileID: &file.ID}))
	}
	require.NoError(t, database.DeleteFileTree(bucket.ID, "/Trip_1"))
	photos, count, err := database.ListPhotos(bucket.ID, 0, "", nil, PhotoTypeAll, nil, 0, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	require.Len(t, photos, 2)
	require.ElementsMatch(t, []string{"/Trip_10/b.png", "/TripX1/c.png"}, []string{photos[0].FilePath, photos[1].FilePath})
}
