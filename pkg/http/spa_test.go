package http

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type mockFS struct {
	files map[string]mockSPAFileInfo
}

type mockSPAFile struct {
	content io.ReadSeeker
	info    mockSPAFileInfo
}

type mockSPAFileInfo struct {
	name    string
	isdir   bool
	content []byte
}

func (m *mockSPAFileInfo) Name() string {
	return m.name
}

func (m *mockSPAFileInfo) Size() int64 {
	return int64(len(m.content))
}

func (m *mockSPAFileInfo) Mode() fs.FileMode {
	return os.ModePerm
}

func (m *mockSPAFileInfo) ModTime() time.Time {
	return time.Now()
}

func (m *mockSPAFileInfo) IsDir() bool {
	return m.isdir
}

func (m *mockSPAFileInfo) Sys() any {
	return nil
}

func (m *mockSPAFile) Close() error {
	return nil
}

func (m *mockSPAFile) Read(p []byte) (n int, err error) {
	return m.content.Read(p)
}

func (m *mockSPAFile) Seek(offset int64, whence int) (int64, error) {
	return m.content.Seek(offset, whence)
}

func (m *mockSPAFile) Readdir(count int) ([]fs.FileInfo, error) {
	return nil, os.ErrNotExist
}

func (m *mockSPAFile) Stat() (fs.FileInfo, error) {
	return &m.info, nil
}

func (m *mockFS) Open(name string) (http.File, error) {
	content, ok := m.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return &mockSPAFile{
		info:    content,
		content: io.NewSectionReader(bytes.NewReader(content.content), 0, int64(len(content.content))),
	}, nil
}

func TestNewSPAHandlerReturnsHandlerInstance(t *testing.T) {
	staticFS := &mockFS{}
	handler := NewSPAHandler(staticFS)
	if handler == nil {
		t.Error("expected handler instance, got nil")
	}
}

func TestServeHTTPServesExistingFile(t *testing.T) {
	staticFS := &mockFS{
		files: map[string]mockSPAFileInfo{
			"/existingfile": {
				name:    "existingfile",
				isdir:   false,
				content: []byte("content"),
			},
		},
	}
	handler := NewSPAHandler(staticFS)
	req, _ := http.NewRequest("GET", "/existingfile", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Body.String() != "content" {
		t.Errorf("expected body content 'content', got %v", rr.Body.String())
	}
}

func TestServeHTTPServesIndexFileForNonExistingFile(t *testing.T) {
	staticFS := &mockFS{}
	handler := NewSPAHandler(staticFS)
	req, _ := http.NewRequest("GET", "/nonexistingfile", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}
