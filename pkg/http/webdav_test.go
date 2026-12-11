package http

import (
	"testing"

	"golang.org/x/net/webdav"
)

func TestNewWebDAVServerReturnsHandler(t *testing.T) {
	fs := webdav.NewMemFS()
	handler := NewWebDAVServer("/", fs)
	if handler == nil {
		t.Error("expected handler instance, got nil")
	}
}

func TestNewWebDAVServerUsesProvidedFileSystem(t *testing.T) {
	fs := webdav.NewMemFS()
	handler := NewWebDAVServer("/", fs).(*webdav.Handler)
	if handler.FileSystem != fs {
		t.Error("expected provided file system to be used")
	}
}
