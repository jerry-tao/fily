package http

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockDB struct {
	files []*db.File
}

func (m *mockDB) IndexedSubtree(int, string) ([]*db.File, error) { panic("unexpected IndexedSubtree") }

func (m *mockDB) IndexedFiles(bucketID int) ([]*db.File, error) { panic("unexpected IndexedFiles") }

func (m *mockDB) SaveFileChecksum(file *db.File, sum []byte) error {
	panic("unexpected SaveFileChecksum")
}

func (m *mockDB) FileChecksums(int) (map[string]db.FileChecksum, error) {
	panic("unexpected FileChecksums")
}
func (m *mockDB) Duplicates() *db.DuplicateStore                  { panic("unexpected Duplicates") }
func (m *mockDB) Notify(string, string, ...db.NotificationDetail) { panic("unexpected Notify") }
func (m *mockDB) NotificationDetails(int64) ([]db.NotificationDetail, error) {
	panic("unexpected NotificationDetails")
}
func (m *mockDB) RecentNotifications() ([]db.Notification, error) {
	panic("unexpected RecentNotifications")
}
func (m *mockDB) AllNotifications() ([]db.Notification, error) { panic("unexpected AllNotifications") }
func (m *mockDB) FinishTask(db.TaskRun, string, ...db.NotificationDetail) {
	panic("unexpected FinishTask")
}
func (m *mockDB) RecentTaskRuns() ([]db.TaskRun, error) { panic("unexpected RecentTaskRuns") }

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

func (m *mockDB) CreateBucket(bucket *db.Bucket) error {
	return nil
}

func (m *mockDB) RegisterBucket(bucket *db.Bucket, bind func(string) error) error {
	return bind("00112233445566778899aabbccddeeff")
}

func (m *mockDB) GetBucketConfig(id int) (*db.Bucket, error) {
	return m.GetBucket(id)
}

func (m *mockDB) GetBucket(id int) (*db.Bucket, error) {
	return &db.Bucket{}, nil
}

func (m *mockDB) GetBucketByName(name string) (*db.Bucket, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListBucket() ([]*db.Bucket, error) {
	return make([]*db.Bucket, 0), nil
}

func (m *mockDB) UpdateBucket(bucket *db.Bucket) error {
	return nil
}

func (m *mockDB) DeleteBucket(id int) error {
	return nil
}

func (m *mockDB) StoreUploadedFile(file *db.File, publish func() error) error {
	return publish()
}

func (m *mockDB) CreateFile(file *db.File) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) GetFile(bucket int, path string) (*db.File, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) GetFileByID(id int) (*db.File, error) {
	for _, file := range m.files {
		if file.ID == id {
			return file, nil
		}
	}
	return nil, nil
}

func (m *mockDB) UpdateFile(file *db.File) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListFile(bucket int, dir, prefix string, offset, limit uint64) ([]*db.File, int64, error) {
	return m.files, int64(len(m.files)), nil
}

func (m *mockDB) DeleteFile(id int) error {
	//TODO implement me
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
	return make([]*db.File, 0), nil
}

