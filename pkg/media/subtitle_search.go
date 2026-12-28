package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/scraper"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

var subtitleLanguage = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z0-9]{2,8}){0,2}$`)

func (s *Service) SetSubtitleCredentials(assrtToken, openSubtitlesKey string) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.assrtToken = strings.TrimSpace(assrtToken)
	s.openSubtitlesKey = strings.TrimSpace(openSubtitlesKey)
}

func (s *Service) SubtitleProviders() []subtitleProvider {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	return []subtitleProvider{
		{ID: "assrt", Name: "ASSRT", Website: "https://assrt.net/", Configured: s.assrtToken != ""},
		{ID: "opensubtitles", Name: "OpenSubtitles.com", Website: "https://www.opensubtitles.com/", Configured: s.openSubtitlesKey != ""},
	}
}

func (s *Service) subtitleClient(provider string) (subtitleClient, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	var key string
	switch provider {
	case "assrt":
		key = s.assrtToken
	case "opensubtitles":
		key = s.openSubtitlesKey
	default:
		return subtitleClient{}, ErrTrack
	}
	if key == "" {
		return subtitleClient{}, scraper.ErrNotConfigured
	}
	return subtitleClient{id: provider, key: key, http: s.subtitleHTTP}, nil
}

func (s *Service) SearchSubtitles(ctx context.Context, id, provider, query, language string) ([]SubtitleCandidate, error) {
	client, err := s.subtitleClient(provider)
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if len(query) > 512 || (language != "" && !subtitleLanguage.MatchString(language)) {
		return nil, ErrTrack
	}
	f, err := s.Open(id, "file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	item, err := s.item(id)
	if err != nil {
		return nil, err
	}
	title := item
	if item.ShowID != "" {
		title, err = s.item(item.ShowID)
		if err != nil {
			return nil, err
		}
	}
	stem := strings.TrimSuffix(filepath.Base(f.Name()), filepath.Ext(f.Name()))
	titleQuery := title.Original
	if titleQuery == "" {
		titleQuery = title.Title
	}
	if item.Kind == "episode" && item.Episode > 0 {
		titleQuery += fmt.Sprintf(" S%02dE%02d", item.Season, item.Episode)
	}
	if provider == "assrt" {
		if query != "" {
			return client.searchASSRT(ctx, query, false)
		}
		if utf8.RuneCountInString(stem) >= 3 {
			rows, err := client.searchASSRT(ctx, stem, true)
			if err != nil || len(rows) > 0 || titleQuery == stem {
				return rows, err
			}
		}
		return client.searchASSRT(ctx, titleQuery, false)
	}

	params := url.Values{"type": {item.Kind}}
	if language != "" {
		params.Set("languages", language)
	}
	if item.Kind == "episode" && item.Episode > 0 {
		params.Set("season_number", strconv.Itoa(item.Season))
		params.Set("episode_number", strconv.Itoa(item.Episode))
	}
	if query != "" {
		params.Set("query", query)
		return client.searchOpenSubtitles(ctx, params)
	}
	if hash := openSubtitlesHash(f); hash != "" {
		params.Set("moviehash", hash)
	}
	prefix := ""
	if item.Kind == "episode" && item.ShowID != "" {
		prefix = "parent_"
	}
	for _, key := range []string{"imdb", "tmdb"} {
		if n, err := strconv.Atoi(strings.TrimPrefix(title.ExternalIDs[key], "tt")); err == nil && n > 0 {
			params.Set(prefix+key+"_id", strconv.Itoa(n))
			break
		}
	}
	if params.Get(prefix+"imdb_id") == "" && params.Get(prefix+"tmdb_id") == "" {
		params.Set("query", stem)
	}
	rows, err := client.searchOpenSubtitles(ctx, params)
	if err != nil || len(rows) > 0 || params.Get("query") == titleQuery {
		return rows, err
	}
	params.Del(prefix + "imdb_id")
	params.Del(prefix + "tmdb_id")
	params.Set("query", titleQuery)
	return client.searchOpenSubtitles(ctx, params)
}

// OpenSubtitles identifies a release with its size and the first and last 64 KiB.
func openSubtitlesHash(file *os.File) string {
	const block = 64 << 10
	info, err := file.Stat()
	if err != nil || info.Size() < 2*block {
		return ""
	}
	hash := uint64(info.Size())
	var raw [block]byte
	for _, offset := range []int64{0, info.Size() - block} {
		if _, err := file.ReadAt(raw[:], offset); err != nil {
			return ""
		}
		for i := 0; i < len(raw); i += 8 {
			hash += binary.LittleEndian.Uint64(raw[i : i+8])
		}
	}
	return fmt.Sprintf("%016x", hash)
}

func (s *Service) DownloadSubtitle(ctx context.Context, account int, id, provider string, selection SubtitleDownload) (Track, error) {
	if selection.ID <= 0 || selection.File < -1 {
		return Track{}, ErrTrack
	}
	client, err := s.subtitleClient(provider)
	if err != nil {
		return Track{}, err
	}
	video, err := s.Open(id, "file")
	if err != nil {
		return Track{}, err
	}
	defer video.Close()
	item, err := s.item(id)
	if err != nil {
		return Track{}, err
	}
	source, err := s.source(item.SourceID)
	if err != nil {
		return Track{}, err
	}
	root, err := s.root(source)
	if err != nil {
		return Track{}, err
	}
	var bucket *db.Bucket
	if source.BucketID > 0 {
		bucket, err = s.buckets.GetBucketConfig(source.BucketID)
		if err != nil {
			return Track{}, err
		}
	}
	lang := strings.ToLower(strings.TrimSpace(selection.Language))
	if !subtitleLanguage.MatchString(lang) {
		lang = "und"
	}
	raw, ext, err := client.download(ctx, selection)
	if err != nil {
		return Track{}, err
	}
	raw, err = subtitleText(raw, ext, lang)
	if err != nil {
		return Track{}, err
	}
	current, err := s.Open(id, "file")
	if err != nil {
		return Track{}, err
	}
	currentInfo, currentErr := current.Stat()
	current.Close()
	originalInfo, err := video.Stat()
	if err != nil || currentErr != nil || current.Name() != video.Name() || !os.SameFile(originalInfo, currentInfo) {
		return Track{}, ErrOffline
	}
	name := filepath.Base(video.Name())
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	name = fmt.Sprintf("%s.%s.fily-%s-%d-%d%s", stem, lang, provider, selection.ID, selection.File, ext)
	rel, err := filepath.Rel(root, filepath.Join(filepath.Dir(video.Name()), name))
	if err != nil || !filepath.IsLocal(rel) {
		return Track{}, os.ErrPermission
	}
	if err := s.publishMediaFile(ctx, account, source, bucket, root, filepath.ToSlash(rel), raw, false); err != nil {
		return Track{}, err
	}
	if lang == "und" {
		lang = ""
	}
	return externalSubtitleTrack(name, ext, lang), nil
}

func subtitleText(data []byte, ext, lang string) ([]byte, error) {
	var decoder encoding.Encoding
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}), bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		decoder = unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM)
	case !utf8.Valid(data):
		switch lang {
		case "zh-tw", "zh-hant":
			decoder = traditionalchinese.Big5
		case "zh", "zh-cn", "zh-hans", "ze":
			decoder = simplifiedchinese.GB18030
		default:
			decoder = charmap.Windows1252
		}
	}
	if decoder != nil {
		var err error
		data, err = decoder.NewDecoder().Bytes(data)
		if err != nil {
			return nil, errSubtitleDownload
		}
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	text := bytes.TrimSpace(data)
	if len(text) == 0 || bytes.ContainsRune(text, 0) {
		return nil, errSubtitleDownload
	}
	valid := false
	switch ext {
	case ".srt":
		valid = bytes.Contains(text, []byte("-->")) && text[0] >= '0' && text[0] <= '9'
	case ".vtt":
		valid = bytes.HasPrefix(text, []byte("WEBVTT"))
	case ".ssa", ".ass":
		valid = bytes.HasPrefix(bytes.ToLower(text), []byte("[script info]")) ||
			(bytes.HasPrefix(text, []byte(";")) && bytes.Contains(bytes.ToLower(text), []byte("[script info]")))
	}
	if !valid {
		return nil, errSubtitleDownload
	}
	return data, nil
}

var ErrSubtitleExists = errors.New("该字幕已保存")

// Exclusively create a local sidecar on filesystems that may lack hard links.
func createLocalSubtitle(rootPath, target string, data []byte) error {
	rel, err := filepath.Rel(rootPath, target)
	if err != nil || !filepath.IsLocal(rel) {
		return os.ErrPermission
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if os.IsExist(err) {
		return ErrSubtitleExists
	}
	if err != nil {
		return err
	}
	info, _ := f.Stat()
	_, writeErr := f.Write(data)
	err = errors.Join(writeErr, f.Close())
	if err != nil && info != nil {
		if current, statErr := root.Lstat(rel); statErr == nil && os.SameFile(info, current) {
			_ = root.Remove(rel)
		}
	}
	return err
}
