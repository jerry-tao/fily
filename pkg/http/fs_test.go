package http

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"image/jpeg"
	"io"
	fs2 "io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/jerry-tao/fily/internal/testmedia"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockFileSystem struct {
	files map[string]*mockFile
}

func (m *mockFileSystem) Rename(src, dst string) error {
	//TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) OpenFile(name string, flag int, perm os.FileMode) (fs.File, error) {
	if flag&os.O_EXCL != 0 && m.files[name] != nil {
		return nil, os.ErrExist
	}
	return m.Create(name)
}

func (m *mockFileSystem) Mkdir(name string, perm os.FileMode) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) IndexBucket(bucket string) error {
	// TODO implement me
	panic("implement me")
}

type mockFile struct {
	name    string
	content []byte
	isdir   bool
	info    *mockFileInfo
	rs      io.ReadSeeker
	wb      *bytes.Buffer
}

func (m *mockFile) Readdir(count int) ([]fs2.FileInfo, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockFile) Seek(offset int64, whence int) (int64, error) {
	return m.rs.Seek(offset, whence)
}

func newMockFile(dir bool, name string, content []byte) *mockFile {
	f := &mockFile{
		isdir:   dir,
		name:    name,
		content: content,
		rs:      io.NewSectionReader(bytes.NewReader(content), 0, int64(len(content))),
		wb:      &bytes.Buffer{},
	}
	f.info = &mockFileInfo{file: f}
	return f
}

func (m *mockFile) Stat() (fs2.FileInfo, error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockFile) Read(i []byte) (int, error) {
	return m.rs.Read(i)
}

func (m *mockFile) Close() error {
	return nil
}

func (m *mockFile) SetChecksum(checksum []byte) {
}

func (m *mockFile) Write(p []byte) (n int, err error) {
	// TODO implement me
	panic("implement me")
}

func (m *mockFile) ReadFrom(r io.Reader) (n int64, err error) {
	return m.wb.ReadFrom(r)
}

func (m *mockFile) SetSize(size int64) {
}

func (m *mockFile) Checksum() []byte {
	// TODO implement me
	panic("implement me")
}

type mockFileInfo struct {
	file *mockFile
}

func (m *mockFileInfo) Name() string {
	return m.file.name
}

func (m *mockFileInfo) Size() int64 {
	return int64(m.file.wb.Len())
}

func (m *mockFileInfo) Mode() fs2.FileMode {
	if m.IsDir() {
		return os.ModeDir | 0o755
	}
	return 0o644
}

func (m *mockFileInfo) ModTime() time.Time {
	return time.Now()
}

func (m *mockFileInfo) IsDir() bool {
	return m.file.isdir
}

func (m *mockFileInfo) Sys() any {
	// TODO implement me
	panic("implement me")
}

func (m *mockFileInfo) AbsPath() string {
	// TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Open(name string) (fs.File, error) {
	if m.files[name] == nil {
		return nil, os.ErrNotExist
	}
	return m.files[name], nil
}

func (m *mockFileSystem) Create(name string) (fs.File, error) {
	f := &mockFile{
		name: name,
		info: &mockFileInfo{},
		wb:   &bytes.Buffer{},
	}
	f.info = &mockFileInfo{file: f}
	m.files[name] = f
	return f, nil
}

func (m *mockFileSystem) Stat(name string) (fs.FileInfo, error) {
	f := m.files[name]
	if f == nil {
		return nil, os.ErrNotExist
	}
	return f.info, nil
}

func (m *mockFileSystem) MkdirAll(name string, perm fs2.FileMode) error {
	m.files[name] = newMockFile(true, name, nil)
	return nil
}

func (m *mockFileSystem) Walk(root string, walkFn fs.WalkFunc) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) RemoveAll(file string) error {
	return nil
}

func (m *mockFileSystem) Copy(source string, target string) error {
	m.files[target] = m.files[source]
	return nil
}

func (m *mockFileSystem) Move(source string, target string) error {
	m.files[target] = m.files[source]
	delete(m.files, source)
	return nil
}

func (m *mockFileSystem) WalkFile(root string, walkFn filepath.WalkFunc) error {
	// TODO implement me
	panic("implement me")
}

func (m *mockFileSystem) Index() error {
	// TODO implement me
	panic("implement me")
}

func TestNewFileServiceReturnsServiceInstance(t *testing.T) {
	fs := &mockFileSystem{}
	service := NewFileService(fs)
	if service == nil {
		t.Error("expected service instance, got nil")
	}
}

