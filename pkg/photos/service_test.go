package photos

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/jerry-tao/fily/internal/testmedia"
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/video"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (m *mockDB) IndexedSubtree(int, string) ([]*db.File, error) { panic("unexpected IndexedSubtree") }

func (m *mockDB) IndexedFiles(bucketID int) ([]*db.File, error) { panic("unexpected IndexedFiles") }

func (m *mockDB) SaveFileChecksum(file *db.File, sum []byte) error {
	panic("unexpected SaveFileChecksum")
}

func (m *mockDB) FileChecksums(int) (map[string]db.FileChecksum, error) {
	panic("unexpected FileChecksums")
}
func (m *mockDB) Duplicates() *db.DuplicateStore { panic("unexpected Duplicates") }
func (m *mockDB) Notify(title, content string, details ...db.NotificationDetail) {
	m.notifications = append(m.notifications, db.Notification{Title: title, Content: content, DetailCount: len(details)})
}
func (m *mockDB) NotificationDetails(int64) ([]db.NotificationDetail, error) {
	panic("unexpected NotificationDetails")
}
func (m *mockDB) RecentNotifications() ([]db.Notification, error) { return m.notifications, nil }
func (m *mockDB) AllNotifications() ([]db.Notification, error)    { return m.notifications, nil }
func (m *mockDB) FinishTask(run db.TaskRun, title string, details ...db.NotificationDetail) {
	m.runs = append(m.runs, run)
	if title != "" {
		m.Notify(title, run.Summary, details...)
	}
}
func (m *mockDB) RecentTaskRuns() ([]db.TaskRun, error) { return m.runs, nil }

type mockDB struct {
	runs             []db.TaskRun
	notifications    []db.Notification
	buckets          []*db.Bucket
	undetectedPhotos []*db.Photo
	files            []*db.File
	photoFiles       []*db.File
	photos           []*db.Photo
}

func (m *mockDB) ListGroupPhotos(group, key string, offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.ListPhotos(0, 0, "", nil, db.PhotoTypeAll, nil, offset, limit)
}

func (m *mockDB) PhotosInBuckets([]int) db.PhotoReader        { return m }
func (m *mockDB) ListPhotoFolders() ([]db.PhotoFolder, error) { panic("unexpected ListPhotoFolders") }
func (m *mockDB) ListFolderPhotos(int, string, uint64, uint64) ([]*db.Photo, int64, error) {
	panic("unexpected ListFolderPhotos")
}
func (m *mockDB) DeleteFileTree(int, string) error { panic("unexpected DeleteFileTree") }

func (m *mockDB) PublishFileTree(db.FileTreePath, *db.FileTreePath, []*db.File, func() error) error {
	panic("unexpected PublishFileTree")
}

func (m *mockDB) Close() error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) People() *db.PeopleStore    { panic("unexpected People call") }
func (m *mockDB) Music() *db.MusicStore      { panic("unexpected Music call") }
func (m *mockDB) Accounts() *db.AccountStore { panic("unexpected Accounts call") }

func (m *mockDB) Debug() db.Database {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) AddToAlbum(albumID int, photoID int) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) GetPhotoGroup(group string) ([]db.TypeItem, error) {
	return make([]db.TypeItem, 0), nil
}

func (m *mockDB) CreateBucket(bucket *db.Bucket) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) RegisterBucket(*db.Bucket, func(string) error) error {
	panic("unexpected bucket registration")
}

func (m *mockDB) GetBucketConfig(id int) (*db.Bucket, error) {
	return m.GetBucket(id)
}

func (m *mockDB) GetBucket(id int) (*db.Bucket, error) {
	for _, b := range m.buckets {
		if b.ID == id {
			return b, nil
		}
	}
	return nil, errors.New("bucket not found")
}

func (m *mockDB) GetBucketByName(name string) (*db.Bucket, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) ListBucket() ([]*db.Bucket, error) {
	return m.buckets, nil
}

func (m *mockDB) UpdateBucket(bucket *db.Bucket) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) DeleteBucket(id int) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) StoreUploadedFile(file *db.File, publish func() error) error {
	return publish()
}

