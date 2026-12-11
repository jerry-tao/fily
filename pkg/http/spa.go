package http

import (
	"net/http"
)

const indexPath = "index.html"

func NewSPAHandler(staticFS http.FileSystem) http.Handler {
	return spaHandler{staticFS: staticFS, indexPath: indexPath}
}

// spaHandler implements the http.Handler interface, so we can use it
// to respond to HTTP requests. The path to the static directory and
// path to the index file within that static directory are used to
// serve the SPA in the given static directory.
type spaHandler struct {
	staticFS  http.FileSystem
	indexPath string
}

// ServeHTTP inspects the URL path to locate a file within the static dir
// on the SPA handler. If a file is found, it will be served. If not, the
// file located at the index path on the SPA handler will be served. This
// is suitable behavior for serving an SPA (single page application).
func (h spaHandler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	path := request.URL.Path

	// Check if the requested file exists
	file, err := h.staticFS.Open(path)
	if err != nil {
		// If the file doesn't exist, serve the index file
		http.ServeFile(writer, request, h.indexPath)
		return
	}
	defer file.Close()

	// If the file exists, serve it
	http.FileServer(h.staticFS).ServeHTTP(writer, request)
}
