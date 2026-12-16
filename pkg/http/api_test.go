package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/shirou/gopsutil/v4/disk"
)

type mockImpl struct {
	buckets  []*db.Bucket
	files    map[int]*db.File
	disks    []Disk
	dirs     []fs.Dir
	settings []settings.Setting
}

func (m mockImpl) SaveFileChecksum(file *db.File, sum []byte) error { return nil }

func (m mockImpl) FileChecksums(int) (map[string]db.FileChecksum, error) { return nil, nil }

func (m mockImpl) FileByPath(bucketID int, path string) (*db.File, error) {
	for _, f := range m.files {
		if f.BucketID == bucketID && f.Path == path {
			return f, nil
		}
	}
	return nil, ErrNotFound
}

func (m mockImpl) FileInfo(id int) (*db.File, error) {
	if _, ok := m.files[id]; !ok {
		return nil, ErrNotFound
	}
	return m.files[id], nil
}

func (m mockImpl) DiskInfo() ([]Disk, error) {
	return m.disks, nil
}

func (m mockImpl) DirInfo(root string) ([]fs.Dir, error) {
	return m.dirs, nil
}

func (m mockImpl) SearchFiles(context.Context, db.FileSearch) (db.FileSearchPage, error) {
	panic("unexpected SearchFiles")
}

func (m mockImpl) ListFileEvents(context.Context, db.FileEventQuery) (db.FileEventPage, error) {
	panic("unexpected ListFileEvents")
}

func (m mockImpl) Search(key string) ([]*db.File, error) {
	res := []*db.File{}
	for _, f := range m.files {
		if f.Name == key {
			res = append(res, f)
		}
	}
	return res, nil
}

func (m mockImpl) GetSettings() ([]settings.Setting, error) {
	return m.settings, nil
}

func (m mockImpl) UpdateSetting(setting *settings.Setting) error {
	return nil
}

func (m mockImpl) ListBucket() ([]*db.Bucket, error) {
	return m.buckets, nil
}

func (m mockImpl) GetBucket(id int) (*db.Bucket, error) {
	for _, b := range m.buckets {
		if b.ID == id {
			return b, nil
		}
	}
	return nil, ErrNotFound
}

func (m mockImpl) RegisterBucket(bucket *db.Bucket, _ string) error {
	return m.CreateBucket(bucket)
}

func (m mockImpl) CreateBucket(bucket *db.Bucket) error {
	bucket.ID = len(m.buckets) + 1
	return nil
}

func (m mockImpl) UpdateBucket(bucket *db.Bucket) error {
	return nil
}

func (m mockImpl) DeleteBucket(id int) error {
	return nil
}

func TestGetBucketsReturnsAllBuckets(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/buckets", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var buckets []db.Bucket
	json.NewDecoder(rr.Body).Decode(&buckets)
	if len(buckets) != 2 {
		t.Errorf("expected 2 buckets, got %d", len(buckets))
	}
}

func TestGetBucketReturnsBucket(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/buckets/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var bucket db.Bucket
	json.NewDecoder(rr.Body).Decode(&bucket)
	if bucket.ID != 1 {
		t.Errorf("expected bucket ID 1, got %d", bucket.ID)
	}
}