func (m *mockDB) CreateFile(file *db.File) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) GetFile(bucket int, path string) (*db.File, error) {
	for _, f := range m.files {
		if f.BucketID == bucket && f.Path == path {
			return f, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (m *mockDB) GetFileByID(id int) (*db.File, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) UpdateFile(file *db.File) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) ListFile(bucket int, dir, prefix string, offset, limit uint64) ([]*db.File, int64, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) DeleteFile(id int) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) SearchFiles(context.Context, db.FileSearch) (db.FileSearchPage, error) {
	panic("unexpected SearchFiles")
}

func (m *mockDB) RecordFileEvents(...db.FileEvent) error { return nil }

func (m *mockDB) ListFileEvents(context.Context, db.FileEventQuery) (db.FileEventPage, error) {
	panic("unexpected ListFileEvents")
}

func (m *mockDB) PruneFileEvents(int, time.Duration) (int64, error) {
	panic("unexpected PruneFileEvents")
}

func (m *mockDB) SearchFile(key, ext string) ([]*db.File, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) CreatePhoto(photo *db.Photo) error {
	m.photos = append(m.photos, photo)
	return nil
}

func (m *mockDB) UpdatePhoto(photo *db.Photo) error {
	// TODO implement me
	panic("implement me")
}

// TODO empty should return [] or nil
func (m *mockDB) ListPhotos(bucketID int, albumID int, city string, timeRange []int64, photoType db.PhotoType, live *bool, offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.photos, int64(len(m.photos)), nil
}

func (m *mockDB) OutdatedPhotos(offset, limit uint64) ([]db.ID, int64, error) {
	return nil, 0, nil
}

func (m *mockDB) GetPhoto(id int) (*db.Photo, error) {
	for _, p := range m.photos {
		if p.ID == id {
			// todo mock join is pain
			if len(m.buckets) > 0 {
				p.BucketLocation = m.buckets[0].Location
				p.BucketMarkerID = m.buckets[0].MarkerID
			}

			return p, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (m *mockDB) DeletePhoto(id int) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockDB) GetPhotoByFileID(id int) (*db.Photo, error) {
	return nil, sql.ErrNoRows
}

func (m *mockDB) ListPhotoFile(b int, offset, limit uint64) ([]*db.File, int64, error) {
	return m.photoFiles, int64(len(m.photoFiles)), nil
}

func (m *mockDB) CreateAlbum(album *db.Album) error {
	return nil
}

func (m *mockDB) ListAlbum() ([]*db.Album, error) {
	return make([]*db.Album, 0), nil
}

func (m *mockDB) UpdateAlbum(album *db.Album) error {
	return nil
}

func (m *mockDB) DeleteAlbum(id int) error {
	return nil
}

func (m *mockDB) CreateFace(face *db.Face) error {
	return nil
}

func (m *mockDB) CreateRecognition(recognition *db.Recognition) error {
	return nil
}

func (m *mockDB) CreateFaceDetect(id int) error {
	return nil
}

func (m *mockDB) DeleteFace(id int) error {
	return nil
}

func (m *mockDB) ListFaces(n int) ([]*db.Face, error) {
	return make([]*db.Face, 0), nil
}

func (m *mockDB) UpdateFace(face *db.Face) error {
	return nil
}

func (m *mockDB) DeleteRecognize(id int) error {
	return nil
}

func (m *mockDB) ReRecognize(id int) error {
	return nil
}

func (m *mockDB) ListRecognize(id int) ([]*db.Recognition, error) {
	return make([]*db.Recognition, 0), nil
}

func (m *mockDB) ListUndetectedPhotos(offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.undetectedPhotos, int64(len(m.undetectedPhotos)), nil
}

func TestNewServiceReturnsServiceInstance(t *testing.T) {
	service := NewService(nil)
	assert.NotNil(t, service)
}

func initPhotoSettings(t *testing.T) {
	t.Helper()
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { assert.NoError(t, settings.DeInit()) })
}

func TestServiceStartInitializesBuckets(t *testing.T) {
	db := &mockDB{}
	initPhotoSettings(t)
	service := NewService(db)
	err := service.Start()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestBasicImageInfoOnBucketChangeUpdatesBuckets(t *testing.T) {
	db := &mockDB{
		buckets: []*db.Bucket{
			{
				ID:   1,
				Name: "bucket1",
			},
			{
				ID:   2,
				Name: "bucket2",
			},
		},
	}
	initPhotoSettings(t)

	service := NewService(db)
	// TODO settings register should before start
	// TODO this will block on windows
	service.Start()
	settings.Update(&settings.Setting{
		Version: 2,
		Group:   "Photos",
		Items: []*settings.SettingItem{
			{
				Name: "存储桶",
				Key:  "buckets",
				Value: []int{
					1, 2,
				},
				Type:        settings.SettingTypeList,
				Description: "The buckets that the photos service will scan",
			},
			{
				Name:        "缩略图位置",
				Key:         "thumbnail-location",
				Value:       "no-cache", // same-folder, tmp-folder, no-cache
				Type:        settings.SettingTypeString,
				Description: "The location of the thumbnail, same-folder will store the thumbnail in the same folder with the original photo, thumbnail-folder will store the thumbnail in a folder named thumbnail, no-cache will not store the thumbnail",
			},
			{
				Name:        "实时位置",
				Key:         "live-location",
				Value:       "no-cache", // same-folder, tmp-folder, no-cache
				Type:        settings.SettingTypeString,
				Description: "The location of the live view, some format is not support by browser, so we need convert it to jpg , same-folder will store the live view in the same folder with the original photo, live-folder will store the live view in a folder named live, no-cache will not store the live view",
			},
			{
				Name:        "中等缩略图位置",
				Key:         "quarter-location",
				Value:       "no-cache", // same-folder, tmp-folder, no-cache
				Type:        settings.SettingTypeString,
				Description: "The location of the ai process",
			},
			{
				Name:        "Face Number",
				Key:         "face-number",
				Value:       5, // same-folder, tmp-folder, no-cache
				Type:        settings.SettingTypeInt,
				Description: "At least how many face should be detected",
			},
		},
	})
	service.OnBucketChange()
	if len(service.buckets) != 2 {
		t.Errorf("expected 2 buckets, got %d", len(service.buckets))
	}
}

func exampleBucket(t *testing.T) *db.Bucket {
	t.Helper()
	b := &db.Bucket{ID: 1, Name: "bucket1", Location: testmedia.Photos(t)}
	var err error
	b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	return b
}

func TestScanAll(t *testing.T) {
	db := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
		photoFiles: []*db.File{
			{
				BucketID: 1,
				Name:     "test.heic",
				Path:     "/test.heic",
				Ext:      ".heic",
			},
		},
	}
	initPhotoSettings(t)

	service := NewService(db)
	service.buckets = []int{1}
	err := service.ScanAll()
	assert.NoError(t, err)
	_, count, err := db.ListPhotos(1, 0, "", nil, 0, nil, 0, 0)
	assert.NoError(t, err)
	assert.Greater(t, count, int64(0))
	if assert.Len(t, db.notifications, 1) {
		assert.Equal(t, "照片索引完成", db.notifications[0].Title)
		assert.Contains(t, db.notifications[0].Content, "检查了 1 个文件")
	}
}

func TestGetTmpImageReturnsInMemoryThumbnail(t *testing.T) {
	base := testmedia.Photos(t)
	path := "test.heic"
	location := "no-cache"
	strategy := "thumbnail"
	size := 320

	img, err := GetTmpImage(base, path, location, strategy, size)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if img == nil {
		t.Fatalf("expected image, got nil")
	}
}

func TestGetTmpImageCacheLocation(t *testing.T) {
	for _, location := range []string{"same-folder", "tmp-folder"} {
		t.Run(location, func(t *testing.T) {
			base := exampleBucket(t).Location
			img, err := GetTmpImage(base, "test.heic", location, "thumbnail", 320)
			require.NoError(t, err)
			require.NotNil(t, img)
			defer img.Close()
			dir := base
			if location == "tmp-folder" {
				dir = filepath.Join(base, ".tmp", "thumbnail")
			}
			require.FileExists(t, filepath.Join(dir, "test.heic.thumbnail.jpg"))
		})
	}
}

func TestGetTmpImageHandlesInvalidPath(t *testing.T) {
	base := t.TempDir()
	path := "invalid/image.jpg"
	location := "same-folder"
	strategy := "thumbnail"
	size := 320

	_, err := GetTmpImage(base, path, location, strategy, size)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fily-photo-cron-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	cron.Init(dir)
	m.Run()
}

func TestListUndetectedPhotosReturnsPhotos(t *testing.T) {
	db := &mockDB{
		undetectedPhotos: make([]*db.Photo, 0),
	}
	service := NewService(db)
	photos, count, err := service.ListUndetectedPhotos(0, 10)
	assert.NoError(t, err)
	assert.NotNil(t, photos)
	assert.Equal(t, int64(0), count)
}

func TestCreateFaceAddsFaceToDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	face := &db.Face{ID: 1}
	err := service.CreateFace(face)
	assert.NoError(t, err)
}

func TestRecognizeAddsRecognitionToDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	recognition := &db.Recognition{ID: 1}
	err := service.Recognize(recognition)
	assert.NoError(t, err)
}

