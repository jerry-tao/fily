package scraper

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	proxyMu  sync.RWMutex
	proxyRaw string
	proxyURL *url.URL
)

type proxyContextKey struct{}
type proxyOverride struct {
	u *url.URL
}

func parseProxyURL(raw string) (string, *url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", nil, errors.New("无效的代理地址，请使用例如 http://127.0.0.1:7897 或 socks5://127.0.0.1:7897")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", nil, errors.New("代理协议仅支持 http、https 或 socks5")
	}
	return trimmed, parsed, nil
}

// WithProxyOverride returns a context that forces scraper HTTP clients to use
// raw (or direct/environment proxy if raw is empty) for requests made with this context.
func WithProxyOverride(ctx context.Context, raw string) (context.Context, error) {
	_, parsed, err := parseProxyURL(raw)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, proxyContextKey{}, proxyOverride{u: parsed}), nil
}

// SetProxyURL configures the global outbound proxy for all scraper HTTP clients.
// Passing an empty string clears the custom proxy and falls back to environment variables.
func SetProxyURL(raw string) error {
	trimmed, parsed, err := parseProxyURL(raw)
	if err != nil {
		return err
	}
	proxyMu.Lock()
	proxyRaw = trimmed
	proxyURL = parsed
	proxyMu.Unlock()
	return nil
}

// ProxyURL returns the currently configured scraper proxy URL, or empty if unset.
func ProxyURL() string {
	proxyMu.RLock()
	defer proxyMu.RUnlock()
	return proxyRaw
}

func resolveProxy(req *http.Request) (*url.URL, error) {
	if ov, ok := req.Context().Value(proxyContextKey{}).(proxyOverride); ok {
		if ov.u != nil {
			return ov.u, nil
		}
		return http.ProxyFromEnvironment(req)
	}
	proxyMu.RLock()
	u := proxyURL
	proxyMu.RUnlock()
	if u != nil {
		return u, nil
	}
	return http.ProxyFromEnvironment(req)
}

// NewHTTPClient returns an HTTP client whose transport dynamically honors SetProxyURL
// (falling back to HTTP_PROXY/HTTPS_PROXY environment variables when unset).
func NewHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = resolveProxy
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}
