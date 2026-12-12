package http

import (
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/log"
)

// @title           Fily HTTP API
// @version         1.0
// @description     This is for fily api.
// @termsOfService  http://swagger.io/terms/

// @contact.name   API Support
// @contact.url    http://www.swagger.io/support
// @contact.email  support@swagger.io

// @license.name  Apache 2.0
// @license.url   http://www.apache.org/licenses/LICENSE-2.0.html

// @host      localhost:8000
// @BasePath  /

// @externalDocs.description  OpenAPI
// @externalDocs.url          https://swagger.io/resources/open-api/

func New() *Service {
	r := mux.NewRouter()
	r.Use(loggingMiddleware)

	return &Service{
		router: r,
	}
}

type Service struct {
	router *mux.Router
	server *http.Server
}

// Register registers a new handler for the given endpoint.
// If both /api/photos and /api are exist, /api/photos MUST register first.
func (s *Service) Register(endpoint string, handler http.Handler) {
	s.router.PathPrefix(endpoint).Handler(http.StripPrefix(strings.TrimSuffix(endpoint, "/"), handler))
}

func (s *Service) RegisterHandler(endpoint string, handler http.Handler) {
	s.router.PathPrefix(endpoint).Handler(handler)
}

func (s *Service) ListenAndServe(addr string) error {
	return s.HTTPServer(addr).ListenAndServe()
}

func (s *Service) HTTPServer(addr string) *http.Server {
	_ = s.router.Walk(func(route *mux.Route, router *mux.Router, ancestors []*mux.Route) error {
		log.Info(routeToString(route))
		return nil
	})

	log.Info("Listening on", addr)
	s.server = &http.Server{
		Addr:              addr,
		Handler:           s.router,
		ReadTimeout:       time.Hour,
		ReadHeaderTimeout: time.Minute,
	}

	return s.server
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		// Do stuff here
		now := time.Now()
		recorder := &statusRecorder{ResponseWriter: writer, statusCode: http.StatusOK}

		defer func() {
			log.Info(request.Method, request.URL.Path, "duration:", time.Since(now), "Code:", recorder.statusCode)
		}()
		// Call the next handler, which can be another middleware in the chain, or the final handler.
		next.ServeHTTP(recorder, request)
	})
}

type statusRecorder struct {
	count int
	http.ResponseWriter
	statusCode int
}

// Allow http.ResponseController to flush streaming responses through the logger.
func (rec *statusRecorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

// TODO 这里有时候会写两次，如果code是201？ 大概
func (rec *statusRecorder) WriteHeader(code int) {
	//defer func() {
	//	const size = 64 << 10
	//	buf := make([]byte, size)
	//	buf = buf[:runtime.Stack(buf, false)]
	//	log.Infof("stack trace: %s", buf)
	//}()
	rec.count++
	if rec.count > 1 {
		// webdav will call this multi times
		return
	}
	rec.statusCode = code
	rec.ResponseWriter.WriteHeader(code)
}

func routeToString(route *mux.Route) string {
	pathTemplate, _ := route.GetPathTemplate()
	pathRegexp, _ := route.GetPathRegexp()
	queriesTemplates, _ := route.GetQueriesTemplates()
	queriesRegexps, _ := route.GetQueriesRegexp()
	methods, _ := route.GetMethods()

	return strings.Join(methods, ",") +
		" " + pathTemplate +
		" " + pathRegexp +
		" " + strings.Join(queriesTemplates, ",") +
		" " + strings.Join(queriesRegexps, ",")
}
