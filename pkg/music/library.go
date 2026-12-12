package music

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

type Service struct {
	database db.Database
	store    *db.MusicStore
	cache    *mediaCache
	scans    *scanQueue
	probes   chan struct{}
}

func New(root string, database db.Database) *Service {
	return &Service{
		database: database, store: database.Music(),
		cache: newCache(filepath.Join(root, "cache", "music")),
		scans: newScanQueue(), probes: make(chan struct{}, 3),
	}
}

type Track struct {
	ID          string  `json:"id"`
	FileID      int     `json:"fileId"`
	Bucket      string  `json:"bucket"`
	Path        string  `json:"path"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist"`
	Album       string  `json:"album"`
	AlbumArtist string  `json:"albumArtist"`
	Group       string  `json:"group"`
	Disc        int     `json:"disc"`
	Number      int     `json:"number"`
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Cover       bool    `json:"cover"`
	Offline     bool    `json:"offline,omitempty"`
}
type record struct {
	Meta          metadata
	Tracks        []Track
	SourceVersion string
	CoverPath     string
	LyricsPath    string
}
type Library struct {
	Sources  []db.MusicSource `json:"sources"`
	Tracks   []Track          `json:"tracks"`
	Warnings []string         `json:"warnings"`
	Scanning bool             `json:"scanning"`
}
type sourceFile struct {
	row           *db.File
	bucket        *db.Bucket
	path, version string
	info          os.FileInfo
}

func digest(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:]) }
func safePath(root, rel string) (string, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	local, err := filepath.Localize(strings.TrimPrefix(rel, "/"))
	if err != nil || !filepath.IsLocal(local) {
		return "", errors.New("无效的来源路径")
	}
	p := filepath.Join(resolved, local)
	actual, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	if actual != p {
		return "", errors.New("不支持符号链接来源")
	}
	return actual, nil
}
func (s *Service) file(id int) (sourceFile, error) {
	row, err := s.database.GetFileByID(id)
	if err != nil {
		return sourceFile{}, err
	}
	b, err := s.database.GetBucket(row.BucketID)
	if err != nil {
		return sourceFile{}, err
	}
	if err = fs.CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return sourceFile{}, err
	}
	return resolveFile(b, row)
}
func resolveFile(b *db.Bucket, row *db.File) (sourceFile, error) {
	if row.IsDir || !IsAudio(row.Name) {
		return sourceFile{}, errors.New("文件不是支持的音频")
	}
	p, err := safePath(b.Location, row.Path)
	if err != nil {
		return sourceFile{}, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return sourceFile{}, err
	}
	if !info.Mode().IsRegular() {
		return sourceFile{}, errors.New("音频来源无效")
	}
	version := digest(fmt.Sprintf("%s/%d/%s/%d/%d", b.MarkerID, row.ID, row.Path, info.Size(), info.ModTime().UnixNano()))
	return sourceFile{row, b, p, version, info}, nil
}
func (s *Service) inspect(ctx context.Context, f sourceFile) (metadata, error) {
	row, err := s.store.Record(f.row.ID)
	if err != nil {
		return metadata{}, err
	}
	var prev record
	if json.Unmarshal(row.Metadata, &prev) == nil && prev.SourceVersion == f.version {
		return prev.Meta, nil
	}
	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	case <-ctx.Done():
		return metadata{}, ctx.Err()
	}
	return probe(ctx, f.path)
}
func readText(p string) (string, error) {
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return "", errors.New("歌词或 CUE 文件无效")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if len(data) > 2<<20 {
		return "", errors.New("文本文件过大")
	}
	if err != nil {
		return "", err
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		data, err = unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
	} else if !utf8.Valid(data) {
		data, err = simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	}
	return strings.TrimPrefix(string(data), "\uFEFF"), err
}
func first(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
func ordinal(v string) int { n, _ := strconv.Atoi(strings.Split(v, "/")[0]); return n }
func makeRecord(f sourceFile, m metadata, cue cueSheet, cover, lyrics string) record {
	tags := m.Tags
	dir := path.Dir(f.row.Path)
	parent := strings.ToLower(path.Base(dir))
	disc := ordinal(first(tags["disc"], tags["discnumber"]))
	for _, prefix := range []string{"disc", "disk", "cd"} {
		if raw, ok := strings.CutPrefix(parent, prefix); ok {
			if number, err := strconv.Atoi(strings.TrimLeft(raw, " -_.")); err == nil && number > 0 {
				dir = path.Dir(dir)
				if disc == 0 {
					disc = number
				}
			}
			break
		}
	}
	album := first(cue.Album, tags["album"])
	artist := first(cue.Artist, tags["album_artist"], tags["albumartist"])
	group := first(tags["musicbrainz_albumid"], strings.Join([]string{f.bucket.Name, dir, artist, album, tags["edition"], tags["date"]}, " | "))
	t := Track{
		FileID: f.row.ID, Bucket: f.bucket.Name, Path: f.row.Path, ID: fmt.Sprint(f.row.ID),
		Title:  first(tags["title"], strings.TrimSuffix(f.row.Name, path.Ext(f.row.Name))),
		Artist: tags["artist"], Album: album, AlbumArtist: artist, Group: group,
		Disc: disc, Number: ordinal(first(tags["track"], tags["tracknumber"])), End: m.Duration, Cover: m.Picture >= 0 || cover != "",
	}
	rec := record{Meta: m, SourceVersion: f.version, CoverPath: cover, LyricsPath: lyrics, Tracks: []Track{t}}
	if len(cue.Tracks) == 0 {
		return rec
	}
	rec.Tracks = nil
	for i, c := range cue.Tracks {
		ct := t
		ct.ID = fmt.Sprintf("%d.%d", t.FileID, c.Number)
		ct.Number = c.Number
		ct.Artist = first(c.Artist, cue.Artist, t.Artist)
		ct.Title = first(c.Title, fmt.Sprintf("第 %d 首", c.Number))
		ct.Start = c.Start
		if i+1 < len(cue.Tracks) {
			ct.End = cue.Tracks[i+1].Start
		}
		rec.Tracks = append(rec.Tracks, ct)
	}
	return rec
}
func (s *Service) Source(src db.MusicSource, on bool) error {
	if src.Path == "" {
		src.Path = "/"
	}
	if path.Clean(src.Path) != src.Path || !strings.HasPrefix(src.Path, "/") {
		return errors.New("请选择桶内目录")
	}
	if on && src.Path != "/" {
		b, err := s.database.GetBucket(src.BucketID)
		if err != nil {
			return err
		}
		if err = fs.CheckBucketMarker(b.Location, b.MarkerID); err != nil {
			return err
		}
		p, err := safePath(b.Location, src.Path)
		if err != nil {
			return err
		}
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			return errors.New("音乐来源必须是目录")
		}
	}
	if err := s.store.Source(src, on); err != nil {
		return err
	}
	return s.syncSources(src.BucketID)
}

