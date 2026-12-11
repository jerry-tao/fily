package pprof

import (
	"testing"
)

func TestStartInitializesServer(t *testing.T) {
	addr := "localhost:8080"
	Start(addr)
	if svc == nil || svc.Addr != addr {
		t.Error("expected server to be initialized with correct address")
	}
	Stop()
}

func TestStartReusesExistingServer(t *testing.T) {
	addr := "localhost:8080"
	Start(addr)
	Start(addr)
	if svc == nil || svc.Addr != addr {
		t.Error("expected server to reuse existing instance with same address")
	}
	Stop()
}

func TestStartClosesPreviousServer(t *testing.T) {
	addr1 := "localhost:8080"
	addr2 := "localhost:9090"
	Start(addr1)
	Start(addr2)
	if svc == nil || svc.Addr != addr2 {
		t.Error("expected server to close previous instance and start new one with different address")
	}
	Stop()
}

func TestStopClosesServer(t *testing.T) {
	addr := "localhost:8080"
	Start(addr)
	Stop()
	if svc != nil {
		t.Error("expected server to be closed and set to nil")
	}
}
