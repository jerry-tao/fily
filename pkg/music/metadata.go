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
	TrackID string     `json:"trackId"`
	Base    string     `json:"base"`
	Changes tagChanges `json:"changes"`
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
	audio              sourceFile
	meta               metadata
	target             *db.File
	name               string
	info               os.FileInfo
	checksum, audioSum []byte
	sheet              cueSheet
	cueStamp           string
	raw                []byte
	number             int
	preview            EditPreview
	identity           string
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
	seen := map[int]bool{}
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		num, _ := trackFileID(id)
		if seen[num] {
			continue
		}
		seen[num] = true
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
	t := &editTarget{audio: a, target: a.row, name: a.path, info: a.info}
	t.preview = EditPreview{TrackID: track, Values: map[string]string{}, Fallback: map[string]string{}, Affected: 1}
	// Resolve the sheet from disk on every preview and save, even if a scan hasn't run yet.
	if err = t.findSheet(s); err != nil {
		return nil, err
	}
	t.preview.Path = a.bucket.Name + t.target.Path
	if t.info.Mode().Perm()&0222 == 0 {
		return nil, os.ErrPermission
	}
	f, err := fs.OpenFileVersion(t.name, t.info)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !fs.SingleLink(f) {
		return nil, errors.New("无法安全替换有多个硬链接的文件")
	}
	t.checksum, err = fs.HashFileVersion(t.name, t.info)
	if err != nil {
		return nil, err
	}
	if t.preview.Cue {
		if len(t.raw) > 0 {
			sum, _ := fs.XXHash(bytes.NewReader(t.raw))
			if !bytes.Equal(sum, t.checksum) {
				return nil, fs.ErrFileChanging
			}
		}
		t.audioSum, err = fs.HashFileVersion(a.path, a.info)
	} else {
		var block tagBlock
		block, err = audioBlock(f, t.info.Size(), path.Ext(a.row.Name), nil)
		if err == nil {
			t.audioSum, err = fs.Blake3(io.NewSectionReader(f, block.audioOffset, block.audioSize))
		}
	}
	if err != nil {
		return nil, err
	}
	t.meta, err = s.readAudio(ctx, a.path)
	if err != nil {
		return nil, err
	}
	if err = fs.CheckFileVersion(a.path, a.info); err != nil {
		return nil, err
	}
	if err = fs.CheckFileVersion(t.name, t.info); err != nil {
		return nil, err
	}
	return t, t.describe(track, album)
}

func (t *editTarget) findSheet(s *Service) error {
	a := t.audio
	entries, err := os.ReadDir(filepath.Dir(a.path))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(path.Ext(entry.Name()), ".cue") {
			continue
		}
		rel := path.Join(path.Dir(a.row.Path), entry.Name())
		name, e := safePath(a.bucket.Location, rel)
		if e != nil {
			return e
		}
		if fs.IsHidden(name) {
			continue
		}
		raw, e := readTextBytes(name)
		if e != nil {
			return e
		}
		text, e := decodeText(raw)
		if e != nil {
			return e
		}
		sheets, e := parseCue(text)
		if e != nil {
			if strings.Contains(strings.ToLower(text), strings.ToLower(a.row.Name)) || strings.EqualFold(strings.TrimSuffix(entry.Name(), path.Ext(entry.Name())), strings.TrimSuffix(a.row.Name, path.Ext(a.row.Name))) {
				return e
			}
			continue
		}
		i := slices.IndexFunc(sheets, func(sheet cueSheet) bool { return sheet.File == a.row.Name })
		if i < 0 {
			continue
		}
		if t.sheet.File != "" {
			return errors.New("多份 CUE 引用同一文件，无法确定写入位置")
		}
		sheet := sheets[i]
		if sheet.MultiFile {
			if !sheet.wholeFile() {
				return errMultiCueEdit
			}
			// The track owns the entire audio file. Only its tags are writable.
			t.sheet, t.cueStamp = sheet, digest(text)
			continue
		}
		t.target, e = s.database.GetFile(a.bucket.ID, rel)
		if e != nil {
			return errors.New("CUE 尚未完成索引，请先扫描存储桶")
		}
		t.info, e = os.Lstat(name)
		if e != nil {
			return e
		}
		if !t.info.Mode().IsRegular() || t.info.Size() > 2<<20 {
			return errTags
		}
		t.raw = raw
		t.sheet, t.name, t.preview.Cue = sheet, name, true
	}
	return nil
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

