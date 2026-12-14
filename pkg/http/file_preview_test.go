package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func previewFile(name, data string) *httptest.ResponseRecorder {
	path := "/docs/" + name
	service := NewFileService(&mockFileSystem{files: map[string]*mockFile{
		path: newMockFile(false, name, []byte(data)),
	}})
	response := httptest.NewRecorder()
	service.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?preview=1", nil))
	return response
}

func TestTextPreviewByContent(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"aaa", "中文\n\ttext", "中文\n\ttext"},
		{"bbb.conf", "[server]\r\nport=8000", "[server]\r\nport=8000"},
		{"ccc.json", "{\n  \"a\": true\n}", "{\n  \"a\": true\n}"},
		{"README.md", "# 文档\n\n**原文**", "# 文档\n\n**原文**"},
		{"page.html", "<script>alert(1)</script>", "<script>alert(1)</script>"},
		{"empty", "", ""},
		{"file.bin", "\ufeffhello", "hello"},
		{"le.txt", "\xff\xfe\x2d\x4e\x87\x65", "中文"},
		{"be.txt", "\xfe\xff\x4e\x2d\x65\x87", "中文"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := previewFile(tt.name, tt.data)
			require.Equal(t, http.StatusOK, res.Code)
			require.Equal(t, "text/plain; charset=utf-8", res.Header().Get("Content-Type"))
			require.Contains(t, res.Header().Get("Content-Disposition"), "inline")
			require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
			require.Contains(t, res.Header().Get("Content-Security-Policy"), "sandbox")
			require.Empty(t, res.Header().Get("X-Preview-Truncated"))
			require.Equal(t, tt.want, res.Body.String())
		})
	}
}

func TestTextPreviewRejectsBinary(t *testing.T) {
	for _, data := range []string{
		"PK\x03\x04", "%PDF-1.4\n", "bad\xff", "incomplete\xe4\xb8",
		strings.Repeat("text", 512) + "\x00", strings.Repeat("x", 1024) + "\x01",
		"\xff\xfea\x00\x00\x00",
	} {
		res := previewFile("misleading.txt", data)
		require.Equal(t, http.StatusUnsupportedMediaType, res.Code)
		require.Empty(t, res.Body.String())
	}
}

func TestTextPreviewLimit(t *testing.T) {
	exact := strings.Repeat("a", maxTextPreviewBytes)
	res := previewFile("log", exact)
	require.Equal(t, http.StatusOK, res.Code)
	require.Empty(t, res.Header().Get("X-Preview-Truncated"))
	require.Equal(t, exact, res.Body.String())

	for split := 0; split < 4; split++ {
		prefix := exact[:len(exact)-split]
		res := previewFile("log", prefix+"📁more")
		require.Equal(t, http.StatusOK, res.Code)
		require.Equal(t, "1", res.Header().Get("X-Preview-Truncated"))
		require.Equal(t, prefix, res.Body.String())
	}
}