func TestDetectedMarksFaceAsDetected(t *testing.T) {
	db := &mockDB{}
	service := NewService(db)
	err := service.Detected(1)
	assert.NoError(t, err)
}

func TestCreateAlbumAddsAlbumToDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	album := db.Album{ID: 1, Name: "Vacation"}
	err := service.CreateAlbum(album)
	assert.NoError(t, err)
}

func TestListAlbumReturnsAlbums(t *testing.T) {
	db := &mockDB{}
	service := NewService(db)
	albums, err := service.ListAlbum()
	assert.NoError(t, err)
	assert.NotNil(t, albums)
}

func TestUpdateAlbumUpdatesAlbumInDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	album := db.Album{ID: 1, Name: "Vacation"}
	err := service.UpdateAlbum(album)
	assert.NoError(t, err)
}

func TestDeleteAlbumRemovesAlbumFromDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	err := service.DeleteAlbum(1)
	assert.NoError(t, err)
}

func TestListPhotosReturnsPhotos(t *testing.T) {
	database := &mockDB{
		photos: make([]*db.Photo, 0),
	}
	service := NewService(database)
	photos, count, err := service.ListPhotos(1, 1, "", nil, 0, 0, 10)
	assert.NoError(t, err)
	assert.NotNil(t, photos)
	assert.Equal(t, int64(0), count)
}

