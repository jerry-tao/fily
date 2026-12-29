package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/scraper"
)

const (
	assrtAPI          = "https://api.assrt.net/v1"
	openSubtitlesAPI  = "https://api.opensubtitles.com/api/v1"
	maxSubtitleBytes  = 4 << 20
	subtitleUserAgent = "Fily v1.0"
)

var errSubtitleDownload = errors.New("字幕源未返回支持的文本字幕")

type subtitleProvider struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Website    string `json:"website"`
	Configured bool   `json:"configured"`
}

type SubtitleCandidate struct {
	ID        int    `json:"id"`
	File      int    `json:"file"`
	Name      string `json:"name"`
	Release   string `json:"release,omitempty"`
	Language  string `json:"language,omitempty"`
	HashMatch bool   `json:"hashMatch,omitempty"`
}

type SubtitleDownload struct {
	ID       int    `json:"id"`
	File     int    `json:"file"`
	Name     string `json:"name"`
	Language string `json:"language"`
}

type subtitleClient struct {
	id   string
	key  string
	http *http.Client
}

func (c subtitleClient) request(ctx context.Context, endpoint string, body []byte, allowed func(*url.URL) bool, authenticated bool) ([]byte, error) {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil || !allowed(req.URL) {
		return nil, errSubtitleDownload
	}
	req.Header.Set("User-Agent", subtitleUserAgent)
	if authenticated {
		req.Header.Set("Accept", "application/json")
		if c.id == "assrt" {
			req.Header.Set("Authorization", "Bearer "+c.key)
		} else {
			req.Header.Set("Api-Key", c.key)
		}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := *c.http
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowed(next.URL) || (authenticated && next.URL.Host != via[0].URL.Host) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接字幕源")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("字幕源拒绝请求，请检查密钥或下载权限")
	case http.StatusTooManyRequests:
		return nil, scraper.ErrRateLimited
	case http.StatusNotFound:
		return nil, scraper.ErrNotFound
	}
	if res.StatusCode != http.StatusOK && !(c.id == "assrt" && authenticated && res.StatusCode == http.StatusBadRequest) {
		return nil, fmt.Errorf("字幕源请求失败（HTTP %d）", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxSubtitleBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxSubtitleBytes {
		return nil, errors.New("字幕源响应为空、过大或读取失败")
	}
	return data, nil
}

func (c subtitleClient) api(ctx context.Context, endpoint string, body []byte, out any) error {
	host := "api.opensubtitles.com"
	if c.id == "assrt" {
		host = "api.assrt.net"
	}
	data, err := c.request(ctx, endpoint, body, func(u *url.URL) bool {
		return subtitleHTTPS(u) && u.Hostname() == host
	}, true)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, out) != nil {
		return errors.New("字幕源返回了无效的响应")
	}
	return nil
}

func subtitleHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}

func (c subtitleClient) downloadFile(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, errSubtitleDownload
	}
	// ASSRT still returns some links with the legacy HTTP scheme.
	if c.id == "assrt" && u.Scheme == "http" && u.Port() == "" {
		u.Scheme = "https"
	}
	return c.request(ctx, u.String(), nil, func(u *url.URL) bool {
		if !subtitleHTTPS(u) {
			return false
		}
		host := u.Hostname()
		if c.id == "assrt" {
			return host == "assrt.net" || strings.HasSuffix(host, ".assrt.net")
		}
		return host == "opensubtitles.com" || strings.HasSuffix(host, ".opensubtitles.com") || host == "dl.opensubtitles.org"
	}, false)
}

type assrtFile struct {
	Name string `json:"f"`
	URL  string `json:"url"`
}

type assrtFileList []assrtFile

func (l *assrtFileList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] == '[' {
		var list []assrtFile
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return err
		}
		*l = list
		return nil
	}
	if trimmed[0] == '{' {
		var byKey map[string]assrtFile
		if err := json.Unmarshal(trimmed, &byKey); err != nil {
			return err
		}
		list := make([]assrtFile, 0, len(byKey))
		for _, item := range byKey {
			list = append(list, item)
		}
		*l = list
		return nil
	}
	*l = nil
	return nil
}

type assrtLangMap map[string]bool

func (m *assrtLangMap) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] == '[' {
		*m = nil
		return nil
	}
	if trimmed[0] == '{' {
		var raw map[string]bool
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			var loose map[string]any
			if err := json.Unmarshal(trimmed, &loose); err != nil {
				return err
			}
			raw = make(map[string]bool, len(loose))
			for k, v := range loose {
				if b, ok := v.(bool); ok {
					raw[k] = b
				}
			}
		}
		*m = raw
		return nil
	}
	*m = nil
	return nil
}

type assrtLang struct {
	Desc string       `json:"desc"`
	List assrtLangMap `json:"langlist"`
}

func (l *assrtLang) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		*l = assrtLang{}
		return nil
	}
	type alias assrtLang
	var decoded alias
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return err
	}
	*l = assrtLang(decoded)
	return nil
}

type assrtSub struct {
	ID       int           `json:"id"`
	Name     string        `json:"native_name"`
	Release  string        `json:"videoname"`
	Filename string        `json:"filename"`
	URL      string        `json:"url"`
	Files    assrtFileList `json:"filelist"`
	Lang     assrtLang     `json:"lang"`
}

type assrtSubList []assrtSub

