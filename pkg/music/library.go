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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/itunes"
	"github.com/jerry-tao/fily/pkg/scraper/lrclib"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
	"github.com/jerry-tao/fily/pkg/scraper/wikimedia"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

type Service struct {
	database    db.Database
	store       *db.MusicStore
	cache       *mediaCache
	scans       *scanQueue
	probes      chan struct{}
	editMu      sync.Mutex
	bases       map[string]editBase
	indexMu     sync.Mutex
	scrapers    *scraper.Registry
	autoMu      sync.Mutex
	autoScrape  bool
	autoForced  bool
	autoRunning bool
	autoPace    time.Duration
	autoWake    chan struct{}
	autoDone    chan struct{}
}

func New(root string, database db.Database) *Service {
	reg := scraper.NewRegistry()
	RegisterScrapers(reg)
	return &Service{
		database: database, store: database.Music(),
		cache: newCache(filepath.Join(root, "cache", "music")),
		scans: newScanQueue(), probes: make(chan struct{}, 3),
		scrapers:   reg,
		autoScrape: true,
		autoPace:   350 * time.Millisecond,
		autoWake:   make(chan struct{}, 1),
		autoDone:   make(chan struct{}),
	}
}

// RegisterScrapers adds the built-in music sources to a registry.
func RegisterScrapers(reg *scraper.Registry) {
	mb := musicbrainz.New()
	_ = reg.Register(itunes.New())
	_ = reg.Register(mb)
	_ = reg.Register(wikimedia.New(func(ctx context.Context, name, mbid string) (string, error) {
		if _, err := reg.Get(musicbrainz.ProviderID); err != nil {
			return "", err
		}
		return mb.ResolveArtistWikidata(ctx, name, mbid)
	}))
	_ = reg.Register(lrclib.New())
}

// SetScrapers replaces the scraper registry (useful for custom configuration or tests).
func (s *Service) SetScrapers(reg *scraper.Registry) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	if reg == nil {
		reg = scraper.NewRegistry()
	}
	s.scrapers = reg
}

type Track struct {
	ID             string  `json:"id"`
	FileID         int     `json:"fileId"`
	Bucket         string  `json:"bucket"`
	Path           string  `json:"path"`
	Title          string  `json:"title"`
	GeneratedTitle bool    `json:"generatedTitle,omitempty"`
	Artist         string  `json:"artist"`
	Album          string  `json:"album"`
	AlbumArtist    string  `json:"albumArtist"`
	Year           string  `json:"year,omitempty"`
	Genre          string  `json:"genre,omitempty"`
	Group          string  `json:"group"`
	Disc           int     `json:"disc"`
	Number         int     `json:"number"`
	Start          float64 `json:"start"`
	End            float64 `json:"end"`
	Cover          bool    `json:"cover"`
	Offline        bool    `json:"offline,omitempty"`
}
type record struct {
	Meta          metadata
	Tracks        []Track
	SourceVersion string
	CoverPath     string
	LyricsPath    string
}
type Library struct {
	Sources             []db.MusicSource      `json:"sources"`
	Tracks              []Track               `json:"tracks"`
	ArtistAliases       []db.MusicArtistAlias `json:"artistAliases,omitempty"`
	ResolvedArtistNames map[string]string     `json:"resolvedArtistNames,omitempty"`
	Warnings            []string              `json:"warnings"`
	Scanning            bool                  `json:"scanning"`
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
	row, err := s.store.File(id)
	if err != nil {
		return sourceFile{}, err
	}
	b, err := s.database.GetBucketConfig(row.BucketID)
	if err != nil {
		return sourceFile{}, err
	}
	if err = fs.CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return sourceFile{}, err
	}
	return resolveFile(b, &row.File, row.Generation)
}
func resolveFile(b *db.Bucket, row *db.File, generation string) (sourceFile, error) {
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
	// Keep existing probes usable when only the derived track schema changed.
	version := digest(fmt.Sprintf("%s/%d/%s/%d/%d", b.MarkerID, row.ID, row.Path, info.Size(), info.ModTime().UnixNano()))
	if generation != "" {
		version = digest(version + generation)
	}
	return sourceFile{row, b, p, version, info}, nil
}

func indexedFileVersion(b *db.Bucket, row *db.File) string {
	return digest(fmt.Sprintf("%s/%d/%s/%d/%d", b.MarkerID, row.ID, row.Path, row.Size, row.ModTime.UnixNano()))
}