func TestGetBucketHandlesInvalidID(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/buckets/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostBucketCreatesBucket(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	bucket := db.Bucket{Name: "bucket1", Location: "/tmp/bucket1"}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var createdBucket db.Bucket
	json.NewDecoder(rr.Body).Decode(&createdBucket)
	if createdBucket.Name != "bucket1" {
		t.Errorf("expected bucket name bucket1, got %s", createdBucket.Name)
	}
}

func PostBucketHandlesInvalidBucketName(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	bucket := db.Bucket{Name: "invalid/name", Location: "/tmp/bucket1"}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPutBucketUpdatesBucket(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
		},
	}
	api := NewAPIService(impl)
	bucket := db.Bucket{ID: 1, Name: "updated_bucket", Location: "/tmp/updated_bucket"}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("PUT", "/buckets/1", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var updatedBucket db.Bucket
	json.NewDecoder(rr.Body).Decode(&updatedBucket)
	if updatedBucket.Name != "updated_bucket" {
		t.Errorf("expected bucket name updated_bucket, got %s", updatedBucket.Name)
	}
}

func TestPutBucketHandlesInvalidJSON(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("PUT", "/buckets/1", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPutBucketHandlesInvalidBucketName(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	bucket := db.Bucket{ID: 1, Name: "invalid:name", Location: "/tmp/updated_bucket"}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("PUT", "/buckets/1", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestDeleteBucketRemovesBucket(t *testing.T) {
	impl := &mockImpl{
		buckets: []*db.Bucket{
			{ID: 1, Name: "bucket1"},
			{ID: 2, Name: "bucket2"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("DELETE", "/buckets/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestFileInfoReturnsFileInfo(t *testing.T) {
	impl := &mockImpl{
		files: map[int]*db.File{
			1: {ID: 1, Name: "file1", IsDir: false},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/files/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var file db.File
	json.NewDecoder(rr.Body).Decode(&file)
	if file.ID != 1 {
		t.Errorf("expected file ID 1, got %d", file.ID)
	}
}

func TestFileInfoHandlesInvalidID(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/files/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestFileInfoHandlesFileNotFound(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/buckets/999/file", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected status NotFound, got %v", rr.Code)
	}
}

func TestDiskInfoReturnsDiskInfo(t *testing.T) {
	impl := &mockImpl{
		disks: []Disk{
			{UsageStat: disk.UsageStat{Total: 100, Free: 50}, PartitionStat: disk.PartitionStat{Mountpoint: "/"}},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/system/disks", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var disks []Disk
	json.NewDecoder(rr.Body).Decode(&disks)
	if len(disks) != 1 {
		t.Errorf("expected 1 disk, got %d", len(disks))
	}
}

func TestDirInfoReturnsDirInfo(t *testing.T) {
	impl := &mockImpl{
		dirs: []fs.Dir{
			{Name: "dir1"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/system/dirs?path=/", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var res map[string]interface{}
	json.NewDecoder(rr.Body).Decode(&res)
	if len(res["files"].([]interface{})) != 1 {
		t.Errorf("expected 1 dir, got %d", len(res["files"].([]fs.Dir)))
	}
}

func TestPostSettingsUpdatesSetting(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	setting := settings.Setting{
		Group: "General",
	}
	body, _ := json.Marshal(setting)
	req, _ := http.NewRequest("POST", "/system/settings", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestPostSettingsHandlesInvalidJSON(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("POST", "/system/settings", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestGetSettingsReturnsAllSettings(t *testing.T) {
	impl := &mockImpl{
		settings: []settings.Setting{
			{Group: "General"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/system/settings", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var settings []settings.Setting
	json.NewDecoder(rr.Body).Decode(&settings)
	if len(settings) == 0 {
		t.Errorf("expected non-empty settings, got %d", len(settings))
	}
}

func TestSearchReturnsFiles(t *testing.T) {
	impl := &mockImpl{
		files: map[int]*db.File{
			1: {ID: 1, Name: "file1"},
		},
	}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("GET", "/search?key=file1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var files []db.File
	json.NewDecoder(rr.Body).Decode(&files)
	if len(files) != 1 {
		t.Errorf("expected 1 file, got %d", len(files))
	}
}

func TestPostBucketHandlesReadAllError(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewBuffer(nil))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostBucketHandlesInvalidJSON(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostBucketHandlesInvalidBucketName(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	bucket := db.Bucket{Name: "invalid/name", Location: "/tmp/bucket1"}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostBucketHandlesEmptyLocation(t *testing.T) {
	impl := &mockImpl{}
	api := NewAPIService(impl)
	bucket := db.Bucket{Name: "bucket1", Location: ""}
	body, _ := json.Marshal(bucket)
	req, _ := http.NewRequest("POST", "/buckets", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}