func (l *assrtSubList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] == '[' {
		var list []assrtSub
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return err
		}
		*l = list
		return nil
	}
	if trimmed[0] == '{' {
		var byKey map[string]assrtSub
		if err := json.Unmarshal(trimmed, &byKey); err != nil {
			return err
		}
		list := make([]assrtSub, 0, len(byKey))
		for _, item := range byKey {
			list = append(list, item)
		}
		*l = list
		return nil
	}
	*l = nil
	return nil
}

type assrtSubBlock struct {
	Subs assrtSubList `json:"subs"`
}

func (b *assrtSubBlock) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{' {
		*b = assrtSubBlock{}
		return nil
	}
	type alias assrtSubBlock
	var decoded alias
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return err
	}
	*b = assrtSubBlock(decoded)
	return nil
}

type assrtResponse struct {
	Status int           `json:"status"`
	Sub    assrtSubBlock `json:"sub"`
}

func (c subtitleClient) assrt(ctx context.Context, action string, query url.Values) (assrtResponse, error) {
	var response assrtResponse
	err := c.api(ctx, assrtAPI+"/sub/"+action+"?"+query.Encode(), nil, &response)
	if err != nil {
		return response, err
	}
	switch response.Status {
	case 0:
		return response, nil
	case 20001:
		return response, errors.New("ASSRT Token 无效")
	case 30900:
		return response, scraper.ErrRateLimited
	default:
		return response, fmt.Errorf("ASSRT 请求失败（%d）", response.Status)
	}
}

func (c subtitleClient) searchASSRT(ctx context.Context, query string, isFilename bool) ([]SubtitleCandidate, error) {
	params := url.Values{"q": {query}, "filelist": {"1"}}
	if isFilename {
		params.Set("is_file", "1")
	}
	response, err := c.assrt(ctx, "search", params)
	if err != nil {
		return nil, err
	}
	results := []SubtitleCandidate{}
	for _, sub := range response.Sub.Subs {
		if sub.ID <= 0 {
			continue
		}
		lang := sub.Lang.Desc
		switch {
		case sub.Lang.List["langdou"] && (sub.Lang.List["langchs"] || sub.Lang.List["langcht"]):
			lang = "ze"
		case sub.Lang.List["langchs"] && !sub.Lang.List["langcht"]:
			lang = "zh-cn"
		case sub.Lang.List["langcht"] && !sub.Lang.List["langchs"]:
			lang = "zh-tw"
		case sub.Lang.List["langchs"] || sub.Lang.List["langcht"]:
			lang = "zh"
		}
		if len(sub.Files) == 0 {
			results = append(results, SubtitleCandidate{ID: sub.ID, File: -1, Name: sub.Name, Release: sub.Release, Language: lang})
		}
		for i, file := range sub.Files {
			if subtitleExtension(file.Name) != "" {
				results = append(results, SubtitleCandidate{ID: sub.ID, File: i, Name: file.Name, Release: sub.Release, Language: lang})
			}
		}
		if len(results) >= 80 {
			return results[:80], nil
		}
	}
	return results, nil
}

func (c subtitleClient) searchOpenSubtitles(ctx context.Context, params url.Values) ([]SubtitleCandidate, error) {
	var response struct {
		Data []struct {
			Attributes struct {
				Release   string `json:"release"`
				Language  string `json:"language"`
				HashMatch bool   `json:"moviehash_match"`
				Files     []struct {
					ID   int    `json:"file_id"`
					Name string `json:"file_name"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.api(ctx, openSubtitlesAPI+"/subtitles?"+params.Encode(), nil, &response); err != nil {
		return nil, err
	}
	results := []SubtitleCandidate{}
	for _, sub := range response.Data {
		a := sub.Attributes
		for _, file := range a.Files {
			if file.ID > 0 {
				results = append(results, SubtitleCandidate{ID: file.ID, Name: file.Name, Release: a.Release, Language: a.Language, HashMatch: a.HashMatch})
			}
		}
		if len(results) >= 80 {
			return results[:80], nil
		}
	}
	return results, nil
}

func (c subtitleClient) download(ctx context.Context, selection SubtitleDownload) ([]byte, string, error) {
	var link, ext string
	if c.id == "assrt" {
		response, err := c.assrt(ctx, "detail", url.Values{"id": {strconv.Itoa(selection.ID)}})
		if err != nil {
			return nil, "", err
		}
		for _, sub := range response.Sub.Subs {
			if sub.ID != selection.ID {
				continue
			}
			if selection.File >= 0 && selection.File < len(sub.Files) {
				file := sub.Files[selection.File]
				if file.Name == selection.Name {
					link, ext = file.URL, subtitleExtension(file.Name)
				}
			}
			if selection.File == -1 {
				switch {
				case len(sub.Files) == 1 && sub.Files[0].URL != "":
					link, ext = sub.Files[0].URL, subtitleExtension(sub.Files[0].Name)
				default:
					link, ext = sub.URL, subtitleExtension(sub.Filename)
				}
			}
			break
		}
	} else {
		body := fmt.Appendf(nil, `{"file_id":%d,"sub_format":"srt"}`, selection.ID)
		var response struct {
			Link string `json:"link"`
		}
		if err := c.api(ctx, openSubtitlesAPI+"/download", body, &response); err != nil {
			return nil, "", err
		}
		link, ext = response.Link, ".srt"
	}
	if link == "" || ext == "" {
		return nil, "", errSubtitleDownload
	}
	raw, err := c.downloadFile(ctx, link)
	return raw, ext, err
}

func subtitleExtension(name string) string {
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".srt", ".ass", ".ssa", ".vtt":
		return ext
	}
	return ""
}