func TestServeHTTPHandlesGetRoot(t *testing.T) {
	fs := &mockFileSystem{}
	service := NewFileService(fs)
	req, _ := http.NewRequest("GET", "/", nil)
	rr := httptest.NewRecorder()
	service.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestServeHTTPHandlesGetFile(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{
			"/file": newMockFile(false, "file", []byte("test content")),
		},
	}
	service := NewFileService(fs)
	req, _ := http.NewRequest("GET", "/file", nil)
	rr := httptest.NewRecorder()
	service.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestServeHTTPHandlesPostFile(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{},
	}
	service := NewFileService(fs)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "testfile")
	part.Write([]byte("test content"))
	writer.Close()
	req, _ := http.NewRequest("POST", "/file?file=testfile", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	service.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestServeHTTPHandlesDeleteFile(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{},
	}
	service := NewFileService(fs)
	req, _ := http.NewRequest("DELETE", "/file", nil)
	rr := httptest.NewRecorder()
	service.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestGetFileReturnsBadRequestForEmptyPath(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{},
	}
	service := NewFileService(fs)
	req, _ := http.NewRequest("GET", "/", nil)
	rr := httptest.NewRecorder()
	service.GetFile(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostFileReturnsBadRequestForMissingFile(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{},
	}
	service := NewFileService(fs)
	req, _ := http.NewRequest("POST", "/file", nil)
	rr := httptest.NewRecorder()
	service.PostFile(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPostFileCreatesDirectory(t *testing.T) {
	fs := &mockFileSystem{files: map[string]*mockFile{}}
	service := NewFileService(fs)
	req, _ := http.NewRequest("POST", "/file?file=testdir&dir=true", nil)
	rr := httptest.NewRecorder()
	service.PostFile(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if _, err := fs.Stat("testdir"); err != nil {
		t.Errorf("expected directory to be created, got error: %v", err)
	}
}

func TestPostFileCopiesFile(t *testing.T) {
	fs := &mockFileSystem{files: map[string]*mockFile{"sourcefile": newMockFile(false, "sourcefile", []byte("content"))}}
	service := NewFileService(fs)
	req, _ := http.NewRequest("POST", "/file?file=targetfile&dir=true&source=sourcefile&copy=true", nil)
	rr := httptest.NewRecorder()
	service.PostFile(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if _, err := fs.Stat("targetfile"); err != nil {
		t.Errorf("expected file to be copied, got error: %v", err)
	}
}

func TestPostFileMovesFile(t *testing.T) {
	fs := &mockFileSystem{files: map[string]*mockFile{"sourcefile": newMockFile(false, "sourcefile", []byte("content"))}}
	service := NewFileService(fs)
	req, _ := http.NewRequest("POST", "/file?file=targetfile&dir=true&source=sourcefile&move=true", nil)
	rr := httptest.NewRecorder()
	service.PostFile(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if _, err := fs.Stat("targetfile"); err != nil {
		t.Errorf("expected file to be moved, got error: %v", err)
	}
	if _, err := fs.Stat("sourcefile"); err == nil {
		t.Errorf("expected source file to be removed, but it still exists")
	}
}

func TestPostFileUploadsFile(t *testing.T) {
	fileSystem := &mockFileSystem{files: map[string]*mockFile{}}
	service := NewFileService(fileSystem)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "testfile")
	part.Write([]byte("test content"))
	writer.Close()
	req, _ := http.NewRequest("POST", "/file?file=testfile", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	checksum, err := fs.XXHash(bytes.NewBuffer([]byte("test content")))
	assert.NoError(t, err)

	req.Header.Set("Content-Checksum", hex.EncodeToString(checksum))
	rr := httptest.NewRecorder()
	service.PostFile(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if file, err := fileSystem.Stat("testfile"); err != nil || file.Size() != int64(len("test content")) {
		t.Errorf("expected file to be uploaded, got error: %v", err)
	}
}

func TestDeleteFileReturnsBadRequestForEmptyPath(t *testing.T) {
	fs := &mockFileSystem{
		files: map[string]*mockFile{},
	}
	service := NewFileService(fs)
	req, _ := http.NewRequest("DELETE", "/", nil)
	rr := httptest.NewRecorder()
	service.DeleteFile(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestBucketFileLifecycle(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	filesystem := fs.NewFS(database)
	service := New()
	service.Register("/api/", NewAPIService(NewAPIImpl(database)))
	service.Register("/file/", NewFileService(filesystem))

	request := func(method, target, contentType string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, body)
		req.Header.Set("Content-Type", contentType)
		response := httptest.NewRecorder()
		service.router.ServeHTTP(response, req)
		return response
	}
	location := filepath.Join(t.TempDir(), "documents")
	input, err := json.Marshal(db.Bucket{Name: "docs", Location: location})
	require.NoError(t, err)
	response := request(http.MethodPost, "/api/buckets", "application/json", bytes.NewReader(input))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var bucket db.Bucket
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &bucket))
	require.Positive(t, bucket.ID)
	info, err := os.Stat(location)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o700), info.Mode().Perm()&0o700)
	}
	require.NoError(t, filesystem.IndexBucket(bucket.Name))

	browse := func() []*db.File {
		t.Helper()
		response := request(http.MethodGet, "/api/buckets/"+strconv.Itoa(bucket.ID)+"/file?file=/", "", nil)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var root db.File
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &root))
		return root.Files
	}
	require.Empty(t, browse())
	upload := func(name string, data []byte, overwrite bool) *httptest.ResponseRecorder {
		t.Helper()
		var form bytes.Buffer
		multi := multipart.NewWriter(&form)
		part, err := multi.CreateFormFile("file", name)
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, multi.Close())
		url := "/file/?file=/docs/" + name
		if overwrite {
			url += "&overwrite=1"
		}
		return request(http.MethodPost, url, multi.FormDataContentType(), &form)
	}
	var id int
	for _, content := range [][]byte{[]byte("original content"), []byte("short"), {}} {
		if id != 0 {
			require.Equal(t, http.StatusConflict, upload("notes.txt", content, false).Code)
		}
		response := upload("notes.txt", content, id != 0)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		files := browse()
		require.Len(t, files, 1)
		require.Equal(t, "/notes.txt", files[0].Path)
		require.Equal(t, int64(len(content)), files[0].Size)
		if id == 0 {
			id = files[0].ID
		}
		require.Equal(t, id, files[0].ID)
		download := request(http.MethodGet, "/file/docs/notes.txt", "", nil)
		require.Equal(t, http.StatusOK, download.Code)
		require.NotEmpty(t, download.Header().Get("Last-Modified"))
		require.Equal(t, string(content), download.Body.String())
		preview := request(http.MethodGet, "/file/docs/notes.txt?preview=1", "", nil)
		require.Equal(t, http.StatusOK, preview.Code)
		require.Equal(t, "text/plain; charset=utf-8", preview.Header().Get("Content-Type"))
		require.Equal(t, string(content), preview.Body.String())
	}

	// A directory cannot be replaced by the staged upload.
	require.NoError(t, filesystem.MkdirAll("/docs/folder", 0o755))
	require.Equal(t, http.StatusConflict, upload("folder", []byte("data"), false).Code)
	dir, err := database.GetFile(bucket.ID, "/folder")
	require.NoError(t, err)
	require.True(t, dir.IsDir)

	t.Run("advertised preview and original download", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join(testmedia.Photos(t), "test.heic"))
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, upload("photo.HEIC", data, false).Code)

		files := browse()
		require.Len(t, files, 3)
		for _, file := range files {
			if file.Name == "photo.HEIC" {
				require.Equal(t, "image/jpeg", file.PreviewType)
			} else {
				require.Empty(t, file.PreviewType)
			}
		}
		preview := request(http.MethodGet, "/file/docs/photo.HEIC?preview=1", "", nil)
		require.Equal(t, http.StatusOK, preview.Code)
		require.Equal(t, "image/jpeg", preview.Header().Get("Content-Type"))
		require.Contains(t, preview.Header().Get("Content-Disposition"), "inline")
		_, err = jpeg.DecodeConfig(preview.Body)
		require.NoError(t, err)

		download := request(http.MethodGet, "/file/docs/photo.HEIC", "", nil)
		require.Equal(t, http.StatusOK, download.Code)
		require.Contains(t, download.Header().Get("Content-Disposition"), "attachment")
		require.Equal(t, data, download.Body.Bytes())
	})
}

func TestVideoPreviewServesRanges(t *testing.T) {
	service := NewFileService(&mockFileSystem{files: map[string]*mockFile{
		"/media/clip.MP4": newMockFile(false, "clip.MP4", []byte("0123456789")),
	}})
	req := httptest.NewRequest(http.MethodGet, "/media/clip.MP4?preview=1", nil)
	req.Header.Set("Range", "bytes=2-5")
	response := httptest.NewRecorder()
	service.ServeHTTP(response, req)
	require.Equal(t, http.StatusPartialContent, response.Code)
	require.Equal(t, "video/mp4", response.Header().Get("Content-Type"))
	require.Equal(t, "bytes 2-5/10", response.Header().Get("Content-Range"))
	require.Equal(t, "2345", response.Body.String())
}