func tagValue(m metadata, key string) string {
	if key == "albumArtist" {
		return first(m.Tags["album_artist"], m.Tags["albumartist"], m.Tags["album artist"])
	}
	return m.Tags[tagKeys[key]]
}

func (t *editTarget) describe(track string, album bool) error {
	a, p := t.audio, &t.preview
	v := p.Values
	identity := fmt.Sprintf("%s/%d/%s/%d/%s/%x", a.bucket.MarkerID, a.row.ID, a.row.Path, t.target.ID, t.target.Path, t.audioSum)
	if !p.Cue {
		if track != strconv.Itoa(a.row.ID) {
			return errors.New("分轨已变化，请重新扫描")
		}
		for _, k := range tagFields {
			if !album || k == "album" || k == "albumArtist" {
				v[k] = tagValue(t.meta, k)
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
		for _, c := range t.sheet.Tracks {
			if c.Start >= t.meta.Duration {
				return errors.New("CUE 分轨时间无效")
			}
			identity += fmt.Sprintf("/%d@%f", c.Number, c.Start)
			if track == fmt.Sprintf("%d.%d", a.row.ID, c.Number) {
				matched = true
				if !album {
					t.number = c.Number
					v["title"], v["artist"] = c.Title, c.Artist
					p.Fallback["artist"] = first(t.sheet.Artist, t.meta.Tags["artist"])
					p.Fallback["title"] = fmt.Sprintf("第 %d 首", c.Number)
				}
			}
		}
		if !matched {
			return errors.New("该曲目与当前 CUE 不符，请重新扫描")
		}
		if album {
			p.Affected = len(t.sheet.Tracks)
			v["album"], v["albumArtist"] = t.sheet.Album, t.sheet.Artist
			p.Fallback["album"], p.Fallback["albumArtist"] = tagValue(t.meta, "album"), tagValue(t.meta, "albumArtist")
		}
	}
	t.identity = digest(identity)
	return nil
}

func (s *Service) ApplyMetadata(ctx context.Context, account int, items []EditItem) []EditResult {
	var results []EditResult
	count := map[int]int{}
	for _, item := range items {
		id, _ := trackFileID(item.TrackID)
		count[id]++
	}
	for _, item := range items {
		id, _ := trackFileID(item.TrackID)
		r := EditResult{TrackID: item.TrackID}
		if count[id] > 1 {
			r.Error = "同一文件只能提交一次"
		} else {
			s.editMu.Lock()
			err := s.applyOne(ctx, account, item, &r)
			s.editMu.Unlock()
			if err != nil {
				r.Error = editError(err)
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
	for _, k := range tagFields {
		v, ok := item.Changes[k]
		if !ok {
			continue
		}
		want := ""
		if v != nil {
			want = *v
		}
		current, original := t.preview.Values[k], base.preview.Values[k]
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
	if len(changes) > 0 {
		previous := t.info
		err = t.write(ctx, s, changes)
		if audit.Enabled() {
			event := audit.Event{Actor: audit.Actor{Source: "music", AccountID: account}, Action: "modify",
				Bucket: t.audio.bucket.Name, BucketID: t.target.BucketID, Path: t.target.Path, Before: audit.Snapshot(previous)}
			event.Before.FileID = t.target.ID
			if err == nil {
				event.After = audit.Snapshot(t.info)
				event.After.FileID = t.target.ID
				event.After.Checksum = hex.EncodeToString(t.checksum)
			}
			event.Record(err)
		}
		if err == nil {
			modTime := t.info.ModTime().UTC()
			if recErr := s.database.RecordFileEvents(db.FileEvent{
				Type:     db.FileEventModified,
				Source:   db.FileEventSourceMusic,
				BucketID: t.target.BucketID,
				Bucket:   t.audio.bucket.Name,
				Path:     t.target.Path,
				Size:     t.info.Size(),
				ModTime:  &modTime,
				Checksum: hex.EncodeToString(t.checksum),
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

func (t *editTarget) write(ctx context.Context, s *Service, changes tagChanges) error {
	a := t.audio
	ext := path.Ext(t.target.Name)
	stage, err := fs.StageEdit(a.bucket, ext)
	if err != nil {
		return err
	}
	temp := stage.Name()
	defer os.Remove(temp)
	defer stage.Close()
	if t.preview.Cue {
		data, e := patchCue(t.raw, t.number, changes)
		if e != nil {
			return e
		}
		if _, err = stage.Write(data); err != nil {
			return err
		}
	} else {
		orig, e := fs.OpenFileVersion(t.name, t.info)
		if e != nil {
			return e
		}
		defer orig.Close()
		block, e := audioBlock(orig, t.info.Size(), ext, changes)
		if e != nil {
			return e
		}
		if e = block.write(stage, orig, t.info.Size()); e != nil {
			return e
		}
	}
	if err = fs.CopyEditAttributes(t.name, t.info, stage); err != nil {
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
		if err = t.verifyAudio(ctx, s, temp, next, changes); err != nil {
			return err
		}
	}
	sum, err := fs.HashFileVersion(temp, next)
	if err != nil {
		return err
	}
	// Readers of the old file must never publish their stale metadata afterwards.
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	err = fs.PublishEdit(ctx, a.bucket, t.name, t.info, t.checksum, temp, func() error {
		if ok, e := s.store.InLibrary(a.row.ID); e != nil || !ok {
			return errors.New("音乐来源或文件已变化")
		}
		current, e := s.file(a.row.ID)
		if e != nil || current.path != a.path || current.version != a.version || !os.SameFile(current.info, a.info) {
			return fs.ErrFileChanging
		}
		if t.preview.Cue {
			row, e := s.database.GetFileByID(t.target.ID)
			if e != nil || row.Path != t.target.Path || row.BucketID != t.target.BucketID {
				return fs.ErrFileChanging
			}
			currentSum, e := fs.HashFileVersion(a.path, a.info)
			if e != nil || !bytes.Equal(currentSum, t.audioSum) {
				return fs.ErrFileChanging
			}
		}
		return fs.CheckFileVersion(temp, next)
	})
	if err != nil {
		return err
	}
	t.info, t.checksum = next, sum
	return nil
}

func (t *editTarget) verifyAudio(ctx context.Context, s *Service, name string, info os.FileInfo, changes tagChanges) error {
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
	if err != nil || !bytes.Equal(hash, t.audioSum) {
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

func (s *Service) refreshEdit(t *editTarget) ([]Track, error) {
	// Commit from a fresh disk read even if the request was cancelled after rename.
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	sum, err := fs.HashFileVersion(t.name, t.info)
	if err != nil || !bytes.Equal(sum, t.checksum) {
		return nil, fs.ErrFileChanging
	}
	a, err := s.file(t.audio.row.ID)
	if err != nil {
		return nil, err
	}
	m, err := s.readAudio(context.Background(), a.path)
	if err != nil {
		return nil, err
	}
	stamp, sheet := t.cueStamp, t.sheet
	if t.preview.Cue {
		text, e := readText(t.name)
		if e != nil {
			return nil, e
		}
		sheet, e = parseEditableCue(text)
		if e != nil {
			return nil, e
		}
		stamp = digest(text)
	}
	dir := path.Dir(a.row.Path)
	var cover, lyrics string
	for _, name := range []string{"cover.jpg", "folder.jpg"} {
		rel := path.Join(dir, name)
		if _, e := safePath(a.bucket.Location, rel); e == nil {
			cover = rel
			break
		}
	}
	rel := strings.TrimSuffix(a.row.Path, path.Ext(a.row.Path)) + ".lrc"
	if _, e := safePath(a.bucket.Location, rel); e == nil {
		lyrics = rel
	}
	rec := makeRecord(a, m, sheet, cover, lyrics)
	data, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	changed := *t.target
	changed.Size, changed.ModTime, changed.Mod, changed.Checksum = t.info.Size(), t.info.ModTime(), t.info.Mode(), sum
	if err = fs.CheckFileVersion(a.path, a.info); err != nil {
		return nil, err
	}
	if err = fs.CheckFileVersion(t.name, t.info); err != nil {
		return nil, err
	}
	if err = s.store.Edited(&changed, a.row, indexStamp(a.version, stamp, cover, lyrics), data); err != nil {
		return nil, err
	}
	return rec.Tracks, nil
}