func TestListCityReturnsCities(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	cities, err := service.ListCity()
	assert.NoError(t, err)
	assert.NotNil(t, cities)
}

func TestListDateReturnsDates(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	dates, err := service.ListDate()
	assert.NoError(t, err)
	assert.NotNil(t, dates)
}

func TestCheckLiveReturnsTrueForLivePhoto(t *testing.T) {
	database := &mockDB{
		files: []*db.File{
			{BucketID: 1, Ext: ".heic", Path: "test.heic"},
		},
	}
	service := NewService(database)
	file := &db.File{Ext: ".mov", Path: "test.mov"}
	live, skip := service.checkLive(1, file)
	assert.True(t, live)
	assert.True(t, skip)
}

func TestCheckLiveReturnsFalseForNonLivePhoto(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	file := &db.File{Ext: ".jpg", Path: "test.jpg"}
	live, skip := service.checkLive(1, file)
	assert.False(t, live)
	assert.False(t, skip)
}

func TestCheckLiveHandlesUpperCaseExtension(t *testing.T) {
	database := &mockDB{
		files: []*db.File{
			{BucketID: 1, Ext: ".HEIC", Path: "test.HEIC"},
		},
	}
	service := NewService(database)
	file := &db.File{Ext: ".MOV", Path: "test.MOV"}
	live, skip := service.checkLive(1, file)
	assert.True(t, live)
	assert.True(t, skip)
}

func TestCheckLiveReturnsFalseForMissingLivePhoto(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	file := &db.File{Ext: ".mov", Path: "test.mov"}
	live, skip := service.checkLive(1, file)
	assert.False(t, live)
	assert.False(t, skip)
}

func TestCheckLiveRequiresSeparateCompanion(t *testing.T) {
	still := &db.File{BucketID: 1, Ext: ".heic", Path: "/album.heic/IMG_2877.HEIC"}
	database := &mockDB{files: []*db.File{still}}
	service := NewService(database)
	live, skip := service.checkLive(1, still)
	assert.False(t, live)
	assert.False(t, skip)

	database.files = append(database.files, &db.File{BucketID: 1, Ext: ".mov", Path: "/album.heic/IMG_2877.MOV"})
	live, skip = service.checkLive(1, still)
	assert.True(t, live)
	assert.False(t, skip)
}

func TestDetectedMarksFaceAsDetectedInDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	err := service.Detected(1)
	assert.NoError(t, err)
}

func TestDeleteFaceRemovesFaceFromDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	err := service.DeleteFace(1)
	assert.NoError(t, err)
}

func TestListFacesReturnsFacesFromDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	faces, err := service.ListFaces(5)
	assert.NoError(t, err)
	assert.NotNil(t, faces)
}

func TestListFacesUsesDefaultFaceNumber(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	faces, err := service.ListFaces(0)
	assert.NoError(t, err)
	assert.NotNil(t, faces)
}

func TestUpdateFaceUpdatesFaceInDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	face := &db.Face{ID: 1}
	err := service.UpdateFace(face)
	assert.NoError(t, err)
}

func TestDeleteRecognizeRemovesRecognitionFromDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	err := service.DeleteRecognize(1)
	assert.NoError(t, err)
}

func TestReRecognizeUpdatesRecognitionInDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	err := service.ReRecognize(1)
	assert.NoError(t, err)
}

func TestListRecognizeReturnsRecognitionsFromDB(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	recognitions, err := service.ListRecognize(1)
	assert.NoError(t, err)
	assert.NotNil(t, recognitions)
}

func TestPreviewReturnsInMemoryThumbnail(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))
	database := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	photo := &db.Photo{
		ID:       1,
		FileName: "test.heic",
		FilePath: "test.heic",
	}
	database.CreatePhoto(photo)
	img, err := service.Preview(photo.ID, "thumbnail")
	assert.NoError(t, err)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if img == nil {
		t.Fatalf("expected image, got nil")
	}
}

func TestPreviewReturnsNoConvert(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))
	database := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	photo := &db.Photo{
		ID:       1,
		FileName: "test.png",
		FilePath: "test.png",
		Width:    320,
		Height:   240,
	}
	database.CreatePhoto(photo)
	img, err := service.Preview(photo.ID, "thumbnail")
	assert.NoError(t, err)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if img == nil {
		t.Fatalf("expected image, got nil")
	}
}

func TestPreviewHandlesInvalidPhotoID(t *testing.T) {
	db := &mockDB{}
	service := NewService(db)
	_, err := service.Preview(999, "thumbnail")
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func TestLiveViewReturnsInMemoryThumbnail(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))
	database := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	photo := &db.Photo{
		ID:       1,
		FileName: "test.heic",
		FilePath: "test.heic",
	}
	database.CreatePhoto(photo)
	img, err := service.LiveView(photo.ID, false)
	assert.NoError(t, err)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if img == nil {
		t.Fatalf("expected image, got nil")
	}
}

func TestLiveViewReturnsNoConvert(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))
	database := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	photo := &db.Photo{
		ID:       1,
		FileName: "test.png",
		FilePath: "test.png",
		Width:    320,
		Height:   240,
	}
	database.CreatePhoto(photo)
	img, err := service.LiveView(photo.ID, false)
	assert.NoError(t, err)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if img == nil {
		t.Fatalf("expected image, got nil")
	}
}

// TODO failed on windows
func TestLiveViewReturnsVideoFile(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))
	database := &mockDB{
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	photo := &db.Photo{
		ID:       1,
		FileName: "live.heic",
		FilePath: "live.heic",
		Live:     true,
	}
	database.CreatePhoto(photo)
	img, err := service.LiveView(photo.ID, true)
	assert.NoError(t, err)
	assert.NotNil(t, img)
	assert.NoError(t, img.Close())
	// second call should return the cached file
	img, err = service.LiveView(photo.ID, true)
	assert.NoError(t, err)
	assert.NotNil(t, img)
	assert.NoError(t, img.Close())
}

