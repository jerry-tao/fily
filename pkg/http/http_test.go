package http

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewServiceInitializesRouter(t *testing.T) {
	service := New()
	if service.router == nil {
		t.Error("expected router to be initialized, got nil")
	}
}

func TestNewServiceInitializesServer(t *testing.T) {
	service := New()
	if service.server != nil {
		t.Error("expected server to be nil initially, got non-nil")
	}
}

func TestRegisterAddsHandlerToRouter(t *testing.T) {
	service := New()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	service.Register("/test", handler)
	req, _ := http.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	service.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestListenAndServeStartsServer(t *testing.T) {
	service := New()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	service.Register("/test", handler)
	go func() {
		err := service.ListenAndServe(":28000")
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("unexpected error: %v", err)
		}
	}()
	time.Sleep(100 * time.Millisecond)
	resp, err := http.Get("http://localhost:28000/test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status NotFound, got %v", resp.StatusCode)
	}
	service.server.Close()
}

func TestLoggingMiddlewareLogsRequest(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	loggedHandler := loggingMiddleware(handler)
	req, _ := http.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	loggedHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestService_Register(t *testing.T) {
	service := New()
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("api"))
		w.WriteHeader(http.StatusOK)
	})

	v1 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("v1"))
		w.WriteHeader(http.StatusOK)
	})

	v2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("v2"))
		w.WriteHeader(http.StatusOK)
	})

	service.Register("/api/v1", v1)
	service.Register("/api", api)
	service.Register("/api/v2", v2)
	req, _ := http.NewRequest("GET", "/api", nil)
	rr := httptest.NewRecorder()
	service.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Body.String() != "api" {
		t.Errorf("expected body api, got %v", rr.Body.String())
	}

	req, _ = http.NewRequest("GET", "/api/v1", nil)
	rr = httptest.NewRecorder()
	service.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Body.String() != "v1" {
		t.Errorf("expected body v1, got %v", rr.Body.String())
	}

	// sub router after api will not be called
	req, _ = http.NewRequest("GET", "/api/v2", nil)
	rr = httptest.NewRecorder()
	service.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Body.String() != "api" {
		t.Errorf("expected body api, got %v", rr.Body.String())
	}
}
