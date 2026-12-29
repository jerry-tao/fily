package media

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type subtitleTransport func(*http.Request) (*http.Response, error)

func (f subtitleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestASSRTSelectsSubtitleFromArchive(t *testing.T) {
	const subtitle = "1\n00:00:01,000 --> 00:00:02,000\n测试字幕\n"
	encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(subtitle))
	require.NoError(t, err)
	client := subtitleClient{id: "assrt", key: "test-token", http: &http.Client{
		Transport: subtitleTransport(func(req *http.Request) (*http.Response, error) {
			var body string
			switch req.URL.Path {
			case "/v1/sub/search":
				require.Equal(t, "Bearer test-token", req.Header.Get("Authorization"))
				require.Equal(t, "1", req.URL.Query().Get("filelist"))
				body = `{"status":0,"sub":{"subs":[{"id":123456,"videoname":"Sample.WEB-DL","lang":{"langlist":{"langchs":true}},"filelist":[{"f":"sample.idx"},{"f":"sample.srt"}]}]}}`
			case "/v1/sub/detail":
				require.Equal(t, "123456", req.URL.Query().Get("id"))
				body = `{"status":0,"sub":{"subs":[{"id":123456,"filename":"sample.zip","filelist":[{"f":"sample.idx"},{"f":"sample.srt","url":"http://file0.assrt.net/onthefly/sample.srt"}]}]}}`
			case "/onthefly/sample.srt":
				require.Equal(t, "https", req.URL.Scheme)
				require.Empty(t, req.Header.Get("Authorization"))
				body = string(encoded)
			default:
				t.Fatalf("unexpected request %s", req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	}}
	ctx := context.Background()
	candidates, err := client.searchASSRT(ctx, "Sample", false)
	require.NoError(t, err)
	require.Equal(t, []SubtitleCandidate{{ID: 123456, File: 1, Name: "sample.srt", Release: "Sample.WEB-DL", Language: "zh-cn"}}, candidates)
	raw, ext, err := client.download(ctx, SubtitleDownload{ID: 123456, File: 1, Name: "sample.srt", Language: "zh-cn"})
	require.NoError(t, err)
	decoded, err := subtitleText(raw, ext, "zh-cn")
	require.NoError(t, err)
	require.Equal(t, subtitle, string(decoded))
	_, _, err = client.download(ctx, SubtitleDownload{ID: 123456, File: 1, Name: "another.srt"})
	require.ErrorIs(t, err, errSubtitleDownload)
}

func TestASSRTHandlesPHPStyleEmptyArraysAndObjects(t *testing.T) {
	client := subtitleClient{id: "assrt", key: "test-token", http: &http.Client{
		Transport: subtitleTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Query().Get("q") {
			case "empty":
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"status":0,"sub":{"subs":{}}}`)),
				}, nil
			case "mixed":
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(
						`{"status":0,"sub":{"subs":[{"id":1,"native_name":"A","lang":{"desc":"","langlist":[]},"filelist":{}},{"id":2,"native_name":"B","lang":[],"filelist":[{"f":"b.srt"}]}]}}`,
					)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Body:       io.NopCloser(strings.NewReader(`{"status":20001,"errmsg":"invalid token"}`)),
				}, nil
			}
		}),
	}}
	ctx := context.Background()
	empty, err := client.searchASSRT(ctx, "empty", false)
	require.NoError(t, err)
	require.Empty(t, empty)

	mixed, err := client.searchASSRT(ctx, "mixed", false)
	require.NoError(t, err)
	require.Equal(t, []SubtitleCandidate{
		{ID: 1, File: -1, Name: "A"},
		{ID: 2, File: 0, Name: "b.srt"},
	}, mixed)

	_, err = client.searchASSRT(ctx, "bad-token", false)
	require.EqualError(t, err, "ASSRT Token 无效")
}

func TestOpenSubtitlesUsesFileIDAndKeepsCredentialsOffDownload(t *testing.T) {
	client := subtitleClient{id: "opensubtitles", key: "test-key", http: &http.Client{
		Transport: subtitleTransport(func(req *http.Request) (*http.Response, error) {
			var body string
			switch req.URL.Path {
			case "/api/v1/subtitles":
				require.Equal(t, "test-key", req.Header.Get("Api-Key"))
				require.Equal(t, "345", req.URL.Query().Get("imdb_id"))
				body = `{"data":[{"attributes":{"release":"Sample","language":"ze","moviehash_match":true,"files":[{"file_id":234,"file_name":"sample"}]}}]}`
			case "/api/v1/download":
				require.Equal(t, "test-key", req.Header.Get("Api-Key"))
				require.Equal(t, http.MethodPost, req.Method)
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.JSONEq(t, `{"file_id":234,"sub_format":"srt"}`, string(raw))
				body = `{"link":"https://www.opensubtitles.com/download/subfile/sample.srt"}`
			case "/download/subfile/sample.srt":
				require.Empty(t, req.Header.Get("Api-Key"))
				body = "1\n00:00:01,000 --> 00:00:02,000\nSample\n"
			default:
				t.Fatalf("unexpected request %s", req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	}}
	ctx := context.Background()
	candidates, err := client.searchOpenSubtitles(ctx, url.Values{"imdb_id": {"345"}})
	require.NoError(t, err)
	require.Equal(t, []SubtitleCandidate{{ID: 234, Name: "sample", Release: "Sample", Language: "ze", HashMatch: true}}, candidates)
	raw, ext, err := client.download(ctx, SubtitleDownload{ID: 234})
	require.NoError(t, err)
	require.Equal(t, ".srt", ext)
	require.Contains(t, string(raw), "Sample")
	_, err = client.downloadFile(ctx, "https://unrelated.example/sub.srt")
	require.ErrorIs(t, err, errSubtitleDownload)
}

func TestDownloadedSubtitleAppearsAsSidecarWithoutOverwrite(t *testing.T) {
	root := t.TempDir()
	name := "Sample.zh-cn.fily-opensubtitles-234-0.srt"
	target := filepath.Join(root, name)
	data := "1\n00:00:01,000 --> 00:00:02,000\nSample\n"
	put(t, root, "Sample.mkv", "video")
	s, _ := testService(t)
	s.SetSubtitleCredentials("", "test-key")
	nextSubtitle := data
	s.subtitleHTTP = &http.Client{Transport: subtitleTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/api/v1/download":
			body = `{"link":"https://www.opensubtitles.com/download/subfile/sample.srt"}`
		case "/download/subfile/sample.srt":
			body = nextSubtitle
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	sourceID := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, sourceID, "", "ready")
	items, err := s.Catalog("movie", "Sample", 0)
	require.NoError(t, err)
	require.Len(t, items, 1)

	selection := SubtitleDownload{ID: 234, Language: "zh-cn"}
	track, err := s.DownloadSubtitle(context.Background(), 0, items[0].ID, "opensubtitles", selection)
	require.NoError(t, err)
	require.Equal(t, externalSubtitleTrack(name, ".srt", "zh-cn"), track)
	nextSubtitle = strings.Replace(data, "Sample", "Changed", 1)
	_, err = s.DownloadSubtitle(context.Background(), 0, items[0].ID, "opensubtitles", selection)
	require.ErrorIs(t, err, ErrSubtitleExists)
	onDisk, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, data, string(onDisk))
	tracks, err := sidecarsByPath(filepath.Join(root, "Sample.mkv"))
	require.NoError(t, err)
	require.Equal(t, []Track{track}, tracks)
}
