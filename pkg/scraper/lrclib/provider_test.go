package lrclib

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler(w, r)
			return w.Result(), nil
		}),
	}
}

func TestFetchLyricsExactMatch(t *testing.T) {
	var gotClient string
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		gotClient = r.Header.Get("Lrclib-Client")
		if r.URL.Path == "/api/get" && r.URL.Query().Get("duration") == "269" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{
				"id": 42,
				"trackName": "晴天",
				"artistName": "周杰伦",
				"albumName": "叶惠美",
				"duration": 269,
				"syncedLyrics": "[00:28.00] 故事的小黄花",
				"plainLyrics": "故事的小黄花"
			}`))
			return
		}
		http.NotFound(w, r)
	})

	p := New(Options{BaseURL: "https://mock.lrc", HTTPClient: client})
	lyr, err := p.FetchLyrics(context.Background(), scraper.LookupRequest{
		Kind:        scraper.KindTrack,
		Title:       "晴天",
		Artist:      "周杰伦",
		Album:       "叶惠美",
		DurationSec: 269,
	})
	if err != nil {
		t.Fatalf("FetchLyrics failed: %v", err)
	}
	if gotClient != defaultUserAgent {
		t.Fatalf("unexpected Lrclib-Client header: %q", gotClient)
	}
	if lyr.Synced != "[00:28.00] 故事的小黄花" || lyr.Plain != "故事的小黄花" {
		t.Fatalf("unexpected lyrics: %+v", lyr)
	}
}

func TestFetchLyricsFallbackToSearch(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			http.NotFound(w, r)
		case "/api/search":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`[
				{"id": 1, "duration": 269, "plainLyrics": "纯文本版本"},
				{"id": 2, "duration": 270, "syncedLyrics": "[00:01.00] 同步版本", "plainLyrics": "同步版本"},
				{"id": 3, "duration": 400, "syncedLyrics": "[00:01.00] 时长不符"}
			]`))
		default:
			http.NotFound(w, r)
		}
	})

	p := New(Options{BaseURL: "https://mock.lrc", HTTPClient: client})
	lyr, err := p.FetchLyrics(context.Background(), scraper.LookupRequest{
		Kind:        scraper.KindTrack,
		Title:       "晴天",
		Artist:      "周杰伦",
		DurationSec: 269,
	})
	if err != nil {
		t.Fatalf("FetchLyrics fallback failed: %v", err)
	}
	if lyr.Synced != "[00:01.00] 同步版本" {
		t.Fatalf("expected synced match within duration tolerance, got %+v", lyr)
	}
}

func TestFetchLyricsNotFound(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`[]`))
			return
		}
		http.NotFound(w, r)
	})

	p := New(Options{BaseURL: "https://mock.lrc", HTTPClient: client})
	_, err := p.FetchLyrics(context.Background(), scraper.LookupRequest{
		Kind:   scraper.KindTrack,
		Title:  "不存在的歌",
		Artist: "未知",
	})
	if !errors.Is(err, scraper.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