func (s *Service) SetSource(id int, enabled bool) error {
	if err := s.store.SetBucketSource(id, enabled); err != nil {
		return err
	}
	return s.syncSources(id)
}

type companions struct {
	cue           cueSheet
	cueStamp      string
	cover, lyrics string
}

func (s *Service) Library(ctx context.Context) (Library, error) {
	sources, err := s.store.Sources()
	out := Library{Sources: sources, Tracks: []Track{}, Warnings: []string{}}
	if err != nil || len(sources) == 0 {
		return out, err
	}
	// Snapshot the activity before reading the index. A scan that finishes
	// during the query should still cause the client to fetch the final rows.
	reports, active := s.scans.snapshot()
	out.Scanning = active
	for i, src := range sources {
		if i == 0 || sources[i-1].BucketID != src.BucketID {
			out.Warnings = append(out.Warnings, reports[src.BucketID].warnings...)
		}
	}
	rows, err := s.store.Indexed(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		var tracks []Track
		if err := json.Unmarshal(row.Tracks, &tracks); err != nil {
			return out, err
		}
		for _, t := range tracks {
			t.Bucket = row.Bucket
			t.Offline = reports[row.BucketID].offline
			out.Tracks = append(out.Tracks, t)
		}
	}
	sort.SliceStable(out.Tracks, func(i, j int) bool {
		a, b := out.Tracks[i], out.Tracks[j]
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		if a.Disc != b.Disc {
			return a.Disc < b.Disc
		}
		if a.Number != b.Number {
			return a.Number < b.Number
		}
		return a.Path < b.Path
	})
	return out, nil
}