func TestLiveViewHandlesInvalidPhotoID(t *testing.T) {
	db := &mockDB{}
	service := NewService(db)
	_, err := service.LiveView(999, false)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func TestVideoRequestsWithoutFFmpeg(t *testing.T) {
	t.Setenv("FFMPEG_PATH", filepath.Join(t.TempDir(), "missing"))
	service := NewService(&mockDB{
		photos:  []*db.Photo{{ID: 1, FilePath: "live.mov", Video: true}},
		buckets: []*db.Bucket{exampleBucket(t)},
	})
	_, err := service.M3U8(1)
	require.ErrorIs(t, err, video.ErrFFMpegNotFound)
	_, err = service.TS("missing", 0)
	require.ErrorIs(t, err, video.ErrFFMpegNotFound)
}

func TestM3U8ReturnsM3U8ContentForValidVideo(t *testing.T) {
	database := &mockDB{
		photos: []*db.Photo{
			{ID: 1, FilePath: "live.mov", Video: true},
		},
		buckets: []*db.Bucket{
			exampleBucket(t),
		},
	}
	service := NewService(database)
	require.NotNil(t, service.vs)
	t.Cleanup(func() { assert.NoError(t, service.vs.Stop()) })
	content, err := service.M3U8(1)
	require.NoError(t, err)
	assert.NotNil(t, content)
	id, err := extractID(string(content))
	assert.NoError(t, err)

	chunk, err := service.TS(id, 0)
	require.NoError(t, err)
	require.NotNil(t, chunk)
	require.NoError(t, chunk.Close())
}

func extractID(m3u8Content string) (string, error) {
	re := regexp.MustCompile(`ts\?index=\d+&id=([a-zA-Z0-9\-]+)`)
	matches := re.FindStringSubmatch(m3u8Content)
	if len(matches) < 2 {
		return "", fmt.Errorf("id not found")
	}
	return matches[1], nil
}

func TestM3U8ReturnsErrorForInvalidPhotoID(t *testing.T) {
	database := &mockDB{}
	service := NewService(database)
	_, err := service.M3U8(999)
	assert.Error(t, err)
}

func TestM3U8ReturnsErrorForNonVideoPhoto(t *testing.T) {
	db := &mockDB{
		photos: []*db.Photo{
			{ID: 1, FilePath: "image.jpg", Video: false},
		},
	}
	service := NewService(db)
	_, err := service.M3U8(1)
	assert.Equal(t, ErrNoVideo, err)
}

func TestM3U8ReturnsErrorForMissingBucket(t *testing.T) {
	db := &mockDB{
		photos: []*db.Photo{
			{ID: 1, FilePath: "video.mp4", Video: true},
		},
	}
	service := NewService(db)
	_, err := service.M3U8(1)
	assert.Error(t, err)
}

func TestVideoThumbnailAndLRVPlayback(t *testing.T) {
	initPhotoSettings(t)
	require.NoError(t, settings.Register(defaultSetting))

	b := exampleBucket(t)
	clip, err := os.ReadFile(filepath.Join(b.Location, "live.mov"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(b.Location, "GL010001.LRV"), clip, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(b.Location, "GX010001.MP4"), []byte("not-a-valid-mp4"), 0o600))

	database := &mockDB{
		buckets: []*db.Bucket{b},
	}
	service := NewService(database)

	// Standalone .lrv returns .mp4 filename in LiveView so browsers receive video/mp4.
	lrvPhoto := &db.Photo{ID: 1, FileName: "GL010001.LRV", FilePath: "/GL010001.LRV", Video: true}
	require.NoError(t, database.CreatePhoto(lrvPhoto))
	lv, err := service.LiveView(lrvPhoto.ID, false)
	require.NoError(t, err)
	defer lv.Close()
	require.Equal(t, ".mp4", filepath.Ext(lv.Name))

	// Preview extracts a valid JPEG frame for standalone .lrv.
	thumb, err := service.Preview(lrvPhoto.ID, "thumbnail")
	require.NoError(t, err)
	defer thumb.Close()
	cfg, err := jpeg.DecodeConfig(thumb)
	require.NoError(t, err)
	require.LessOrEqual(t, cfg.Width, 320)
	require.LessOrEqual(t, cfg.Height, 320)

	// Main GX010001.MP4 prefers companion GL010001.LRV for thumbnail extraction.
	mp4Photo := &db.Photo{ID: 2, FileName: "GX010001.MP4", FilePath: "/GX010001.MP4", Video: true}
	require.NoError(t, database.CreatePhoto(mp4Photo))
	mp4Thumb, err := service.Preview(mp4Photo.ID, "thumbnail")
	require.NoError(t, err)
	defer mp4Thumb.Close()
	_, err = jpeg.DecodeConfig(mp4Thumb)
	require.NoError(t, err)

	// Missing ffmpeg returns ErrFFMpegNotFound cleanly.
	t.Setenv("FFMPEG_PATH", filepath.Join(t.TempDir(), "missing-ffmpeg"))
	_, err = service.Preview(lrvPhoto.ID, "thumbnail")
	require.ErrorIs(t, err, video.ErrFFMpegNotFound)
}
