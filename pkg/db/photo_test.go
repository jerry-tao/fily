package db

import (
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/dsoprea/go-exif/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSqliteDB_CreatePhoto(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file := &File{
		BucketID:  bucket.ID,
		Directory: "/",
		Name:      "test.jpg",
		Size:      8192,
		Path:      "/test.jpg",
	}
	assert.NoError(t, db.CreateFile(file))
	photo := &Photo{
		FileID:                &file.ID,
		ExposureTimeNumerator: 1, ExposureTimeDenominator: 170,
		Time: time.Now(),
		GPSInfo: (*GPSInfo)(&exif.GpsInfo{
			Timestamp: time.Now(),
		}),
		ExifTags: ExifTags{
			{
				TagId:   100,
				TagName: "makder",
			},
		},
	}
	assert.NoError(t, db.CreatePhoto(photo))
	p1, err := db.GetPhoto(photo.ID)
	assert.Nil(t, err)

	require.Equal(t, "1/170", p1.ExposureTime)
	require.EqualValues(t, 8192, p1.FileSize)

	p2, err := db.GetPhotoByFileID(file.ID)
	assert.Nil(t, err)
	assert.Equal(t, p1.ID, p2.ID)

	assert.Equal(t, p1.GPSInfo.Timestamp, p2.GPSInfo.Timestamp)
	assert.Equal(t, p1.ExifTags[0].TagId, p2.ExifTags[0].TagId)

	err = db.DeletePhoto(photo.ID)
	assert.Nil(t, err)
	_, err = db.GetPhoto(photo.ID)
	assert.NotNil(t, err)
}

func TestGetPhotoGroupReturnsGroupedItems(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	i := 10

	for _, city := range []string{"city1", "city2"} {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "/path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		err := db.CreateFile(file)
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now(),
			City:   city,
		}
		assert.NoError(t, db.CreatePhoto(photo))
		i++
	}

	for _, date := range []string{"2021-01-01", "2021-01-02", "2021-01-03"} {
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   d,
		}
		assert.NoError(t, db.CreatePhoto(photo))
		i++
	}

	items, err := db.GetPhotoGroup("city")
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	// include empty city
	if len(items) != 3 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
	items, err = db.GetPhotoGroup("date")
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	// include empty date
	if len(items) != 4 {
		t.Errorf("expected 3 items, got %d", len(items))
	}

	items, err = db.GetPhotoGroup("invalid")
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestListPhotosReturnsPhotosWithBucketID(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	for i := 0; i < 3; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now(),
		}
		assert.NoError(t, db.CreatePhoto(photo))
	}
	photos, count, err := db.ListPhotos(bucket.ID, 0, "", nil, PhotoTypePhoto, nil, 0, 10)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 3 {
		t.Errorf("expected 3 photos, got %d", count)
	}
	if len(photos) != 3 {
		t.Errorf("expected 3 photos, got %d", len(photos))
	}
}

func TestListPhotosReturnsPhotosWithAlbumID(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	album := &Album{
		Name: "Test Album",
	}
	err := db.CreateAlbum(album)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	for i := 0; i < 10; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now(),
		}
		assert.NoError(t, db.CreatePhoto(photo))
		if i%2 == 0 {
			err = db.AddToAlbum(album.ID, photo.ID)
			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		}
	}

	photos, count, err := db.ListPhotos(0, album.ID, "", nil, PhotoTypePhoto, nil, 0, 10)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 5 {
		t.Errorf("expected 3 photos, got %d", count)
	}
	if len(photos) != 5 {
		t.Errorf("expected 3 photos, got %d", len(photos))
	}
}

func TestListPhotosReturnsPhotosWithCity(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	city := "test_city"
	for i := 0; i < 2; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now(),
			City:   city,
		}
		assert.NoError(t, db.CreatePhoto(photo))
	}
	photos, count, err := db.ListPhotos(0, 0, city, nil, PhotoTypePhoto, nil, 0, 10)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 photos, got %d", count)
	}
	if len(photos) != 2 {
		t.Errorf("expected 2 photos, got %d", len(photos))
	}
}

