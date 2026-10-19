package fs

import (
	"path/filepath"
	"testing"
)

func TestExt(t *testing.T) {
	paths := []string{
		"foo/bar/baz.js",
		"foo/bar/baz.js.map",
		"foo/bar/baz.mov",
		"foo/bar/baz.MOV",
	}
	for _, path := range paths {
		ext := filepath.Ext(path)
		t.Logf("path: %s, ext: %s", path, ext)
	}
}
