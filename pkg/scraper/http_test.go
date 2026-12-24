package scraper

import (
	"context"
	"net/http"
	"testing"
)

func TestSetProxyURL(t *testing.T) {
	t.Cleanup(func() { _ = SetProxyURL("") })

	if err := SetProxyURL("http://127.0.0.1:7897"); err != nil {
		t.Fatalf("SetProxyURL valid http failed: %v", err)
	}
	if ProxyURL() != "http://127.0.0.1:7897" {
		t.Fatalf("unexpected ProxyURL: %q", ProxyURL())
	}
	req, _ := http.NewRequest(http.MethodGet, "https://musicbrainz.org/ws/2/release", nil)
	got, err := resolveProxy(req)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7897" {
		t.Fatalf("unexpected resolved proxy: %v, %v", got, err)
	}

	if err := SetProxyURL("socks5://127.0.0.1:7897"); err != nil {
		t.Fatalf("SetProxyURL valid socks5 failed: %v", err)
	}
	if err := SetProxyURL("ftp://127.0.0.1:21"); err == nil {
		t.Fatalf("expected error for unsupported scheme")
	}
	if err := SetProxyURL(""); err != nil {
		t.Fatalf("SetProxyURL clear failed: %v", err)
	}
	if ProxyURL() != "" {
		t.Fatalf("expected empty ProxyURL after clear")
	}

	// Context override takes precedence over global proxy.
	if err := SetProxyURL("http://127.0.0.1:7897"); err != nil {
		t.Fatalf("SetProxyURL: %v", err)
	}
	ovCtx, err := WithProxyOverride(context.Background(), "socks5://127.0.0.1:1080")
	if err != nil {
		t.Fatalf("WithProxyOverride: %v", err)
	}
	ovReq, _ := http.NewRequestWithContext(ovCtx, http.MethodGet, "https://example.com", nil)
	got, err = resolveProxy(ovReq)
	if err != nil || got == nil || got.String() != "socks5://127.0.0.1:1080" {
		t.Fatalf("expected context override proxy, got %v, %v", got, err)
	}
}
