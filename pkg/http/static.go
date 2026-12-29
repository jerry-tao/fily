package http

import (
	"bytes"
	"io"
	iofs "io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// StaticSiteFS serves the exported Next.js site and maps deep client-side
// routes back to the nearest exported route shell (for example
// /files/123/sub/dir -> /files/index.html and its RSC payload).
func StaticSiteFS(fsys iofs.FS) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			http.NotFound(writer, request)
			return
		}
		decoded, err := url.PathUnescape(request.URL.EscapedPath())
		if err != nil {
			http.NotFound(writer, request)
			return
		}
		clean := path.Clean("/" + decoded)
		for _, prefix := range []string{"/api/", "/file/", "/webdav/"} {
			if strings.HasPrefix(decoded, prefix) || strings.HasPrefix(clean, prefix) {
				http.NotFound(writer, request)
				return
			}
		}
		if name := findStaticFile(fsys, clean); name != "" {
			if serveStaticFile(writer, request, fsys, name) {
				return
			}
		}
		if strings.HasSuffix(clean, ".txt") {
			if name := findNearestPayload(fsys, clean); name != "" {
				if serveStaticFile(writer, request, fsys, name) {
					return
				}
			}
		}
		if wantsHTML(request, clean) {
			if name := findNearestIndex(fsys, clean); name != "" {
				if serveStaticFile(writer, request, fsys, name) {
					return
				}
			}
		}
		http.NotFound(writer, request)
	})
}

func staticRelative(name string) string {
	trimmed := strings.TrimPrefix(path.Clean("/"+name), "/")
	if trimmed == "." {
		return ""
	}
	return trimmed
}

func isStaticFile(fsys iofs.FS, name string) bool {
	rel := staticRelative(name)
	if rel == "" {
		return false
	}
	info, err := iofs.Stat(fsys, rel)
	return err == nil && !info.IsDir()
}

func findStaticFile(fsys iofs.FS, name string) string {
	rel := staticRelative(name)
	statPath := rel
	if statPath == "" {
		statPath = "."
	}
	info, err := iofs.Stat(fsys, statPath)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		index := path.Join(rel, "index.html")
		if isStaticFile(fsys, index) {
			return staticRelative(index)
		}
		return ""
	}
	return rel
}

func findNearestIndex(fsys iofs.FS, name string) string {
	current := path.Clean("/" + name)
	for {
		candidate := path.Join(current, "index.html")
		if isStaticFile(fsys, candidate) {
			return staticRelative(candidate)
		}
		if current == "/" || current == "." {
			return ""
		}
		parent := path.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

func findAncestorFile(fsys iofs.FS, directory, filename string) string {
	current := path.Clean("/" + directory)
	for {
		candidate := path.Join(current, filename)
		if isStaticFile(fsys, candidate) {
			return staticRelative(candidate)
		}
		if current == "/" || current == "." {
			return ""
		}
		parent := path.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

func findNearestPayload(fsys iofs.FS, name string) string {
	clean := path.Clean("/" + name)
	if strings.HasSuffix(clean, "/index.txt") {
		directory := strings.TrimSuffix(clean, "index.txt")
		return findAncestorFile(fsys, directory, "index.txt")
	}
	base := path.Base(clean)
	if strings.HasPrefix(base, "__next.") {
		return findAncestorFile(fsys, path.Dir(clean), base)
	}
	if strings.HasSuffix(clean, ".txt") {
		route := strings.TrimSuffix(clean, ".txt")
		return findAncestorFile(fsys, route, "index.txt")
	}
	return ""
}

func wantsHTML(request *http.Request, clean string) bool {
	accept := request.Header.Get("Accept")
	if strings.Contains(accept, "text/html") {
		return true
	}
	return path.Ext(clean) == "" && strings.Contains(accept, "*/*")
}

func staticContentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".html":
		return "text/html; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	}
	return mime.TypeByExtension(ext)
}

func serveStaticFile(writer http.ResponseWriter, request *http.Request, fsys iofs.FS, name string) bool {
	file, err := fsys.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	if contentType := staticContentType(name); contentType != "" {
		writer.Header().Set("Content-Type", contentType)
	}
	if seeker, ok := file.(io.ReadSeeker); ok {
		http.ServeContent(writer, request, info.Name(), info.ModTime(), seeker)
		return true
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return false
	}
	http.ServeContent(writer, request, info.Name(), info.ModTime(), bytes.NewReader(data))
	return true
}