func (s *Service) inspect(ctx context.Context, f sourceFile) (metadata, error) {
	row, err := s.store.Record(f.row.ID)
	if err != nil {
		return metadata{}, err
	}
	var prev record
	if row.Version != "" && json.Unmarshal(row.Metadata, &prev) == nil && prev.SourceVersion == f.version {
		return prev.Meta, nil
	}
	return s.readAudio(ctx, f.path)
}
func (s *Service) readAudio(ctx context.Context, name string) (metadata, error) {
	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	case <-ctx.Done():
		return metadata{}, ctx.Err()
	}
	return probe(ctx, name)
}
func readTextBytes(p string) ([]byte, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil, errors.New("歌词或 CUE 文件无效")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if len(data) > 2<<20 {
		return nil, errors.New("文本文件过大")
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}
func readText(p string) (string, error) {
	data, err := readTextBytes(p)
	if err != nil {
		return "", err
	}
	return decodeText(data)
}
func decodeText(data []byte) (string, error) {
	var err error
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
func makeRecord(f sourceFile, m metadata, cue cueSheet, nfo musicNFO, cover, lyrics string) record {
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
	isMultiCue := len(cue.Tracks) > 0 && !cue.wholeFile()
	fileNFO := nfo.entry(f.row.Name, 0)
	var album, artist string
	if isMultiCue {
		effCueAlbum := nfoAlbumValue(fileNFO.Album, nfo.Title, cue.Album)
		effCueArtist := nfoAlbumValue(fileNFO.AlbumArtist, nfo.AlbumArtist, cue.Artist)
		album = first(effCueAlbum, tags["album"])
		artist = first(effCueArtist, tagValue(m, "albumArtist"))
	} else {
		album = nfoAlbumValue(fileNFO.Album, nfo.Title, tags["album"])
		artist = nfoAlbumValue(fileNFO.AlbumArtist, nfo.AlbumArtist, tagValue(m, "albumArtist"))
		if cue.wholeFile() {
			album = first(album, cue.Album)
			artist = first(artist, cue.Artist)
		}
	}
	effYear := nfoValue(nfo.Year, tagValue(m, "year"))
	effGenre := nfoValue(nfo.Genre, tagValue(m, "genre"))
	group := strings.Join([]string{
		strconv.Itoa(f.bucket.ID),
		dir,
		strings.ToLower(strings.TrimSpace(artist)),
		strings.ToLower(strings.TrimSpace(album)),
	}, " | ")
	effTitle := nfoValue(fileNFO.Title, tags["title"])
	effArtist := nfoValue(fileNFO.Artist, tags["artist"])
	effNumber := ordinal(nfoValue(fileNFO.TrackNumber, first(tags["track"], tags["tracknumber"])))
	t := Track{
		FileID: f.row.ID, Bucket: f.bucket.Name, Path: f.row.Path, ID: fmt.Sprint(f.row.ID),
		Title:  first(effTitle, strings.TrimSuffix(f.row.Name, path.Ext(f.row.Name))),
		Artist: effArtist, Album: album, AlbumArtist: artist, Year: effYear, Genre: effGenre, Group: group,
		Disc: disc, Number: effNumber, End: m.Duration, Cover: m.Picture >= 0 || cover != "" || nfo.Cover != nil,
	}
	rec := record{Meta: m, SourceVersion: f.version, CoverPath: cover, LyricsPath: lyrics}
	if cue.wholeFile() {
		c := cue.Tracks[0]
		t.Title = first(effTitle, c.Title, t.Title)
		t.Artist = first(effArtist, c.Artist, cue.Artist)
		if t.Number == 0 {
			t.Number = c.Number
		}
	}
	if !isMultiCue {
		rec.Tracks = []Track{t}
		return rec
	}
	effCueArtist := nfoAlbumValue(fileNFO.AlbumArtist, nfo.AlbumArtist, cue.Artist)
	for i, c := range cue.Tracks {
		nt := nfo.entry(f.row.Name, c.Number)
		ctTitle := nfoValue(nt.Title, c.Title)
		ctArtist := nfoValue(nt.Artist, c.Artist)
		ctNumber := ordinal(nfoValue(nt.TrackNumber, strconv.Itoa(c.Number)))
		if ctNumber <= 0 {
			ctNumber = c.Number
		}
		ct := t
		ct.ID = fmt.Sprintf("%d.%d", t.FileID, c.Number)
		ct.Number = ctNumber
		ct.Artist = first(ctArtist, effCueArtist, tags["artist"])
		ct.GeneratedTitle = strings.TrimSpace(ctTitle) == ""
		ct.Title = first(ctTitle, fmt.Sprintf("第 %d 首", c.Number))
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
		b, err := s.database.GetBucketConfig(src.BucketID)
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
	cue                         cueSheet
	cuePath, cueStamp           string
	nfo                         musicNFO
	nfoStamp                    string
	cover, coverVersion, lyrics string
}

type cueCandidate struct {
	cue   cueSheet
	path  string
	stamp string
}

func pickCue(target string, candidates []cueCandidate) cueCandidate {
	audioStem := strings.TrimSuffix(path.Base(target), path.Ext(target))
	for _, c := range candidates {
		cueStem := strings.TrimSuffix(path.Base(c.path), path.Ext(c.path))
		if strings.EqualFold(cueStem, audioStem) {
			return c
		}
	}
	return candidates[0]
}

var coverNames = []string{"cover.jpg", "cover.png", "cover.webp", "folder.jpg", "folder.png"}

func isCoverName(name string) bool {
	return slices.Contains(coverNames, strings.ToLower(name))
}

type diskCover struct {
	rel, path string
}

func diskCoverCandidates(bucketRoot, audioRelPath, audioDiskPath string) []diskCover {
	entries, err := os.ReadDir(filepath.Dir(audioDiskPath))
	if err != nil {
		return nil
	}
	byLower := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !slices.Contains(coverNames, lower) {
			continue
		}
		if prev, ok := byLower[lower]; !ok || (name == lower && prev != lower) {
			byLower[lower] = name
		}
	}
	dir := path.Dir(audioRelPath)
	var covers []diskCover
	for _, want := range coverNames {
		actual, ok := byLower[want]
		if !ok {
			continue
		}
		rel := path.Join(dir, actual)
		p, e := safePath(bucketRoot, rel)
		if e != nil {
			continue
		}
		covers = append(covers, diskCover{rel: rel, path: p})
	}
	return covers
}

func findDiskCover(bucketRoot, audioRelPath, audioDiskPath string) string {
	if covers := diskCoverCandidates(bucketRoot, audioRelPath, audioDiskPath); len(covers) > 0 {
		return covers[0].rel
	}
	return ""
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
			for _, issue := range reports[src.BucketID].warnings {
				out.Warnings = append(out.Warnings, issue.Bucket+issue.Path+"："+issue.Reason)
			}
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
	if aliases, aErr := s.store.ListArtistAliases(ctx); aErr == nil && len(aliases) > 0 {
		out.ArtistAliases = aliases
		aliasMap := buildAliasMap(aliases)
		resolved := make(map[string]string)
		for _, track := range out.Tracks {
			for _, raw := range append(splitAlbumArtists(track.AlbumArtist), track.Artist, track.AlbumArtist) {
				name := strings.TrimSpace(raw)
				if _, seen := resolved[name]; !seen {
					resolved[name] = resolveArtistWithAliases(name, aliasMap)
				}
			}
		}
		maps.DeleteFunc(resolved, func(name, canonical string) bool { return name == canonical })
		out.ResolvedArtistNames = resolved
	}
	return out, nil
}

// Bump this when derived tracks change, including generated CUE titles and NFO overrides.
func indexStamp(version, cue, nfo, cover, lyrics string) string {
	return digest(strings.Join([]string{"tracks-v4", version, cue, nfo, cover, lyrics}, "\x00"))
}

func AudioExtensions() []string {
	return slices.Sorted(maps.Keys(audioExtensions))
}

func (s *Service) scanBucket(ctx context.Context, id int, dirs []string, out *scanReport) error {
	b, err := s.database.GetBucketConfig(id)
	if err != nil {
		return err
	}
	out.name = b.Name
	warn := func(file, reason string) {
		out.warnings = append(out.warnings, b.IndexIssue(file, reason))
	}
	if err := fs.CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		out.offline = true
		warn("", "来源已离线："+err.Error())
		return nil
	}
	extensions := append(AudioExtensions(), ".cue", ".lrc", ".nfo")
	queryDirs := dirs
	if len(dirs) > 0 {
		seen := make(map[string]bool, len(dirs)*2)
		queryDirs = make([]string, 0, len(dirs)*2)
		for _, d := range dirs {
			for _, cand := range []string{d, path.Join(d, lyricsDirName)} {
				if !seen[cand] {
					seen[cand] = true
					queryDirs = append(queryDirs, cand)
				}
			}
		}
	}
	rows, err := s.store.Files(ctx, id, extensions, queryDirs)
	if err != nil {
		return err
	}
	byName := map[string]*db.MusicFile{}
	coversByDir := map[string]map[string]coverCandidate{}
	var candidates []*db.MusicFile
	for i := range rows {
		row := &rows[i]
		byName[row.Path] = row
		if IsAudio(row.Name) {
			candidates = append(candidates, row)
		} else if isCoverName(row.Name) {
			dir := path.Dir(row.Path)
			lower := strings.ToLower(row.Name)
			if coversByDir[dir] == nil {
				coversByDir[dir] = map[string]coverCandidate{}
			}
			if prev, ok := coversByDir[dir][lower]; !ok || (row.Name == lower && path.Base(prev.rel) != lower) {
				coversByDir[dir][lower] = coverCandidate{
					rel: row.Path, version: indexedFileVersion(b, &row.File),
				}
			}
		}
	}
	cueCandidates := map[string][]cueCandidate{}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.EqualFold(path.Ext(row.Name), ".cue") {
			continue
		}
		p, e := safePath(b.Location, row.Path)
		if e != nil {
			warn(row.Path, "无法访问 CUE 文件："+e.Error())
			continue
		}
		data, e := readText(p)
		if e != nil {
			warn(row.Path, "无法读取 CUE 文件："+e.Error())
			continue
		}
		sheets, e := parseCue(data)
		if e != nil {
			warn(row.Path, e.Error())
			continue
		}
		stamp := digest(data)
		for _, cue := range sheets {
			target := path.Join(path.Dir(row.Path), cue.File)
			if byName[target] == nil || !IsAudio(cue.File) {
				warn(row.Path, "找不到 CUE 引用的音频「"+cue.File+"」")
				continue
			}
			cueCandidates[target] = append(cueCandidates[target], cueCandidate{cue: cue, path: row.Path, stamp: stamp})
		}
	}
	sides := map[string]companions{}
	for _, target := range slices.Sorted(maps.Keys(cueCandidates)) {
		list := cueCandidates[target]
		winner := pickCue(target, list)
		sides[target] = companions{cue: winner.cue, cuePath: winner.path, cueStamp: winner.stamp}
		if len(list) > 1 {
			for _, c := range list {
				if c.path == winner.path {
					continue
				}
				warn(c.path, fmt.Sprintf("多份 CUE 引用同一音频「%s」，已优先使用「%s」，忽略此文件", path.Base(target), path.Base(winner.path)))
			}
		}
	}
	type dirNFO struct {
		nfo   musicNFO
		stamp string
		valid bool
	}
	nfoByDir := map[string]dirNFO{}
	warmedCovers := map[string]warmedCover{}
	out.checked = len(candidates)
	for _, candidate := range candidates {
		row := &candidate.File
		if err = ctx.Err(); err != nil {
			return err
		}
		f, e := resolveFile(b, row, candidate.Generation)
		if e != nil {
			warn(row.Path, "无法读取音频："+e.Error())
			continue
		}
		side := sides[row.Path]
		dir := path.Dir(row.Path)
		for _, name := range coverNames {
			if art, ok := coversByDir[dir][name]; ok {
				side.cover, side.coverVersion = art.rel, art.version
				break
			}
		}
		if l := byName[lyricsRelPath(row.Path)]; l != nil {
			side.lyrics = l.Path
		} else if l := byName[legacyLyricsRelPath(row.Path)]; l != nil {
			side.lyrics = l.Path
		}
		dn, loaded := nfoByDir[dir]
		if !loaded {
			dn = dirNFO{valid: true}
			if nf := byName[nfoRelPath(row.Path)]; nf != nil {
				if p, e := safePath(b.Location, nf.Path); e != nil {
					warn(nf.Path, "无法访问 NFO 文件："+e.Error())
					dn.valid = false
				} else if parsed, raw, e := readMusicNFO(p); e != nil {
					warn(nf.Path, "无法读取 NFO 文件："+e.Error())
					dn.valid = false
				} else {
					dn.nfo = parsed
					dn.stamp = digest(string(raw))
				}
			}
			nfoByDir[dir] = dn
		}
		side.nfo, side.nfoStamp = dn.nfo, dn.stamp
		stamp := indexStamp(f.version, side.cueStamp, side.nfoStamp, side.cover, side.lyrics)
		if !dn.valid {
			stamp = ""
		}
		folderCover := coverCandidate{rel: side.cover, version: side.coverVersion}
		if stamp != "" && candidate.Version == stamp {
			var previous record
			if stored, e := s.store.Record(row.ID); e == nil && json.Unmarshal(stored.Metadata, &previous) == nil {
				s.warmScanCover(ctx, f, previous.Meta.Picture, side.nfo, folderCover, warmedCovers)
			}
			continue
		}
		m, e := s.inspect(ctx, f)
		if e != nil {
			warn(row.Path, e.Error())
			continue
		}
		if len(side.cue.Tracks) > 0 && side.cue.Tracks[len(side.cue.Tracks)-1].Start >= m.Duration {
			last := side.cue.Tracks[len(side.cue.Tracks)-1]
			warn(side.cuePath, fmt.Sprintf("第 %d 轨起点 %.2f 秒已达到或超出「%s」的时长 %.2f 秒", last.Number, last.Start, row.Name, m.Duration))
			side.cue = cueSheet{}
			stamp = "" // Revalidate and surface the warning on later scans.
		}
		rec := makeRecord(f, m, side.cue, side.nfo, side.cover, side.lyrics)
		data, e := json.Marshal(rec)
		if e != nil {
			return e
		}
		s.indexMu.Lock()
		current, e := s.store.Record(row.ID)
		if e == nil && current.Generation == candidate.Generation && (current.Version == candidate.Version || current.Version == f.version) {
			e = s.store.Index(row, stamp, data)
		}
		s.indexMu.Unlock()
		if e != nil {
			return fmt.Errorf("保存 %s 的索引失败：%w", row.Path, e)
		}
		s.warmScanCover(ctx, f, m.Picture, side.nfo, folderCover, warmedCovers)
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
		var nfo musicNFO
		if p, e := safePath(f.bucket.Location, nfoRelPath(f.row.Path)); e == nil {
			if parsed, _, e := readMusicNFO(p); e == nil {
				nfo = parsed
			}
		}
		cover := findDiskCover(f.bucket.Location, f.row.Path, f.path)
		rec = makeRecord(f, m, cueSheet{}, nfo, cover, "")
		data, err := json.Marshal(rec)
		if err != nil {
			return Playback{}, err
		}
		s.indexMu.Lock()
		current, err := s.store.Record(f.row.ID)
		if err == nil && current.Generation == stored.Generation && current.Version == stored.Version {
			err = s.store.IndexProbe(f.row, f.version, data)
		}
		s.indexMu.Unlock()
		if err != nil {
			return Playback{}, err
		}
	}
	m := rec.Meta
	var t Track
	if len(rec.Tracks) > 0 {
		t = rec.Tracks[0]
	} else {
		t = makeRecord(f, m, cueSheet{}, musicNFO{}, rec.CoverPath, rec.LyricsPath).Tracks[0]
	}
	if trackID != "" {
		matched := trackID == t.ID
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
	t.Path = f.row.Path
	t.Bucket = f.bucket.Name
	cueTitle := ""
	if t.ID != fmt.Sprint(id) {
		cueTitle = t.Title
	}
	lyrics, trackLyrics := localLyrics(f, m.Tags, cueTitle, rec.LyricsPath)
	opts := m.options()
	for i := range opts {
		if opts[i].Mode != "original" {
			opts[i].Cached = s.cache.has(f, opts[i].Mode, t.Start, t.End, m.Duration)
		}
	}
	return Playback{m.Audio, opts, lyrics, t, f.version, trackLyrics}, nil
}

// source media is resolved again for every Range request, including cache hits.
func (s *Service) FileID(bucket, p string) (int, error) {
	b, err := db.GetBucketConfigByNameLookup(s.database, bucket)
	if err != nil {
		return 0, err
	}
	f, err := s.database.GetFile(b.ID, p)
	if err != nil {
		return 0, err
	}
	return f.ID, nil
}