func (m *mockDB) CreatePhoto(photo *db.Photo) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListPhotos(bucketID int, albumID int, city string, timeRange []int64, photoType db.PhotoType, live *bool, offset, limit uint64) ([]*db.Photo, int64, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) OutdatedPhotos(offset, limit uint64) ([]db.ID, int64, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) GetPhoto(id int) (*db.Photo, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) GetPhotoGroup(group string) ([]db.TypeItem, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) DeletePhoto(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) GetPhotoByFileID(id int) (*db.Photo, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListPhotoFile(b int, offset, limit uint64) ([]*db.File, int64, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) CreateAlbum(album *db.Album) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListAlbum() ([]*db.Album, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) AddToAlbum(albumID int, photoID int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) UpdateAlbum(album *db.Album) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) DeleteAlbum(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) CreateFace(face *db.Face) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) CreateRecognition(recognition *db.Recognition) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) CreateFaceDetect(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) DeleteFace(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListFaces(n int) ([]*db.Face, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) UpdateFace(face *db.Face) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) DeleteRecognize(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ReRecognize(id int) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListRecognize(id int) ([]*db.Recognition, error) {
	//TODO implement me
	panic("implement me")
}

func (m *mockDB) ListUndetectedPhotos(offset, limit uint64) ([]*db.Photo, int64, error) {
	//TODO implement me
	panic("implement me")
}

func TestNewAPIImplReturnsNonNil(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	assert.NotNil(t, api)
}

func TestAPIImplDiskInfoReturnsDisks(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	disks, err := api.DiskInfo()
	assert.NoError(t, err)
	assert.NotNil(t, disks)
}

func TestAPIImplDirInfoReturnsDirectories(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	dirs, err := api.DirInfo("/")
	assert.NoError(t, err)
	assert.NotNil(t, dirs)
}

func TestAPIImplSearchReturnsFiles(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	files, err := api.Search("test")
	assert.NoError(t, err)
	assert.NotNil(t, files)
}

func TestAPIImplGetSettingsReturnsSettings(t *testing.T) {
	require.NoError(t, settings.Initialize(t.TempDir()))
	t.Cleanup(func() { assert.NoError(t, settings.DeInit()) })
	db := new(mockDB)
	api := NewAPIImpl(db)
	settings, err := api.GetSettings()
	assert.NoError(t, err)
	assert.NotNil(t, settings)
}

func TestAPIImplFileInfoReturnsFile(t *testing.T) {
	db := &mockDB{
		files: []*db.File{
			{
				ID:    1,
				IsDir: true,
			},
		},
	}
	api := NewAPIImpl(db)
	file, err := api.FileInfo(1)
	assert.NoError(t, err)
	assert.NotNil(t, file)
}

func TestFileBrowserRootDuringInitialIndex(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	bucket := &db.Bucket{Name: "Photos", Location: t.TempDir()}
	require.NoError(t, database.CreateBucket(bucket))
	api := NewAPIImpl(database)
	root, err := api.FileByPath(bucket.ID, "/")
	require.NoError(t, err)
	require.True(t, root.IsDir)
	require.Empty(t, root.Files)

	dir := &db.File{BucketID: bucket.ID, Name: "2024", Path: "/2024", Directory: "/", IsDir: true}
	require.NoError(t, database.CreateFile(dir))
	root, err = api.FileByPath(bucket.ID, "/")
	require.NoError(t, err)
	require.Len(t, root.Files, 1)
	require.Equal(t, dir.ID, root.Files[0].ID)

	// Trailing slash, missing leading slash, and Windows separators normalize cleanly.
	for _, variant := range []string{"/2024", "/2024/", "2024", "\\2024\\"} {
		got, gotErr := api.FileByPath(bucket.ID, variant)
		require.NoError(t, gotErr, variant)
		require.Equal(t, dir.ID, got.ID, variant)
	}
	emptyRoot, err := api.FileByPath(bucket.ID, "")
	require.NoError(t, err)
	require.Equal(t, "/", emptyRoot.Path)

	_, err = api.FileByPath(bucket.ID+1, "/")
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestAPIImplListBucketReturnsBuckets(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	buckets, err := api.ListBucket()
	assert.NoError(t, err)
	assert.NotNil(t, buckets)
}

func TestAPIImplGetBucketReturnsBucket(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	bucket, err := api.GetBucket(1)
	assert.NoError(t, err)
	assert.NotNil(t, bucket)
}

func TestAPIImplCreateBucketCreatesBucket(t *testing.T) {
	realPath := t.TempDir()
	database := new(mockDB)
	api := NewAPIImpl(database)
	bucket := &db.Bucket{Location: filepath.Join(realPath, "test-bucket")}
	require.NoError(t, api.CreateBucket(bucket))
}

func TestAPIImplUpdateBucketUpdatesBucket(t *testing.T) {
	database := new(mockDB)
	api := NewAPIImpl(database)
	bucket := &db.Bucket{}
	err := api.UpdateBucket(bucket)
	assert.NoError(t, err)
}

func TestAPIImplDeleteBucketDeletesBucket(t *testing.T) {
	db := new(mockDB)
	api := NewAPIImpl(db)
	err := api.DeleteBucket(1)
	assert.NoError(t, err)
}

func TestBucketBackupTargets(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	api := NewAPIImpl(database)
	source := filepath.Join(root, "source")
	plain := &db.Backup{Location: filepath.Join(root, "plain"), Version: 3}
	encrypted := &db.Backup{Location: filepath.Join(root, "encrypted"), Encrypted: true}
	bucket := &db.Bucket{Name: "one", Location: source, Backups: db.Backups{plain, encrypted}}
	require.NoError(t, api.CreateBucket(bucket))

	alias := filepath.Join(root, "alias")
	invalid := []string{source, filepath.Join(source, "nested"), root, plain.Location, filepath.Join(encrypted.Location, "nested"), "relative"}
	if err := os.Symlink(source, alias); err == nil {
		invalid = append(invalid, filepath.Join(alias, "nested"))
	}
	for _, path := range invalid {
		t.Run(path, func(t *testing.T) {
			updated := *bucket
			updated.Backups = append(db.Backups{plain, encrypted}, &db.Backup{Location: path})
			require.Error(t, api.UpdateBucket(&updated))
		})
	}
	other := &db.Bucket{Name: "two", Location: filepath.Join(root, "two"), Backups: db.Backups{plain}}
	require.Error(t, api.CreateBucket(other))
	other.Backups = nil
	other.Location = encrypted.Location
	require.Error(t, api.CreateBucket(other))
	updated := *bucket
	updated.Backups = db.Backups{{Location: encrypted.Location}}
	require.ErrorContains(t, api.UpdateBucket(&updated), "新的备份目录")
	updated.Backups = db.Backups{plain}
	require.NoError(t, api.UpdateBucket(&updated))
	saved, err := api.GetBucket(bucket.ID)
	require.NoError(t, err)
	require.Equal(t, db.Backups{plain}, saved.Backups)

	// A detached mirror also retains its format when it is selected again.
	index := filepath.Join(encrypted.Location, ".sync", "latest")
	require.NoError(t, os.MkdirAll(index, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(index, "index"), []byte(`{"items":[]}`), 0600))
	updated.Backups = db.Backups{encrypted}
	require.ErrorContains(t, api.UpdateBucket(&updated), "另一种加密方式")
}
