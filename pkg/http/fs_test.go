package http

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"image/jpeg"
	"io"
	fs2 "io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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

	t.Run("delete file, folder, and error responses", func(t *testing.T) {
		require.Equal(t, http.StatusOK, upload("folder/child.txt", []byte("nested"), false).Code)
		require.Equal(t, http.StatusOK, upload("keep.txt", []byte("keep"), false).Code)

		// Reject bucket root and protected paths.
		rootResp := request(http.MethodDelete, "/file/docs", "", nil)
		require.Equal(t, http.StatusBadRequest, rootResp.Code, rootResp.Body.String())
		markerResp := request(http.MethodDelete, "/file/docs/"+fs.BucketMarkerName, "", nil)
		require.Equal(t, http.StatusForbidden, markerResp.Code, markerResp.Body.String())
		tmpResp := request(http.MethodDelete, "/file/docs/.tmp/staged", "", nil)
		require.Equal(t, http.StatusForbidden, tmpResp.Code, tmpResp.Body.String())

		// Delete a regular file.
		delFile := request(http.MethodDelete, "/file/docs/notes.txt", "", nil)
		require.Equal(t, http.StatusOK, delFile.Code, delFile.Body.String())
		_, err := os.Stat(filepath.Join(location, "notes.txt"))
		require.ErrorIs(t, err, os.ErrNotExist)

		// Deleting again returns 404 with a JSON error payload.
		missing := request(http.MethodDelete, "/file/docs/notes.txt", "", nil)
		require.Equal(t, http.StatusNotFound, missing.Code, missing.Body.String())
		var errBody Error
		require.NoError(t, json.Unmarshal(missing.Body.Bytes(), &errBody))
		require.Equal(t, "文件已不存在", errBody.Err)

		// Delete a non-empty folder and verify descendants are removed while siblings remain.
		delDir := request(http.MethodDelete, "/file/docs/folder", "", nil)
		require.Equal(t, http.StatusOK, delDir.Code, delDir.Body.String())
		_, err = os.Stat(filepath.Join(location, "folder"))
		require.ErrorIs(t, err, os.ErrNotExist)
		_, err = database.GetFile(bucket.ID, "/folder/child.txt")
		require.Error(t, err)
		require.FileExists(t, filepath.Join(location, "keep.txt"))

		// Offline bucket returns 409 Conflict.
		require.NoError(t, os.Remove(filepath.Join(location, fs.BucketMarkerName)))
		offline := request(http.MethodDelete, "/file/docs/keep.txt", "", nil)
		require.Equal(t, http.StatusConflict, offline.Code, offline.Body.String())
		require.FileExists(t, filepath.Join(location, "keep.txt"))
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

func TestUploadStreamsDirectlyToBucketTmp(t *testing.T) {
	osTmp := t.TempDir()
	t.Setenv("TMPDIR", osTmp)
	t.Setenv("TEMP", osTmp)
	t.Setenv("TMP", osTmp)

	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	filesystem := fs.NewFS(database)
	service := New()
	service.Register("/api/", NewAPIService(NewAPIImpl(database)))
	service.Register("/file/", NewFileService(filesystem))

	location := filepath.Join(t.TempDir(), "media")
	input, err := json.Marshal(db.Bucket{Name: "media", Location: location})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/buckets", bytes.NewReader(input))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	service.router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	// Stream an upload larger than net/http's 32 MiB defaultMaxMemory so
	// Request.FormFile would have spooled a multipart-* file to os.TempDir().
	const uploadSize = (33 << 20) + 123
	pr, pw := io.Pipe()
	multi := multipart.NewWriter(pw)
	writeErr := make(chan error, 1)
	go func() {
		defer close(writeErr)
		if err := multi.WriteField("note", "preceding-field"); err != nil {
			_ = pw.CloseWithError(err)
			writeErr <- err
			return
		}
		part, err := multi.CreateFormFile("file", "large.bin")
		if err != nil {
			_ = pw.CloseWithError(err)
			writeErr <- err
			return
		}
		chunk := bytes.Repeat([]byte("a"), 64*1024)
		remaining := uploadSize
		for remaining > 0 {
			n := min(remaining, len(chunk))
			if _, err := part.Write(chunk[:n]); err != nil {
				_ = pw.CloseWithError(err)
				writeErr <- err
				return
			}
			remaining -= n
		}
		err = multi.Close()
		_ = pw.CloseWithError(err)
		writeErr <- err
	}()

	uploadReq := httptest.NewRequest(http.MethodPost, "/file/?file=/media/large.bin", pr)
	uploadReq.Header.Set("Content-Type", multi.FormDataContentType())
	uploadResp := httptest.NewRecorder()
	service.router.ServeHTTP(uploadResp, uploadReq)
	require.NoError(t, <-writeErr)
	require.Equal(t, http.StatusOK, uploadResp.Code, uploadResp.Body.String())

	info, err := os.Stat(filepath.Join(location, "large.bin"))
	require.NoError(t, err)
	require.Equal(t, int64(uploadSize), info.Size())

	osTmpEntries, err := os.ReadDir(osTmp)
	require.NoError(t, err)
	require.Empty(t, osTmpEntries, "streaming upload must not spool files into os.TempDir()")

	bucketTmpEntries, err := os.ReadDir(filepath.Join(location, ".tmp"))
	require.NoError(t, err)
	require.Empty(t, bucketTmpEntries)

	// A truncated multipart upload must fail cleanly and leave no staged file behind.
	var truncated bytes.Buffer
	truncMulti := multipart.NewWriter(&truncated)
	part, err := truncMulti.CreateFormFile("file", "broken.bin")
	require.NoError(t, err)
	_, err = part.Write([]byte("partial payload without closing boundary"))
	require.NoError(t, err)
	truncReq := httptest.NewRequest(http.MethodPost, "/file/?file=/media/broken.bin", &truncated)
	truncReq.Header.Set("Content-Type", truncMulti.FormDataContentType())
	truncResp := httptest.NewRecorder()
	service.router.ServeHTTP(truncResp, truncReq)
	require.Equal(t, http.StatusBadRequest, truncResp.Code)
	_, err = os.Stat(filepath.Join(location, "broken.bin"))
	require.ErrorIs(t, err, os.ErrNotExist)
	bucketTmpEntries, err = os.ReadDir(filepath.Join(location, ".tmp"))
	require.NoError(t, err)
	require.Empty(t, bucketTmpEntries)
	osTmpEntries, err = os.ReadDir(osTmp)
	require.NoError(t, err)
	require.Empty(t, osTmpEntries)
}

func TestFileRenameAndMoveHTTP(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	filesystem := fs.NewFS(database)
	service := New()
	service.Register("/api/", NewAPIService(NewAPIImpl(database)))
	service.Register("/file/", NewFileService(filesystem))

	doReq := func(method, target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		resp := httptest.NewRecorder()
		service.router.ServeHTTP(resp, req)
		return resp
	}
	createBucket := func(name string) db.Bucket {
		t.Helper()
		loc := filepath.Join(t.TempDir(), name)
		raw, err := json.Marshal(db.Bucket{Name: name, Location: loc})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/buckets", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		service.router.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var b db.Bucket
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &b))
		require.NoError(t, filesystem.IndexBucket(b.Name))
		return b
	}
	docs := createBucket("docs")
	archive := createBucket("archive")

	writeFile := func(vpath, content string) {
		t.Helper()
		f, err := filesystem.Create(vpath)
		require.NoError(t, err)
		_, err = f.Write([]byte(content))
		require.NoError(t, err)
		require.NoError(t, f.Close())
	}

	writeFile("/docs/notes.txt", "hello")
	writeFile("/docs/conflict.txt", "keep")
	require.NoError(t, filesystem.MkdirAll("/docs/folder/sub", 0o755))
	writeFile("/docs/folder/sub/item.txt", "nested")

	notesOrig, err := database.GetFile(docs.ID, "/notes.txt")
	require.NoError(t, err)

	renameURL := func(src, dst string) string {
		q := url.Values{}
		q.Set("rename", "1")
		q.Set("source", src)
		q.Set("file", dst)
		return "/file/?" + q.Encode()
	}
	moveURL := func(src, dst string) string {
		q := url.Values{}
		q.Set("move", "1")
		q.Set("source", src)
		q.Set("file", dst)
		return "/file/?" + q.Encode()
	}
	parseErr := func(resp *httptest.ResponseRecorder) Error {
		t.Helper()
		var e Error
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &e), resp.Body.String())
		return e
	}

	// Rename validation errors.
	r := doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/folder/notes.txt"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "重命名只能在同一目录内进行", parseErr(r).Err)

	r = doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/bad:name.txt"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "请输入有效的文件或文件夹名称", parseErr(r).Err)

	r = doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/notes.txt"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "新名称与原名称相同", parseErr(r).Err)

	r = doReq(http.MethodPost, renameURL("/docs/missing.txt", "/docs/new.txt"))
	require.Equal(t, http.StatusNotFound, r.Code)
	require.Equal(t, "源文件或文件夹已不存在", parseErr(r).Err)

	// Rename conflicts (both existing file and existing folder must return 409).
	r = doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/conflict.txt"))
	require.Equal(t, http.StatusConflict, r.Code)
	require.Equal(t, "当前目录已存在同名文件或文件夹", parseErr(r).Err)

	r = doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/folder"))
	require.Equal(t, http.StatusConflict, r.Code)
	require.Equal(t, "当前目录已存在同名文件或文件夹", parseErr(r).Err)
	require.FileExists(t, filepath.Join(docs.Location, "notes.txt"))

	// Rename file succeeds and preserves file ID.
	r = doReq(http.MethodPost, renameURL("/docs/notes.txt", "/docs/renamed.md"))
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	renamedRow, err := database.GetFile(docs.ID, "/renamed.md")
	require.NoError(t, err)
	require.Equal(t, notesOrig.ID, renamedRow.ID)
	require.Equal(t, ".md", renamedRow.Ext)

	// Case-only rename succeeds.
	r = doReq(http.MethodPost, renameURL("/docs/renamed.md", "/docs/Renamed.md"))
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	renamedRow, err = database.GetFile(docs.ID, "/Renamed.md")
	require.NoError(t, err)
	require.Equal(t, notesOrig.ID, renamedRow.ID)

	// Move error cases.
	r = doReq(http.MethodPost, moveURL("/docs/folder", "/docs/folder/sub"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "不能将文件夹移动到自身或其子目录中", parseErr(r).Err)

	r = doReq(http.MethodPost, moveURL("/docs/Renamed.md", "/docs"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "目标目录与当前位置相同", parseErr(r).Err)

	r = doReq(http.MethodPost, moveURL("/docs/Renamed.md", "/docs/nonexistent"))
	require.Equal(t, http.StatusNotFound, r.Code)
	require.Equal(t, "目标目录已不存在", parseErr(r).Err)

	r = doReq(http.MethodPost, moveURL("/docs/Renamed.md", "/docs/conflict.txt"))
	require.Equal(t, http.StatusBadRequest, r.Code)
	require.Equal(t, "目标路径不是文件夹", parseErr(r).Err)

	// Move file into subfolder, then back to bucket root.
	r = doReq(http.MethodPost, moveURL("/docs/Renamed.md", "/docs/folder"))
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	movedRow, err := database.GetFile(docs.ID, "/folder/Renamed.md")
	require.NoError(t, err)
	require.Equal(t, notesOrig.ID, movedRow.ID)

	// Move conflict when target directory already has an entry with the same name.
	writeFile("/docs/Renamed.md", "existing")
	r = doReq(http.MethodPost, moveURL("/docs/folder/Renamed.md", "/docs"))
	require.Equal(t, http.StatusConflict, r.Code)
	require.Equal(t, "目标目录中已存在同名文件或文件夹", parseErr(r).Err)

	// Move folder across buckets to archive root.
	itemOrig, err := database.GetFile(docs.ID, "/folder/sub/item.txt")
	require.NoError(t, err)
	r = doReq(http.MethodPost, moveURL("/docs/folder", "/archive"))
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	movedItem, err := database.GetFile(archive.ID, "/folder/sub/item.txt")
	require.NoError(t, err)
	require.Equal(t, itemOrig.ID, movedItem.ID)
	require.Equal(t, archive.ID, movedItem.BucketID)
	require.FileExists(t, filepath.Join(archive.Location, "folder", "sub", "item.txt"))

	// File event records cross-bucket move.
	events, err := database.ListFileEvents(context.Background(), db.FileEventQuery{
		After: 0,
		Types: []string{db.FileEventMoved},
	})
	require.NoError(t, err)
	require.NotEmpty(t, events.Events)
	last := events.Events[len(events.Events)-1]
	require.Equal(t, "docs", last.FromBucket)
	require.Equal(t, "/folder", last.FromPath)
	require.Equal(t, "archive", last.Bucket)
	require.Equal(t, "/folder", last.Path)

	// Offline destination bucket returns 409 Conflict.
	require.NoError(t, os.Remove(filepath.Join(archive.Location, fs.BucketMarkerName)))
	r = doReq(http.MethodPost, moveURL("/docs/conflict.txt", "/archive"))
	require.Equal(t, http.StatusConflict, r.Code)
	require.FileExists(t, filepath.Join(docs.Location, "conflict.txt"))
}

func TestFileMkdirHTTP(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	filesystem := fs.NewFS(database)
	service := New()
	service.Register("/api/", NewAPIService(NewAPIImpl(database)))
	service.Register("/file/", NewFileService(filesystem))

	loc := filepath.Join(t.TempDir(), "docs")
	raw, err := json.Marshal(db.Bucket{Name: "docs", Location: loc})
	require.NoError(t, err)
	createResp := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/api/buckets", bytes.NewReader(raw))
	createReq.Header.Set("Content-Type", "application/json")
	service.router.ServeHTTP(createResp, createReq)
	require.Equal(t, http.StatusOK, createResp.Code, createResp.Body.String())
	var docs db.Bucket
	require.NoError(t, json.Unmarshal(createResp.Body.Bytes(), &docs))
	require.NoError(t, filesystem.IndexBucket(docs.Name))

	f, err := filesystem.Create("/docs/existing.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	doMkdir := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		q := url.Values{}
		q.Set("dir", "1")
		q.Set("file", target)
		req := httptest.NewRequest(http.MethodPost, "/file/?"+q.Encode(), nil)
		resp := httptest.NewRecorder()
		service.router.ServeHTTP(resp, req)
		return resp
	}
	parseErr := func(resp *httptest.ResponseRecorder) Error {
		t.Helper()
		var e Error
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &e), resp.Body.String())
		return e
	}

	// Create folder in bucket root and nested subfolder.
	r := doMkdir("/docs/projects")
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	require.DirExists(t, filepath.Join(docs.Location, "projects"))
	row, err := database.GetFile(docs.ID, "/projects")
	require.NoError(t, err)
	require.True(t, row.IsDir)
	require.Equal(t, "/", row.Directory)

	r = doMkdir("/docs/projects/2026")
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	require.DirExists(t, filepath.Join(docs.Location, "projects", "2026"))
	nested, err := database.GetFile(docs.ID, "/projects/2026")
	require.NoError(t, err)
	require.True(t, nested.IsDir)
	require.Equal(t, "/projects", nested.Directory)

	// Invalid names and paths return 400.
	for _, invalid := range []string{"", "/", "/docs", "/docs/bad:name", "/docs/../escape", "/docs/   "} {
		r = doMkdir(invalid)
		require.Equal(t, http.StatusBadRequest, r.Code, invalid)
		require.Equal(t, "请输入有效的文件夹名称", parseErr(r).Err, invalid)
	}

	// Existing folder and existing file both return 409.
	r = doMkdir("/docs/projects")
	require.Equal(t, http.StatusConflict, r.Code)
	require.Equal(t, "当前目录已存在同名文件或文件夹", parseErr(r).Err)

	r = doMkdir("/docs/existing.txt")
	require.Equal(t, http.StatusConflict, r.Code)
	require.Equal(t, "当前目录已存在同名文件或文件夹", parseErr(r).Err)

	// Missing parent directory returns 404.
	r = doMkdir("/docs/missing/child")
	require.Equal(t, http.StatusNotFound, r.Code)
	require.Equal(t, "父目录已不存在", parseErr(r).Err)

	// Protected paths return 403.
	for _, protected := range []string{"/docs/.tmp", "/docs/" + fs.BucketMarkerName} {
		r = doMkdir(protected)
		require.Equal(t, http.StatusForbidden, r.Code, protected)
		require.Equal(t, "没有创建文件夹的权限", parseErr(r).Err, protected)
	}

	// Offline bucket returns 409 Conflict.
	require.NoError(t, os.Remove(filepath.Join(docs.Location, fs.BucketMarkerName)))
	r = doMkdir("/docs/after-offline")
	require.Equal(t, http.StatusConflict, r.Code)
	_, err = os.Stat(filepath.Join(docs.Location, "after-offline"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
