package pprof

import (
	"errors"
	"net/http"
	_ "net/http/pprof"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/log"
)

var (
	svc      *http.Server
	m        sync.Mutex
	profiles *http.ServeMux
)

func Start(addr string, middleware ...func(http.Handler) http.Handler) {
	m.Lock()
	defer m.Unlock()

	if svc != nil {
		if svc.Addr == addr {
			return
		}

		svc.Close()
		svc = nil
	}

	if profiles == nil {
		profiles = http.DefaultServeMux
		http.DefaultServeMux = http.NewServeMux()
	}
	var handler http.Handler = profiles
	for _, wrap := range middleware {
		handler = wrap(handler)
	}
	const (
		readTimeout  = time.Minute
		writeTimeout = 5 * time.Minute
	)
	server := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
	}
	svc = server

	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("debug fail:", err)
		}
	}()
}

func Stop() {
	m.Lock()
	defer m.Unlock()

	if svc != nil {
		svc.Close()
		svc = nil
	}
}