func TestListPhotosReturnsPhotosWithinTimeRange(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	startTime := time.Now().Add(-24 * time.Hour).Unix()
	endTime := time.Now().Unix()
	timeRange := []int64{startTime, endTime}
	for i := 0; i < 3; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now().Add(time.Duration(-(i + 1)) * time.Hour),
		}
		assert.NoError(t, db.CreatePhoto(photo))
	}
	photos, count, err := db.ListPhotos(0, 0, "", timeRange, PhotoTypePhoto, nil, 0, 10)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 3 {
		t.Errorf("expected 3 photos, got %d", count)
	}
	if len(photos) != 3 {
		t.Errorf("expected 3 photos, got %d", len(photos))
	}
}

func TestDeleteFileRemovesPhotoIndex(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	for i := 0; i < 3; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now().Add(time.Duration(-(i + 1)) * time.Hour),
		}
		assert.NoError(t, db.CreatePhoto(photo))
		assert.NoError(t, db.DeleteFile(file.ID))
		p, err := db.GetPhoto(photo.ID)
		assert.Error(t, err, sql.ErrNoRows)
		assert.Nil(t, p)
	}

	photos, count, err := db.OutdatedPhotos(0, 0)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 0 {
		t.Errorf("expected no outdated photos, got %d", count)
	}
	if len(photos) != 0 {
		t.Errorf("expected no outdated photos, got %d", len(photos))
	}
}

func TestListPhotoFile(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	for i := 0; i < 3; i++ {
		file := &File{
			Directory: "/",
			BucketID:  bucket.ID,
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
	}
	files, count, err := db.ListPhotoFile(1, 0, 0)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 3 {
		t.Errorf("expected 3 photos, got %d", count)
	}
	if len(files) != 3 {
		t.Errorf("expected 3 photos, got %d", len(files))
	}
}

func TestListPhotosHandlesLivePhotos(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	live := true
	for i := 0; i < 2; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Live:   live,
		}
		assert.NoError(t, db.CreatePhoto(photo))
	}
	photos, count, err := db.ListPhotos(0, 0, "", nil, PhotoTypePhoto, &live, 0, 10)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 photos, got %d", count)
	}
	if len(photos) != 2 {
		t.Errorf("expected 2 photos, got %d", len(photos))
	}
}

func TestCreateAlbumSuccessfully(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	album := &Album{
		Name: "Test Album",
	}
	err := db.CreateAlbum(album)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if album.ID == 0 {
		t.Error("expected album ID to be set, got 0")
	}
	albums, err := db.ListAlbum()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if len(albums) != 1 {
		t.Errorf("expected 1 album, got %d", len(albums))
	}
	album.Name = "Updated Album"
	err = db.UpdateAlbum(album)

	albums, err = db.ListAlbum()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if len(albums) != 1 || albums[0].Name != "Updated Album" {
		t.Errorf("expected 1 album, got %d", len(albums))
	}

	err = db.DeleteAlbum(album.ID)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}

	albums, err = db.ListAlbum()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if len(albums) != 0 {
		t.Errorf("expected 0 album, got %d", len(albums))
	}
}

func TestGroupPhotoPagesMatchCountsAndCovers(t *testing.T) {
	database, err := Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	bucket := &Bucket{Name: "library", Location: t.TempDir()}
	require.NoError(t, database.CreateBucket(bucket))
	var ids []int
	for i, city := range []string{"", "", "Shanghai"} {
		file := &File{BucketID: bucket.ID, Name: fmt.Sprintf("%d.jpg", i), Path: fmt.Sprintf("/%d.jpg", i), Directory: "/"}
		require.NoError(t, database.CreateFile(file))
		photo := &Photo{FileID: &file.ID, City: city, Time: time.Date(2026, 12, 10, 14, 5, 0, 0, time.UTC)}
		require.NoError(t, database.CreatePhoto(photo))
		ids = append(ids, photo.ID)
	}
	reader := database.PhotosInBuckets([]int{bucket.ID})
	page, count, err := reader.ListPhotos(0, 0, "", nil, PhotoTypeAll, nil, 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.Len(t, page, 1)
	require.Equal(t, ids[1], page[0].ID)
	for _, kind := range []string{"city", "date"} {
		groups, err := reader.GetPhotoGroup(kind)
		require.NoError(t, err)
		for _, group := range groups {
			page, count, err := reader.ListGroupPhotos(kind, group.Key, 0, 0)
			require.NoError(t, err)
			require.EqualValues(t, group.Count, count)
			require.Len(t, page, group.Count)
			require.Equal(t, group.Cover.ID, page[len(page)-1].ID)
		}
	}
}
