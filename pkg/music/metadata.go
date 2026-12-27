package music

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

type EditPreview struct {
	TrackID  string            `json:"trackId"`
	Path     string            `json:"path"`
	Base     string            `json:"base,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
	Fallback map[string]string `json:"fallback,omitempty"`
	Affected int               `json:"affected,omitempty"`
	Cue      bool              `json:"cue,omitempty"`
	Error    string            `json:"error,omitempty"`
}
type EditItem struct {
	TrackID     string     `json:"trackId"`
	Base        string     `json:"base"`
	Changes     tagChanges `json:"changes"`
	WriteSource bool       `json:"writeSource,omitempty"`
}
type EditResult struct {
	TrackID   string       `json:"trackId"`
	Tracks    []Track      `json:"tracks,omitempty"`
	Error     string       `json:"error,omitempty"`
	Conflicts []string     `json:"conflicts,omitempty"`
	Current   *EditPreview `json:"current,omitempty"`
}
type editBase struct {
	account  int
	expires  time.Time
	album    bool
	identity string
	preview  EditPreview
}
type editTarget struct {
	audio       sourceFile
	meta        metadata
	nfoRel      string
	nfoPath     string
	nfoExists   bool
	nfoInfo     os.FileInfo
	nfoChecksum []byte
	nfoRaw      []byte
	nfo         musicNFO
	nfoRow      *db.File
	sheet       cueSheet
	cueRel      string
	cuePath     string
	cueRaw      []byte
	cueStamp    string
	cueCount    int
	number      int
	baseValues  map[string]string
	preview     EditPreview
	identity    string
	// Populated only when WriteSource is requested and succeeds.
	sourceRow      *db.File
	sourcePath     string
	sourceInfo     os.FileInfo
	sourceChecksum []byte
	sourceModified bool
}

var errMultiCueEdit = errors.New("暂不支持写入多文件 CUE 中的分轨")

func parseEditableCue(text string) (cueSheet, error) {
	sheets, err := parseCue(text)
	if err != nil {
		return cueSheet{}, err
	}
	if len(sheets) != 1 {
		return cueSheet{}, errMultiCueEdit
	}
	return sheets[0], nil
}

func trackFileID(track string) (int, error) {
	id, _, _ := strings.Cut(track, ".")
	n, e := strconv.Atoi(id)
	if e != nil || n <= 0 {
		return 0, errors.New("无效的曲目编号")
	}
	return n, nil
}

// Keep the original field values on the server. Only an opaque handle crosses
// the wire, so a client cannot swap the preview for another account or path.
func (s *Service) remember(account int, album bool, t *editTarget) EditPreview {
	var key [20]byte
	rand.Read(key[:])
	p := t.preview
	p.Base = hex.EncodeToString(key[:])
	if s.bases == nil {
		s.bases = make(map[string]editBase)
	}
	if len(s.bases) >= 4096 {
		for k, b := range s.bases {
			if time.Now().After(b.expires) {
				delete(s.bases, k)
			}
		}
		if len(s.bases) >= 4096 {
			for k := range s.bases {
				delete(s.bases, k)
				break
			}
		}
	}
	s.bases[p.Base] = editBase{account, time.Now().Add(time.Hour), album, t.identity, p}
	return p
}

func (s *Service) PreviewMetadata(ctx context.Context, account int, ids []string, album bool) []EditPreview {
	var result []EditPreview
	seen := map[string]bool{}
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		t, err := s.editTarget(ctx, id, album)
		if err != nil {
			result = append(result, EditPreview{TrackID: id, Error: editError(err)})
			continue
		}
		s.editMu.Lock()
		result = append(result, s.remember(account, album, t))
		s.editMu.Unlock()
	}
	return result
}

func editError(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "文件只读或没有写入权限"
	case errors.Is(err, os.ErrNotExist):
		return "文件已移动或删除，请重新扫描"
	case errors.Is(err, fs.ErrFileChanging):
		return "文件正在变化，请重新读取后再保存"
	}
	var fileErr *os.PathError
	if errors.As(err, &fileErr) {
		return "无法访问或替换文件：" + fileErr.Err.Error()
	}
	return err.Error()
}

func (s *Service) editTarget(ctx context.Context, track string, album bool) (*editTarget, error) {
	id, err := trackFileID(track)
	if err != nil {
		return nil, err
	}
	ok, err := s.store.InLibrary(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("曲目不在已启用的音乐库中，请重新扫描")
	}
	a, err := s.file(id)
	if err != nil {
		return nil, err
	}
	dirDisk := filepath.Dir(a.path)
	nfoRel := nfoRelPath(a.row.Path)
	nfoPath := filepath.Join(dirDisk, path.Base(nfoRel))
	t := &editTarget{
		audio:      a,
		nfoRel:     nfoRel,
		nfoPath:    nfoPath,
		baseValues: map[string]string{},
		preview:    EditPreview{TrackID: track, Path: a.bucket.Name + nfoRel, Values: map[string]string{}, Fallback: map[string]string{}, Affected: 1},
	}
	if err = t.findSheet(); err != nil {
		return nil, err
	}
	info, err := os.Lstat(nfoPath)
	if errors.Is(err, os.ErrNotExist) {
		dirInfo, statErr := os.Stat(dirDisk)
		if statErr != nil {
			return nil, statErr
		}
		if dirInfo.Mode().Perm()&0222 == 0 {
			return nil, os.ErrPermission
		}
	} else if err != nil {
		return nil, err
	} else {
		if !info.Mode().IsRegular() || info.Size() > maxNFOSize {
			return nil, errors.New("NFO 文件无效")
		}
		if info.Mode().Perm()&0222 == 0 {
			return nil, os.ErrPermission
		}
		resolved, e := safePath(a.bucket.Location, nfoRel)
		if e != nil || resolved != nfoPath {
			return nil, errors.New("不支持符号链接来源")
		}
		f, e := fs.OpenFileVersion(nfoPath, info)
		if e != nil {
			return nil, e
		}
		single := fs.SingleLink(f)
		f.Close()
		if !single {
			return nil, errors.New("无法安全替换有多个硬链接的文件")
		}
		t.nfoChecksum, e = fs.HashFileVersion(nfoPath, info)
		if e != nil {
			return nil, e
		}
		t.nfo, t.nfoRaw, e = readMusicNFO(nfoPath)
		if e != nil {
			return nil, e
		}
		sum, _ := fs.XXHash(bytes.NewReader(t.nfoRaw))
		if !bytes.Equal(sum, t.nfoChecksum) {
			return nil, fs.ErrFileChanging
		}
		t.nfoExists = true
		t.nfoInfo = info
		t.nfoRow, _ = s.database.GetFile(a.bucket.ID, nfoRel)
	}
	t.meta, err = s.readAudio(ctx, a.path)
	if err != nil {
		return nil, err
	}
	if err = fs.CheckFileVersion(a.path, a.info); err != nil {
		return nil, err
	}
	if t.nfoExists {
		if err = fs.CheckFileVersion(t.nfoPath, t.nfoInfo); err != nil {
			return nil, err
		}
	}
	return t, t.describe(track, album)
}

func (t *editTarget) findSheet() error {
	a := t.audio
	entries, err := os.ReadDir(filepath.Dir(a.path))
	if err != nil {
		return err
	}
	type matchedCue struct {
		cueCandidate
		diskPath string
		raw      []byte
	}
	var candidates []matchedCue
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(path.Ext(entry.Name()), ".cue") {
			continue
		}
		rel := path.Join(path.Dir(a.row.Path), entry.Name())
		name, e := safePath(a.bucket.Location, rel)
		if e != nil {
			continue
		}
		if fs.IsHidden(name) {
			continue
		}
		raw, e := readTextBytes(name)
		if e != nil {
			continue
		}
		text, e := decodeText(raw)
		if e != nil {
			continue
		}
		sheets, e := parseCue(text)
		if e != nil {
			continue
		}
		i := slices.IndexFunc(sheets, func(sheet cueSheet) bool { return sheet.File == a.row.Name })
		if i < 0 {
			continue
		}
		candidates = append(candidates, matchedCue{
			cueCandidate: cueCandidate{cue: sheets[i], path: rel, stamp: digest(text)},
			diskPath:     name,
			raw:          raw,
		})
	}
	if len(candidates) == 0 {
		return nil
	}
	t.cueCount = len(candidates)
	slices.SortFunc(candidates, func(a, b matchedCue) int { return strings.Compare(a.path, b.path) })
	cueList := make([]cueCandidate, len(candidates))
	for i, c := range candidates {
		cueList[i] = c.cueCandidate
	}
	winner := pickCue(a.row.Path, cueList)
	for _, c := range candidates {
		if c.path == winner.path {
			t.sheet, t.cueRel, t.cuePath, t.cueRaw, t.cueStamp = c.cue, c.path, c.diskPath, c.raw, c.stamp
			t.preview.Cue = len(c.cue.Tracks) > 0 && !c.cue.wholeFile()
			break
		}
	}
	return nil
}

var allEditFields = []string{"title", "artist", "album", "albumArtist", "year", "genre", "trackNumber"}

func tagValue(m metadata, key string) string {
	switch key {
	case "albumArtist":
		return first(m.Tags["album_artist"], m.Tags["albumartist"], m.Tags["album artist"])
	case "year":
		raw := first(m.Tags["year"], m.Tags["date"])
		if len(raw) >= 4 {
			return raw[:4]
		}
		return raw
	case "genre":
		return m.Tags["genre"]
	case "trackNumber":
		if n := ordinal(first(m.Tags["track"], m.Tags["tracknumber"])); n > 0 {
			return strconv.Itoa(n)
		}
		return ""
	}
	return m.Tags[tagKeys[key]]
}

func (t *editTarget) describe(track string, album bool) error {
	a, p := t.audio, &t.preview
	v := p.Values
	fileNFO := t.nfo.entry(a.row.Name, 0)
	identity := fmt.Sprintf("%s/%d/%s", a.bucket.MarkerID, a.row.ID, a.row.Path)
	if !p.Cue {
		if track != strconv.Itoa(a.row.ID) {
			return errors.New("分轨已变化，请重新扫描")
		}
		for _, k := range allEditFields {
			base := tagValue(t.meta, k)
			t.baseValues[k] = base
			switch k {
			case "title":
				v[k] = nfoValue(fileNFO.Title, base)
			case "artist":
				v[k] = nfoValue(fileNFO.Artist, base)
			case "album":
				v[k] = nfoAlbumValue(fileNFO.Album, t.nfo.Title, base)
			case "albumArtist":
				v[k] = nfoAlbumValue(fileNFO.AlbumArtist, t.nfo.AlbumArtist, base)
			case "trackNumber":
				v[k] = nfoValue(fileNFO.TrackNumber, base)
			case "year":
				if album {
					v[k] = nfoValue(t.nfo.Year, base)
				}
			case "genre":
				if album {
					v[k] = nfoValue(t.nfo.Genre, base)
				}
			}
		}
		p.Fallback["title"] = strings.TrimSuffix(a.row.Name, path.Ext(a.row.Name))
		if t.sheet.wholeFile() {
			c := t.sheet.Tracks[0]
			p.Fallback["title"] = first(c.Title, p.Fallback["title"])
			p.Fallback["artist"] = first(c.Artist, t.sheet.Artist)
			p.Fallback["album"], p.Fallback["albumArtist"] = t.sheet.Album, t.sheet.Artist
		}
	} else {
		matched := false
		effCueArtist := nfoAlbumValue(fileNFO.AlbumArtist, t.nfo.AlbumArtist, t.sheet.Artist)
		for _, c := range t.sheet.Tracks {
			if c.Start >= t.meta.Duration {
				return errors.New("CUE 分轨时间无效")
			}
			identity += fmt.Sprintf("/%d@%f", c.Number, c.Start)
			if track == fmt.Sprintf("%d.%d", a.row.ID, c.Number) {
				matched = true
				t.number = c.Number
				nt := t.nfo.entry(a.row.Name, c.Number)
				t.baseValues["title"], t.baseValues["artist"] = c.Title, c.Artist
				t.baseValues["trackNumber"] = strconv.Itoa(c.Number)
				v["title"] = nfoValue(nt.Title, c.Title)
				v["artist"] = nfoValue(nt.Artist, c.Artist)
				v["trackNumber"] = nfoValue(nt.TrackNumber, strconv.Itoa(c.Number))
				p.Fallback["artist"] = first(effCueArtist, t.meta.Tags["artist"])
				p.Fallback["title"] = fmt.Sprintf("第 %d 首", c.Number)
			}
		}
		if !matched {
			return errors.New("该曲目与当前 CUE 不符，请重新扫描")
		}
		if album {
			p.Affected = len(t.sheet.Tracks)
			t.baseValues["album"], t.baseValues["albumArtist"] = t.sheet.Album, t.sheet.Artist
			t.baseValues["year"], t.baseValues["genre"] = tagValue(t.meta, "year"), tagValue(t.meta, "genre")
			v["album"] = nfoAlbumValue(fileNFO.Album, t.nfo.Title, t.sheet.Album)
			v["albumArtist"] = nfoAlbumValue(fileNFO.AlbumArtist, t.nfo.AlbumArtist, t.sheet.Artist)
			v["year"] = nfoValue(t.nfo.Year, t.baseValues["year"])
			v["genre"] = nfoValue(t.nfo.Genre, t.baseValues["genre"])
			p.Fallback["album"], p.Fallback["albumArtist"] = tagValue(t.meta, "album"), tagValue(t.meta, "albumArtist")
		}
	}
	t.identity = digest(identity)
	return nil
}

func (s *Service) ApplyMetadata(ctx context.Context, account int, items []EditItem) []EditResult {
	var results []EditResult
	count := map[string]int{}
	for _, item := range items {
		count[item.TrackID]++
	}
	for _, item := range items {
		r := EditResult{TrackID: item.TrackID}
		if count[item.TrackID] > 1 {
			r.Error = "同一曲目只能提交一次"
		} else {
			s.editMu.Lock()
			err := s.applyOne(ctx, account, item, &r)
			s.editMu.Unlock()
			if err != nil {
				r.Error = editError(err)
			} else if account > 0 {
				_ = s.saveMusicScrapeState(ctx, item.TrackID, ScrapeStatusLocked, "", nil, "", 0, "")
			}
		}
		results = append(results, r)
		if ctx.Err() != nil {
			break
		}
	}
	return results
}

func (s *Service) applyOne(ctx context.Context, account int, item EditItem, r *EditResult) error {
	base, ok := s.bases[item.Base]
	if !ok || base.account != account || base.preview.TrackID != item.TrackID || time.Now().After(base.expires) {
		return errors.New("编辑预览已失效，请重新读取")
	}
	if len(item.Changes) == 0 {
		return errors.New("没有要修改的字段")
	}
	for k, v := range item.Changes {
		if _, ok := base.preview.Values[k]; !ok {
			return errors.New("当前范围不允许修改此字段")
		}
		if v != nil && (!utf8.ValidString(*v) || strings.TrimSpace(*v) == "" || strings.IndexFunc(*v, unicode.IsControl) >= 0 || len(*v) > 4096) {
			return errors.New("标签内容无效，请检查空白、长度或控制字符")
		}
	}
	t, err := s.editTarget(ctx, item.TrackID, base.album)
	if err != nil {
		return err
	}
	if base.identity != t.identity {
		return errors.New("音频或分轨结构已变化，请重新打开编辑器")
	}
	changes := tagChanges{}
	sourceChanges := tagChanges{}
	for _, k := range allEditFields {
		v, ok := item.Changes[k]
		if !ok {
			continue
		}
		want := ""
		if v != nil {
			want = *v
		}
		current, original := t.preview.Values[k], base.preview.Values[k]
		if item.WriteSource && slices.Contains(tagFields, k) && t.baseValues[k] != want {
			sourceChanges[k] = v
		}
		if original == want || current == want {
			continue
		}
		if current != original || (current == "" && base.preview.Fallback[k] != t.preview.Fallback[k]) {
			r.Conflicts = append(r.Conflicts, k)
		}
		changes[k] = v
	}
	if len(r.Conflicts) > 0 {
		p := s.remember(account, base.album, t)
		r.Current = &p
		// The user may simply keep the external values and close the editor.
		if _, e := s.refreshEdit(t); e != nil {
			s.BucketChanged(t.audio.bucket.ID, []string{t.audio.row.Path}, fs.PathChanges{})
		}
		return errors.New("磁盘上的同一字段已更改")
	}
	if item.WriteSource && len(sourceChanges) > 0 {
		if err = t.writeSource(ctx, s, account, sourceChanges); err != nil {
			return err
		}
		// Re-resolve audio/CUE metadata after source modification so NFO publishing checks pass.
		if !t.preview.Cue {
			if updated, e := s.file(t.audio.row.ID); e == nil {
				t.audio = updated
			}
		}
	}
	if len(changes) > 0 {
		existed := t.nfoExists
		previous := t.nfoInfo
		err = t.writeNFO(ctx, s, base.album, changes)
		if audit.Enabled() {
			action := "modify"
			if !existed {
				action = "create"
			}
			event := audit.Event{
				Actor:    audit.Actor{Source: "music", AccountID: account},
				Action:   action,
				Bucket:   t.audio.bucket.Name,
				BucketID: t.audio.bucket.ID,
				Path:     t.nfoRel,
			}
			if previous != nil {
				event.Before = audit.Snapshot(previous)
				if t.nfoRow != nil {
					event.Before.FileID = t.nfoRow.ID
				}
			}
			if err == nil {
				event.After = audit.Snapshot(t.nfoInfo)
				event.After.Checksum = hex.EncodeToString(t.nfoChecksum)
			}
			event.Record(err)
		}
		if err == nil {
			evType := db.FileEventModified
			if !existed {
				evType = db.FileEventCreated
			}
			modTime := t.nfoInfo.ModTime().UTC()
			if recErr := s.database.RecordFileEvents(db.FileEvent{
				Type:     evType,
				Source:   db.FileEventSourceMusic,
				BucketID: t.audio.bucket.ID,
				Bucket:   t.audio.bucket.Name,
				Path:     t.nfoRel,
				Size:     t.nfoInfo.Size(),
				ModTime:  &modTime,
				Checksum: hex.EncodeToString(t.nfoChecksum),
			}); recErr != nil {
				log.Error("record file event: ", recErr)
			}
		}
		if err != nil {
			return err
		}
	}
	r.Tracks, err = s.refreshEdit(t)
	if err != nil {
		s.BucketChanged(t.audio.bucket.ID, []string{t.audio.row.Path}, fs.PathChanges{})
		if len(changes) > 0 {
			return errors.New("文件已写入，索引更新失败，已安排重新扫描")
		}
		return err
	}
	return nil
}

func (t *editTarget) writeSource(ctx context.Context, s *Service, account int, changes tagChanges) error {
	a := t.audio
	var srcRow *db.File
	var srcPath string
	var srcInfo os.FileInfo
	var audioSum []byte

	if t.preview.Cue {
		if t.cueCount > 1 {
			return errors.New("多份 CUE 引用同一文件，无法确定写入位置")
		}
		if t.sheet.MultiFile {
			return errMultiCueEdit
		}
		row, err := s.database.GetFile(a.bucket.ID, t.cueRel)
		if err != nil {
			return errors.New("CUE 尚未完成索引，请先扫描存储桶")
		}
		info, err := os.Lstat(t.cuePath)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 2<<20 {
			return errTags
		}
		srcRow, srcPath, srcInfo = row, t.cuePath, info
	} else {
		srcRow, srcPath, srcInfo = a.row, a.path, a.info
	}

	if srcInfo.Mode().Perm()&0222 == 0 {
		return os.ErrPermission
	}
	f, err := fs.OpenFileVersion(srcPath, srcInfo)
	if err != nil {
		return err
	}
	single := fs.SingleLink(f)
	if !single {
		f.Close()
		return errors.New("无法安全替换有多个硬链接的文件")
	}
	srcChecksum, err := fs.HashFileVersion(srcPath, srcInfo)
	if err != nil {
		f.Close()
		return err
	}
	if t.preview.Cue {
		if len(t.cueRaw) > 0 {
			sum, _ := fs.XXHash(bytes.NewReader(t.cueRaw))
			if !bytes.Equal(sum, srcChecksum) {
				f.Close()
				return fs.ErrFileChanging
			}
		}
		audioSum, err = fs.HashFileVersion(a.path, a.info)
	} else {
		var block tagBlock
		block, err = audioBlock(f, srcInfo.Size(), path.Ext(a.row.Name), nil)
		if err == nil {
			audioSum, err = fs.Blake3(io.NewSectionReader(f, block.audioOffset, block.audioSize))
		}
	}
	f.Close()
	if err != nil {
		return err
	}

	ext := path.Ext(srcRow.Name)
	stage, err := fs.StageEdit(a.bucket, ext)
	if err != nil {
		return err
	}
	temp := stage.Name()
	defer os.Remove(temp)
	defer stage.Close()

	if t.preview.Cue {
		data, e := patchCue(t.cueRaw, t.number, changes)
		if e != nil {
			return e
		}
		if _, err = stage.Write(data); err != nil {
			return err
		}
	} else {
		orig, e := fs.OpenFileVersion(srcPath, srcInfo)
		if e != nil {
			return e
		}
		defer orig.Close()
		block, e := audioBlock(orig, srcInfo.Size(), ext, changes)
		if e != nil {
			return e
		}
		if e = block.write(stage, orig, srcInfo.Size()); e != nil {
			return e
		}
	}
	if err = fs.CopyEditAttributes(srcPath, srcInfo, stage); err != nil {
		return err
	}
	if err = stage.Sync(); err != nil {
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	next, err := os.Lstat(temp)
	if err != nil {
		return err
	}
	if !next.Mode().IsRegular() {
		return fs.ErrFileChanging
	}
	if t.preview.Cue {
		text, e := readText(temp)
		if e != nil {
			return e
		}
		sheet, e := parseEditableCue(text)
		if e != nil {
			return e
		}
		expected := t.sheet
		expected.Tracks = slices.Clone(expected.Tracks)
		for key, v := range changes {
			value := ""
			if v != nil {
				value = *v
			}
			switch key {
			case "album":
				expected.Album = value
			case "albumArtist":
				expected.Artist = value
			default:
				for i, c := range expected.Tracks {
					if c.Number == t.number {
						if key == "title" {
							expected.Tracks[i].Title = value
						} else {
							expected.Tracks[i].Artist = value
						}
					}
				}
			}
		}
		if expected.Album != sheet.Album || expected.Artist != sheet.Artist || expected.File != sheet.File || !slices.Equal(expected.Tracks, sheet.Tracks) {
			return errTags
		}
	} else {
		if err = t.verifyAudio(ctx, s, temp, next, audioSum, changes); err != nil {
			return err
		}
	}
	sum, err := fs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}

	s.indexMu.Lock()
	err = fs.PublishEdit(ctx, a.bucket, srcPath, srcInfo, srcChecksum, temp, func() error {
		if ok, e := s.store.InLibrary(a.row.ID); e != nil || !ok {
			return errors.New("音乐来源或文件已变化")
		}
		current, e := s.file(a.row.ID)
		if e != nil || current.path != a.path || current.version != a.version || !os.SameFile(current.info, a.info) {
			return fs.ErrFileChanging
		}
		if t.preview.Cue {
			row, e := s.database.GetFileByID(srcRow.ID)
			if e != nil || row.Path != srcRow.Path || row.BucketID != srcRow.BucketID {
				return fs.ErrFileChanging
			}
			currentSum, e := fs.HashFileVersion(a.path, a.info)
			if e != nil || !bytes.Equal(currentSum, audioSum) {
				return fs.ErrFileChanging
			}
		}
		return fs.CheckFileVersion(temp, next)
	})
	s.indexMu.Unlock()

	if audit.Enabled() {
		event := audit.Event{
			Actor:    audit.Actor{Source: "music", AccountID: account},
			Action:   "modify",
			Bucket:   a.bucket.Name,
			BucketID: srcRow.BucketID,
			Path:     srcRow.Path,
			Before:   audit.Snapshot(srcInfo),
		}
		event.Before.FileID = srcRow.ID
		if err == nil {
			event.After = audit.Snapshot(next)
			event.After.FileID = srcRow.ID
			event.After.Checksum = hex.EncodeToString(sum)
		}
		event.Record(err)
	}
	if err == nil {
		modTime := next.ModTime().UTC()
		if recErr := s.database.RecordFileEvents(db.FileEvent{
			Type:     db.FileEventModified,
			Source:   db.FileEventSourceMusic,
			BucketID: srcRow.BucketID,
			Bucket:   a.bucket.Name,
			Path:     srcRow.Path,
			Size:     next.Size(),
			ModTime:  &modTime,
			Checksum: hex.EncodeToString(sum),
		}); recErr != nil {
			log.Error("record file event: ", recErr)
		}
	}
	if err != nil {
		return err
	}
	t.sourceRow, t.sourcePath, t.sourceInfo, t.sourceChecksum, t.sourceModified = srcRow, srcPath, next, sum, true
	return nil
}

func (t *editTarget) verifyAudio(ctx context.Context, s *Service, name string, info os.FileInfo, audioSum []byte, changes tagChanges) error {
	f, err := fs.OpenFileVersion(name, info)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := audioBlock(f, info.Size(), path.Ext(name), nil)
	if err != nil {
		return err
	}
	hash, err := fs.Blake3(io.NewSectionReader(f, b.audioOffset, b.audioSize))
	if err != nil || !bytes.Equal(hash, audioSum) {
		return errors.New("音频内容校验失败，原件未修改")
	}
	after, err := s.readAudio(ctx, name)
	if err != nil {
		return err
	}
	before := t.meta
	left, right := maps.Clone(before.Tags), maps.Clone(after.Tags)
	for key, v := range changes {
		want := ""
		if v != nil {
			want = *v
		}
		if tagValue(after, key) != want {
			return errors.New("写入的标签无法正确读回，原件未修改")
		}
		for k := range left {
			if fieldForKey(k) == key {
				delete(left, k)
			}
		}
		for k := range right {
			if fieldForKey(k) == key {
				delete(right, k)
			}
		}
	}
	if !maps.Equal(left, right) || before.Audio != after.Audio || before.Picture != after.Picture {
		return errors.New("检测到未选中的内容变化，原件未修改")
	}
	return nil
}

func (t *editTarget) writeNFO(ctx context.Context, s *Service, album bool, changes tagChanges) error {
	a := t.audio
	nextNFO := patchMusicNFO(t.nfo, a.row.Name, album, t.preview.Cue, t.number, t.baseValues, changes)
	encoded, err := encodeMusicNFO(nextNFO)
	if err != nil {
		return err
	}
	stage, err := fs.StageEdit(a.bucket, ".nfo")
	if err != nil {
		return err
	}
	temp := stage.Name()
	defer os.Remove(temp)
	defer stage.Close()
	if _, err = stage.Write(encoded); err != nil {
		return err
	}
	if t.nfoExists {
		if err = fs.CopyEditAttributes(t.nfoPath, t.nfoInfo, stage); err != nil {
			return err
		}
	} else {
		if err = stage.Chmod(0644); err != nil {
			return err
		}
	}
	if err = stage.Sync(); err != nil {
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	next, err := os.Lstat(temp)
	if err != nil {
		return err
	}
	if !next.Mode().IsRegular() {
		return fs.ErrFileChanging
	}
	parsed, _, err := readMusicNFO(temp)
	if err != nil {
		return err
	}
	if !t.verifyNFO(parsed, changes) {
		return errors.New("写入的 NFO 无法正确读回")
	}
	sum, err := fs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}
	// Readers of the old file must never publish their stale metadata afterwards.
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	check := func() error {
		if ok, e := s.store.InLibrary(a.row.ID); e != nil || !ok {
			return errors.New("音乐来源或文件已变化")
		}
		current, e := s.file(a.row.ID)
		if e != nil || current.path != a.path || current.version != a.version || !os.SameFile(current.info, a.info) {
			return fs.ErrFileChanging
		}
		return fs.CheckFileVersion(temp, next)
	}
	if t.nfoExists {
		err = fs.PublishEdit(ctx, a.bucket, t.nfoPath, t.nfoInfo, t.nfoChecksum, temp, check)
	} else {
		err = fs.PublishNewEdit(ctx, a.bucket, t.nfoPath, temp, check)
	}
	if err != nil {
		return err
	}
	t.nfoExists = true
	t.nfoInfo, t.nfoChecksum, t.nfo, t.nfoRaw = next, sum, nextNFO, encoded
	return nil
}

func (t *editTarget) verifyNFO(parsed musicNFO, changes tagChanges) bool {
	fileNFO := parsed.entry(t.audio.row.Name, 0)
	for k, v := range changes {
		want := ""
		if v != nil {
			want = *v
		}
		var got string
		if !t.preview.Cue {
			switch k {
			case "title":
				got = nfoValue(fileNFO.Title, t.baseValues[k])
			case "artist":
				got = nfoValue(fileNFO.Artist, t.baseValues[k])
			case "album":
				got = nfoAlbumValue(fileNFO.Album, parsed.Title, t.baseValues[k])
			case "albumArtist":
				got = nfoAlbumValue(fileNFO.AlbumArtist, parsed.AlbumArtist, t.baseValues[k])
			case "year":
				got = nfoValue(parsed.Year, t.baseValues[k])
			case "genre":
				got = nfoValue(parsed.Genre, t.baseValues[k])
			case "trackNumber":
				got = nfoValue(fileNFO.TrackNumber, t.baseValues[k])
			}
		} else {
			switch k {
			case "album":
				got = nfoAlbumValue(fileNFO.Album, parsed.Title, t.baseValues[k])
			case "albumArtist":
				got = nfoAlbumValue(fileNFO.AlbumArtist, parsed.AlbumArtist, t.baseValues[k])
			case "year":
				got = nfoValue(parsed.Year, t.baseValues[k])
			case "genre":
				got = nfoValue(parsed.Genre, t.baseValues[k])
			case "title":
				got = nfoValue(parsed.entry(t.audio.row.Name, t.number).Title, t.baseValues[k])
			case "artist":
				got = nfoValue(parsed.entry(t.audio.row.Name, t.number).Artist, t.baseValues[k])
			case "trackNumber":
				got = nfoValue(parsed.entry(t.audio.row.Name, t.number).TrackNumber, t.baseValues[k])
			}
		}
		if got != want {
			return false
		}
	}
	return true
}

func (s *Service) refreshEdit(t *editTarget) ([]Track, error) {
	// Commit from a fresh disk read even if the request was cancelled after rename.
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	var nfo musicNFO
	var nfoStamp string
	var nfoChanged *db.File
	if t.nfoExists {
		sum, err := fs.HashFileVersion(t.nfoPath, t.nfoInfo)
		if err != nil || !bytes.Equal(sum, t.nfoChecksum) {
			return nil, fs.ErrFileChanging
		}
		var raw []byte
		nfo, raw, err = readMusicNFO(t.nfoPath)
		if err != nil {
			return nil, err
		}
		nfoStamp = digest(string(raw))
		nfoChanged = &db.File{
			BucketID:  t.audio.bucket.ID,
			Path:      t.nfoRel,
			Name:      path.Base(t.nfoRel),
			Directory: path.Dir(t.nfoRel),
			IsDir:     false,
			Ext:       ".nfo",
			Size:      t.nfoInfo.Size(),
			ModTime:   t.nfoInfo.ModTime(),
			Mod:       t.nfoInfo.Mode(),
			Checksum:  sum,
		}
	}
	var sourceChanged *db.File
	stamp, sheet := t.cueStamp, t.sheet
	if t.sourceModified {
		sum, err := fs.HashFileVersion(t.sourcePath, t.sourceInfo)
		if err != nil || !bytes.Equal(sum, t.sourceChecksum) {
			return nil, fs.ErrFileChanging
		}
		changed := *t.sourceRow
		changed.Size, changed.ModTime, changed.Mod, changed.Checksum = t.sourceInfo.Size(), t.sourceInfo.ModTime(), t.sourceInfo.Mode(), sum
		sourceChanged = &changed
		if t.preview.Cue {
			text, e := readText(t.sourcePath)
			if e != nil {
				return nil, e
			}
			sheet, e = parseEditableCue(text)
			if e != nil {
				return nil, e
			}
			stamp = digest(text)
		}
	}
	a, err := s.file(t.audio.row.ID)
	if err != nil {
		return nil, err
	}
	m, err := s.readAudio(context.Background(), a.path)
	if err != nil {
		return nil, err
	}
	cover := findDiskCover(a.bucket.Location, a.row.Path, a.path)
	lyrics := findDiskLyrics(a.bucket.Location, a.row.Path)
	rec := makeRecord(a, m, sheet, nfo, cover, lyrics)
	data, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	if err = fs.CheckFileVersion(a.path, a.info); err != nil {
		return nil, err
	}
	if t.nfoExists {
		if err = fs.CheckFileVersion(t.nfoPath, t.nfoInfo); err != nil {
			return nil, err
		}
	}
	if t.sourceModified {
		if err = fs.CheckFileVersion(t.sourcePath, t.sourceInfo); err != nil {
			return nil, err
		}
	}
	if err = s.store.Edited(nfoChanged, sourceChanged, a.row, indexStamp(a.version, stamp, nfoStamp, cover, lyrics), data); err != nil {
		return nil, err
	}
	return rec.Tracks, nil
}