func (s *Service) scanBucket(ctx context.Context, id int, dirs []string, out *scanReport) error {
	b, err := s.database.GetBucket(id)
	if err != nil {
		return err
	}
	out.name = b.Name
	if fs.CheckBucketMarker(b.Location, b.MarkerID) != nil {
		out.offline = true
		out.warnings = append(out.warnings, b.Name+" 已离线")
		return nil
	}
	extensions := append(slices.Sorted(maps.Keys(audioExtensions)), ".cue", ".lrc")
	rows, err := s.store.Files(ctx, id, extensions, dirs)
	if err != nil {
		return err
	}
	byName := map[string]*db.MusicFile{}
	var candidates []*db.MusicFile
	for i := range rows {
		row := &rows[i]
		byName[row.Path] = row
		if IsAudio(row.Name) {
			candidates = append(candidates, row)
		}
	}
	sides := map[string]companions{}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.EqualFold(path.Ext(row.Name), ".cue") {
			continue
		}
		p, e := safePath(b.Location, row.Path)
		if e != nil {
			continue
		}
		data, e := readText(p)
		if e != nil {
			out.warnings = append(out.warnings, row.Path+" 无法读取")
			continue
		}
		cue, e := parseCue(data)
		if e != nil {
			out.warnings = append(out.warnings, row.Path+"："+e.Error())
			continue
		}
		target := path.Join(path.Dir(row.Path), cue.File)
		if byName[target] == nil {
			out.warnings = append(out.warnings, row.Path+" 引用的音频缺失")
			continue
		}
		sides[target] = companions{cue: cue, cueStamp: digest(data)}
	}
	out.checked = len(candidates)
	for _, candidate := range candidates {
		row := &candidate.File
		if err = ctx.Err(); err != nil {
			return err
		}
		f, e := resolveFile(b, row)
		if e != nil {
			out.warnings = append(out.warnings, row.Path+" 无法读取")
			continue
		}
		side := sides[row.Path]
		dir := path.Dir(row.Path)
		for _, name := range []string{"cover.jpg", "folder.jpg"} {
			if art := byName[path.Join(dir, name)]; art != nil {
				side.cover = art.Path
				break
			}
		}
		if l := byName[strings.TrimSuffix(row.Path, path.Ext(row.Path))+".lrc"]; l != nil {
			side.lyrics = l.Path
		}
		stamp := digest(f.version + side.cueStamp + side.cover + side.lyrics)
		if candidate.Version == stamp {
			continue
		}
		m, e := s.inspect(ctx, f)
		if e != nil {
			out.warnings = append(out.warnings, row.Path+"："+e.Error())
			continue
		}
		if len(side.cue.Tracks) > 0 && side.cue.Tracks[len(side.cue.Tracks)-1].Start >= m.Duration {
			out.warnings = append(out.warnings, row.Path+" 的 CUE 超出音频时长")
			side.cue = cueSheet{}
			stamp = "" // Revalidate and surface the warning on later scans.
		}
		rec := makeRecord(f, m, side.cue, side.cover, side.lyrics)
		data, e := json.Marshal(rec)
		if e != nil {
			return e
		}
		if e = s.store.Index(row, stamp, data); e != nil {
			return e
		}
	}
	return nil
}

type Playback struct {
	Audio       Audio    `json:"audio"`
	Options     []Option `json:"options"`
	Lyrics      string   `json:"lyrics"`
	Track       Track    `json:"track"`
	Version     string   `json:"version"`
	TrackLyrics bool     `json:"trackLyrics"`
}

func (s *Service) Playback(ctx context.Context, id int, trackID string) (Playback, error) {
	f, err := s.file(id)
	if err != nil {
		return Playback{}, err
	}

	stored, err := s.store.Record(id)
	if err != nil {
		return Playback{}, err
	}
	var rec record
	if json.Unmarshal(stored.Metadata, &rec) != nil || rec.SourceVersion != f.version {
		m, err := s.inspect(ctx, f)
		if err != nil {
			return Playback{}, err
		}
		cover := ""
		for _, name := range []string{"cover.jpg", "folder.jpg"} {
			c := path.Join(path.Dir(f.row.Path), name)
			if _, err := safePath(f.bucket.Location, c); err == nil {
				cover = c
				break
			}
		}
		rec = makeRecord(f, m, cueSheet{}, cover, "")
		data, err := json.Marshal(rec)
		if err != nil {
			return Playback{}, err
		}
		if err = s.store.IndexProbe(f.row, f.version, data); err != nil {
			return Playback{}, err
		}
	}
	m := rec.Meta
	t := makeRecord(f, m, cueSheet{}, rec.CoverPath, rec.LyricsPath).Tracks[0]
	if trackID != "" && trackID != t.ID {
		matched := false
		for _, ct := range rec.Tracks {
			if ct.ID == trackID {
				t = ct
				matched = true
				break
			}
		}
		if !matched {
			return Playback{}, errors.New("曲目已更改，请刷新音乐库")
		}
	}
	lyrics := first(m.Tags["syncedlyrics"], m.Tags["lyrics"], m.Tags["unsyncedlyrics"])
	for k, v := range m.Tags {
		if lyrics == "" && strings.HasPrefix(k, "lyrics-") {
			lyrics = v
		}
	}
	t.Path = f.row.Path
	t.Bucket = f.bucket.Name
	side := first(rec.LyricsPath, strings.TrimSuffix(f.row.Path, path.Ext(f.row.Path))+".lrc")
	trackLyrics := false
	if t.ID != fmt.Sprint(id) && path.Base(t.Title) == t.Title && !strings.ContainsAny(t.Title, "/\\") {
		if p, e := safePath(f.bucket.Location, path.Join(path.Dir(f.row.Path), t.Title+".lrc")); e == nil {
			if data, e := readText(p); e == nil {
				lyrics = data
				trackLyrics = true
			}
		}
	}
	if !trackLyrics {
		if p, e := safePath(f.bucket.Location, side); e == nil {
			if data, e := readText(p); e == nil {
				lyrics = data
			}
		}
	}
	return Playback{m.Audio, m.options(), lyrics, t, f.version, trackLyrics}, nil
}

// source media is resolved again for every Range request, including cache hits.
func (s *Service) FileID(bucket, p string) (int, error) {
	b, err := s.database.GetBucketByName(bucket)
	if err != nil {
		return 0, err
	}
	f, err := s.database.GetFile(b.ID, p)
	if err != nil {
		return 0, err
	}
	return f.ID, nil
}
