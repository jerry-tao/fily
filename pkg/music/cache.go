package music

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
)

type coverCandidate struct {
	rel, version string
}

type coverSource struct {
	kind    string
	picture int
	rel     string
	path    string
	version string
}

type warmedCover struct {
	source coverSource
	row    db.MusicCoverCache
}

type mediaCache struct {
	dir         string
	mu          sync.Mutex
	readers     map[string]int
	jobs        map[string]*cacheJob
	budget      int64
	slots       chan struct{}
	streamSlots chan struct{}
}

func newCache(dir string) *mediaCache {
	return &mediaCache{
		dir:         dir,
		jobs:        map[string]*cacheJob{},
		budget:      4 << 30,
		readers:     map[string]int{},
		slots:       make(chan struct{}, 2),
		streamSlots: make(chan struct{}, 4),
	}
}
func (c *mediaCache) name(f sourceFile, mode string) string {
	return filepath.Join(c.dir, digest("music-v1:"+f.version+":"+mode)+".media")
}
func rangeKey(start, end, duration float64) string {
	if start < 0 {
		start = 0
	}
	if end <= 0 || (duration > 0 && end >= duration-0.0005) {
		end = duration
	}
	if start <= 0.0005 && (duration <= 0 || end >= duration-0.0005) {
		return ""
	}
	return fmt.Sprintf("%.3f-%.3f", start, end)
}
func (c *mediaCache) nameRange(f sourceFile, mode string, start, end, duration float64) string {
	if rk := rangeKey(start, end, duration); rk != "" {
		return filepath.Join(c.dir, digest("music-v1:"+f.version+":"+mode+":"+rk)+".media")
	}
	return c.name(f, mode)
}
func (c *mediaCache) has(f sourceFile, mode string, start, end, duration float64) bool {
	_, err := os.Stat(c.nameRange(f, mode, start, end, duration))
	return err == nil
}
func (c *mediaCache) trimLocked(keep string) {

	entries, _ := os.ReadDir(c.dir)
	var total int64
	var files []os.FileInfo
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".media" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, info)
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for _, f := range files {
		if total <= c.budget {
			break
		}
		p := filepath.Join(c.dir, f.Name())
		if p != keep && c.readers[p] == 0 && os.Remove(p) == nil {
			total -= f.Size()
		}
	}
}

type cacheJob struct {
	running bool
	percent int
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	err     error
}

// Keep preparing while any listener still wants this representation, including
// when the listener that originally started FFmpeg changes tracks.
func (c *mediaCache) generate(ctx context.Context, f sourceFile, mode string, build func(context.Context, string) error) error {
	return c.generateTarget(ctx, f, c.name(f, mode), build)
}

func (c *mediaCache) generateTarget(ctx context.Context, f sourceFile, target string, build func(context.Context, string) error) error {
	c.mu.Lock()
	if _, err := os.Stat(target); err == nil {
		c.mu.Unlock()
		return nil
	}
	job := c.jobs[target]
	if job == nil {
		work, cancel := context.WithTimeout(context.Background(), time.Hour)
		job = &cacheJob{done: make(chan struct{}), cancel: cancel}
		c.jobs[target] = job
		go func() {
			defer cancel()
			err := c.build(work, f, target, build)
			c.mu.Lock()
			defer c.mu.Unlock()
			job.err = err
			if c.jobs[target] == job {
				delete(c.jobs, target)
			}
			close(job.done)
		}()
	}
	job.waiters++
	c.mu.Unlock()
	select {
	case <-job.done:
		return job.err
	case <-ctx.Done():
		c.mu.Lock()
		job.waiters--
		if job.waiters == 0 && c.jobs[target] == job {
			delete(c.jobs, target)
			job.cancel()
		}
		c.mu.Unlock()
		return ctx.Err()
	}
}
func (c *mediaCache) build(ctx context.Context, f sourceFile, target string, build func(context.Context, string) error) error {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	c.mu.Lock()
	if job := c.jobs[target]; job != nil && ctx.Err() == nil {
		job.running = true
	}
	c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, "pending-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = build(ctx, name); err != nil {
		return err
	}
	if err = fs.CheckBucketMarker(f.bucket.Location, f.bucket.MarkerID); err != nil {
		return err
	}
	if err := fs.CheckFileVersion(f.path, f.info); err != nil {
		return errors.New("源文件已变更，请重新播放")
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	if info.Size() > c.budget {
		return errors.New("播放副本超出缓存容量")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(name, target); err != nil {
		return err
	}
	c.trimLocked(target)
	return nil
}
func (c *mediaCache) serve(w http.ResponseWriter, r *http.Request, p, name, mime string, mod time.Time) error {
	c.mu.Lock()
	file, err := os.Open(p)
	if err == nil {
		c.readers[p]++
		now := time.Now()
		_ = os.Chtimes(p, now, now)
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	defer func() {
		file.Close()
		c.mu.Lock()
		c.readers[p]--
		if c.readers[p] == 0 {
			delete(c.readers, p)
		}
		c.mu.Unlock()
	}()
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, name, mod, file)
	return nil
}

type Preparation struct {
	State   string `json:"state"`
	Percent int    `json:"percent"`
}

func (s *Service) Preparation(id int, version, mode string) (Preparation, error) {
	return s.PreparationRange(context.Background(), id, version, mode, 0, 0)
}

func (s *Service) PreparationRange(ctx context.Context, id int, version, mode string, start, end float64) (Preparation, error) {
	if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 || math.IsNaN(end) || math.IsInf(end, 0) || end < 0 {
		return Preparation{}, errors.New("播放区间无效")
	}
	if end > 0 && start >= end {
		return Preparation{}, errors.New("播放区间无效")
	}
	f, err := s.file(id)
	if err != nil {
		return Preparation{}, err
	}
	if version != f.version {
		return Preparation{}, errors.New("源文件已更新")
	}
	target := s.cache.name(f, mode)
	if start > 0 || end > 0 {
		m, err := s.inspect(ctx, f)
		if err != nil {
			return Preparation{}, err
		}
		target = s.cache.nameRange(f, mode, start, end, m.Duration)
	}
	c := s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	job := c.jobs[target]
	if job == nil {
		return Preparation{State: "idle"}, nil
	}
	if job.running {
		return Preparation{State: "running", Percent: job.percent}, nil
	}
	return Preparation{State: "queued"}, nil
}

type progressWriter struct {
	partial  string
	duration float64
	report   func(int)
}

func (p *progressWriter) Write(data []byte) (int, error) {
	lines := strings.Split(p.partial+string(data), "\n")
	p.partial = lines[len(lines)-1]
	for _, line := range lines[:len(lines)-1] {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "out_time_us=")
		if !ok || p.duration <= 0 {
			continue
		}
		if us, err := strconv.ParseInt(value, 10, 64); err == nil {
			p.report(min(99, max(0, int(float64(us)/10000/p.duration))))
		}
	}
	return len(data), nil
}

var ErrRepresentation = errors.New("无法保留源音频规格")

func muxFor(m metadata, opt Option) string {
	switch opt.Mode {
	case "flac":
		return "flac"
	case "copy":
		return map[string]string{"flac": "flac", "aac": "mp4", "alac": "mp4", "mp3": "mp3", "opus": "ogg", "vorbis": "ogg"}[m.Codec]
	case "mp3":
		return "mp3"
	default:
		return "mp4"
	}
}

func encodeArgs(path string, m metadata, opt Option, start, end float64) []string {
	args := []string{"-v", "error", "-xerror", "-nostdin", "-y"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, mediaInput(path)...)
	if end > 0 {
		if dur := end - max(0, start); dur > 0 {
			args = append(args, "-t", strconv.FormatFloat(dur, 'f', 3, 64))
		}
	}
	args = append(args, "-map", fmt.Sprintf("0:%d", m.Index), "-map_metadata", "-1", "-map_chapters", "-1")
	switch opt.Mode {
	case "flac":
		if m.Bits == 32 {
			args = append(args, "-strict", "experimental")
		}
		args = append(args, "-c:a", "flac", "-bits_per_raw_sample", strconv.Itoa(m.Bits))
	case "copy":
		args = append(args, "-c:a", "copy")
	case "aac", "mp3":
		codec := "aac"
		if opt.Mode == "mp3" {
			codec = "libmp3lame"
		}
		args = append(args, "-c:a", codec, "-ar", strconv.Itoa(opt.Rate), "-ac", strconv.Itoa(opt.Channels), "-b:a", "256k")
	}
	return args
}

func escapeTeePath(p string) string {
	p = filepath.ToSlash(p)
	var b strings.Builder
	b.Grow(len(p))
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '\\', '|', '[', ']', '\'':
			b.WriteByte('\\')
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

func verifyFLACHeader(head []byte, m metadata) error {
	if len(head) < 42 || string(head[:4]) != "fLaC" || (head[4]&0x7f) != 0 {
		return ErrRepresentation
	}
	blockLen := int(head[5])<<16 | int(head[6])<<8 | int(head[7])
	if blockLen != 34 {
		return ErrRepresentation
	}
	rate := int(head[18])<<12 | int(head[19])<<4 | int(head[20])>>4
	channels := ((int(head[20]) >> 1) & 0x07) + 1
	bits := (((int(head[20]) & 0x01) << 4) | (int(head[21]) >> 4)) + 1
	if rate != m.Rate || channels != m.Channels || bits != m.Bits {
		return ErrRepresentation
	}
	return nil
}

func readInitialChunk(r io.Reader, minBytes int) ([]byte, bool, error) {
	buf := make([]byte, max(4096, minBytes))
	n := 0
	for n < minBytes {
		k, err := r.Read(buf[n:])
		n += k
		if err == io.EOF {
			return buf[:n], true, nil
		}
		if err != nil {
			return buf[:n], false, err
		}
	}
	return buf[:n], false, nil
}

func (s *Service) Prepare(ctx context.Context, id int, version, mode string) (Audio, error) {
	return s.PrepareRange(ctx, id, version, mode, 0, 0)
}

func (s *Service) PrepareRange(ctx context.Context, id int, version, mode string, start, end float64) (Audio, error) {
	if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 || math.IsNaN(end) || math.IsInf(end, 0) || end < 0 {
		return Audio{}, errors.New("播放区间无效")
	}
	if end > 0 && start >= end {
		return Audio{}, errors.New("播放区间无效")
	}
	f, err := s.file(id)
	if err != nil {
		return Audio{}, err
	}
	if version != f.version {
		return Audio{}, errors.New("源文件已更新，请重新点播")
	}
	m, err := s.inspect(ctx, f)
	if err != nil {
		return Audio{}, err
	}
	if m.Duration > 0 && start >= m.Duration {
		return Audio{}, errors.New("播放起点超出音频时长")
	}
	var opt Option
	for _, o := range m.options() {
		if o.Mode == mode {
			opt = o
			break
		}
	}
	if opt.Mode == "" {
		return Audio{}, errors.New("音频格式不适用于所选转换")
	}
	if mode == "original" {
		return m.Audio, nil
	}
	target := s.cache.nameRange(f, mode, start, end, m.Duration)
	dur := m.Duration
	if end > 0 && (dur <= 0 || end < dur) {
		dur = end
	}
	if start > 0 && dur > start {
		dur -= start
	}
	err = s.cache.generateTarget(ctx, f, target, func(ctx context.Context, tmp string) error {
		args := encodeArgs(f.path, m, opt, start, end)
		mux := muxFor(m, opt)
		if mux == "mp4" {
			args = append(args, "-movflags", "+faststart")
		}
		args = append(args, "-f", mux)
		progress := &progressWriter{duration: dur, report: func(percent int) {
			c := s.cache
			c.mu.Lock()
			defer c.mu.Unlock()
			if job := c.jobs[target]; job != nil && ctx.Err() == nil {
				job.percent = percent
			}
		}}
		args = append(args, "-progress", "pipe:1", "-nostats", tmp)
		if err := runMedia(ctx, "ffmpeg", args, progress); err != nil {
			return err
		}
		got, err := probe(ctx, tmp)
		if err != nil {
			return err
		}
		if mode == "flac" && (got.Bits != m.Bits || got.Rate != m.Rate || got.Channels != m.Channels || (m.Layout != "" && got.Layout != m.Layout)) {
			return ErrRepresentation
		}
		return nil
	})
	if err != nil {
		return Audio{}, err
	}
	got, err := probe(ctx, target)
	return got.Audio, err
}

func (s *Service) ServeAudio(w http.ResponseWriter, r *http.Request, id int, version, mode string) error {
	return s.ServeAudioRange(w, r, id, version, mode, 0, 0, false)
}

func (s *Service) ServeAudioRange(w http.ResponseWriter, r *http.Request, id int, version, mode string, start, end float64, seek bool) error {
	if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 || math.IsNaN(end) || math.IsInf(end, 0) || end < 0 {
		return errors.New("播放区间无效")
	}
	if end > 0 && start >= end {
		return errors.New("播放区间无效")
	}
	f, err := s.file(id)
	if err != nil {
		return err
	}
	if f.version != version {
		return errors.New("源文件已变更")
	}
	m, err := s.inspect(r.Context(), f)
	if err != nil {
		return err
	}
	if m.Duration > 0 && start >= m.Duration {
		return errors.New("播放起点超出音频时长")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	for _, opt := range m.options() {
		if opt.Mode != mode {
			continue
		}
		mime := strings.Split(opt.Mime, ";")[0]
		if mode == "original" {
			file, err := os.Open(f.path)
			if err != nil {
				return err
			}
			defer file.Close()
			w.Header().Set("Content-Type", mime)
			http.ServeContent(w, r, f.row.Name, f.info.ModTime(), file)
			return nil
		}
		target := s.cache.nameRange(f, mode, start, end, m.Duration)
		if !seek {
			err := s.cache.serve(w, r, target, f.row.Name, mime, f.info.ModTime())
			if err == nil {
				return nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Accept-Ranges", "none")
			w.Header().Set("X-Fily-Stream", "1")
			w.WriteHeader(http.StatusOK)
			return nil
		}
		return s.streamAudio(w, r, f, m, opt, mime, start, end, seek, target)
	}
	return errors.New("播放格式无效")
}

func (s *Service) streamAudio(w http.ResponseWriter, r *http.Request, f sourceFile, m metadata, opt Option, mime string, start, end float64, seek bool, target string) error {
	binary := executable.Find("ffmpeg")
	if binary == "" {
		return errors.New("缺少媒体工具 ffmpeg")
	}
	select {
	case s.cache.streamSlots <- struct{}{}:
		defer func() { <-s.cache.streamSlots }()
	case <-r.Context().Done():
		return r.Context().Err()
	}

	mux := muxFor(m, opt)
	if mux == "" {
		return errors.New("播放格式无效")
	}

	var tmpName string
	estSize := f.info.Size()
	if m.Duration > 0 {
		sliceEnd := end
		if sliceEnd <= 0 || sliceEnd > m.Duration {
			sliceEnd = m.Duration
		}
		if sliceDur := sliceEnd - max(0, start); sliceDur > 0 && sliceDur < m.Duration {
			estSize = int64(float64(f.info.Size()) * (sliceDur / m.Duration))
		}
	}
	shouldCache := !seek && s.cache.budget > 0 && estSize <= s.cache.budget
	if shouldCache {
		if err := os.MkdirAll(s.cache.dir, 0700); err == nil {
			if tmp, err := os.CreateTemp(s.cache.dir, "pending-*"); err == nil {
				tmpName = tmp.Name()
				if err := tmp.Close(); err != nil {
					_ = os.Remove(tmpName)
					tmpName = ""
				}
			}
		}
	}
	if tmpName != "" {
		defer os.Remove(tmpName)
	}

	args := encodeArgs(f.path, m, opt, start, end)
	if tmpName != "" {
		pipeOpt := "f=" + mux
		diskOpt := "f=" + mux
		if mux == "mp4" {
			args = append(args, "-flags", "+global_header")
			pipeOpt += ":movflags=frag_keyframe+empty_moov+default_base_moof"
			diskOpt += ":movflags=+faststart"
		}
		teeSpec := fmt.Sprintf("[%s]pipe:1|[%s]%s", pipeOpt, diskOpt, escapeTeePath(tmpName))
		args = append(args, "-f", "tee", teeSpec)
	} else {
		if mux == "mp4" {
			args = append(args, "-movflags", "frag_keyframe+empty_moov+default_base_moof")
		}
		args = append(args, "-f", mux, "pipe:1")
	}

	workCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	cmd := executable.HideWindow(exec.CommandContext(workCtx, binary, args...))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ffmpeg 启动失败：%w", err)
	}

	minHead := 1
	if opt.Mode == "flac" {
		minHead = 42
	}
	head, eof, readErr := readInitialChunk(stdout, minHead)
	if readErr != nil || len(head) == 0 {
		cancel()
		waitErr := cmd.Wait()
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		if readErr != nil {
			return readErr
		}
		if waitErr != nil {
			return fmt.Errorf("ffmpeg 失败：%w", waitErr)
		}
		return errors.New("音频转码未输出数据")
	}
	if opt.Mode == "flac" {
		if err := verifyFLACHeader(head, m); err != nil {
			cancel()
			_ = cmd.Wait()
			return err
		}
	}

	w.Header().Set("Content-Type", mime)
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("X-Fily-Stream", "1")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if _, err := w.Write(head); err != nil {
		cancel()
		_ = cmd.Wait()
		return nil
	}
	if flusher != nil {
		flusher.Flush()
	}

	writeOK := true
	if !eof {
		buf := make([]byte, 32<<10)
		for {
			n, rerr := stdout.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					writeOK = false
					cancel()
					break
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				writeOK = false
				cancel()
				break
			}
		}
	}

	waitErr := cmd.Wait()
	if writeOK && waitErr == nil && tmpName != "" && r.Context().Err() == nil {
		s.commitStreamCache(f, tmpName, target)
	}
	return nil
}

func (s *Service) commitStreamCache(f sourceFile, tmpName, target string) {
	if fs.CheckBucketMarker(f.bucket.Location, f.bucket.MarkerID) != nil {
		return
	}
	if fs.CheckFileVersion(f.path, f.info) != nil {
		return
	}
	info, err := os.Stat(tmpName)
	if err != nil || info.Size() <= 0 || info.Size() > s.cache.budget {
		return
	}
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	if _, err := os.Stat(target); err == nil {
		return
	}
	if os.Rename(tmpName, target) == nil {
		s.cache.trimLocked(target)
	}
}
func (s *Service) Cover(w http.ResponseWriter, r *http.Request, id int) error {
	if r.URL.Query().Get("refresh") == "1" {
		return s.refreshCover(w, r, id, true)
	}
	if err := s.serveCachedCover(w, r, id, false); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.refreshCover(w, r, id, false)
}

func (s *Service) serveCachedCover(w http.ResponseWriter, r *http.Request, id int, noStore bool) error {
	row, err := s.store.CoverCache(id)
	if errors.Is(err, sql.ErrNoRows) {
		return os.ErrNotExist
	}
	if err != nil {
		return err
	}
	target := filepath.Join(s.cache.dir, row.CacheKey+".media")
	if _, err := os.Stat(target); err != nil {
		return err
	}
	etag := `"` + row.CacheKey + `"`
	if noStore {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	return s.cache.serve(w, r, target, "cover", row.MIME, time.Time{})
}

func (s *Service) refreshCover(w http.ResponseWriter, r *http.Request, id int, noStore bool) error {
	f, err := s.file(id)
	if err != nil {
		return err
	}
	var nfo musicNFO
	if nfoPath, e := safePath(f.bucket.Location, nfoRelPath(f.row.Path)); e == nil {
		if parsed, _, e := readMusicNFO(nfoPath); e == nil {
			nfo = parsed
		}
	}
	m, err := s.inspect(r.Context(), f)
	if err != nil {
		return err
	}
	folder, _ := diskCoverCandidate(f.bucket, f.row.Path, f.path)
	if err := s.warmCover(r.Context(), f, m.Picture, nfo, folder); err != nil {
		return err
	}
	return s.serveCachedCover(w, r, id, noStore)
}

func diskCoverCandidate(bucket *db.Bucket, audioRelPath, audioDiskPath string) (coverCandidate, bool) {
	covers := diskCoverCandidates(bucket.Location, audioRelPath, audioDiskPath)
	if len(covers) == 0 {
		return coverCandidate{}, false
	}
	info, err := os.Stat(covers[0].path)
	if err != nil || !info.Mode().IsRegular() {
		return coverCandidate{}, false
	}
	version := digest(fmt.Sprintf("%s/%s/%d/%d", bucket.MarkerID, covers[0].rel, info.Size(), info.ModTime().UnixNano()))
	return coverCandidate{rel: covers[0].rel, version: version}, true
}

func isCoverImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	default:
		return false
	}
}

func nfoCoverCandidate(bucket *db.Bucket, audioRelPath string, nfo musicNFO) (coverCandidate, bool) {
	if nfo.Cover == nil {
		return coverCandidate{}, false
	}
	name := strings.TrimSpace(*nfo.Cover)
	if name == "" || path.Base(name) != name || strings.ContainsAny(name, "/\\") || !isCoverImage(name) {
		return coverCandidate{}, false
	}
	rel := path.Join(path.Dir(audioRelPath), name)
	diskPath, err := safePath(bucket.Location, rel)
	if err != nil {
		return coverCandidate{}, false
	}
	info, err := os.Stat(diskPath)
	if err != nil || !info.Mode().IsRegular() {
		return coverCandidate{}, false
	}
	version := digest(fmt.Sprintf("%s/%s/%d/%d", bucket.MarkerID, rel, info.Size(), info.ModTime().UnixNano()))
	return coverCandidate{rel: rel, version: version}, true
}

func (s *Service) coverSource(f sourceFile, picture int, nfo musicNFO, folder coverCandidate) (coverSource, bool) {
	if c, ok := nfoCoverCandidate(f.bucket, f.row.Path, nfo); ok {
		if p, err := safePath(f.bucket.Location, c.rel); err == nil {
			return coverSource{kind: "file", rel: c.rel, path: p, version: c.version}, true
		}
	}
	if picture >= 0 {
		return coverSource{
			kind:    "embedded",
			picture: picture,
			version: digest(fmt.Sprintf("%s/embedded/%d", f.version, picture)),
		}, true
	}
	if folder.rel != "" {
		if p, err := safePath(f.bucket.Location, folder.rel); err == nil {
			return coverSource{kind: "file", rel: folder.rel, path: p, version: folder.version}, true
		}
	}
	return coverSource{}, false
}

func coverMIME(filePath string) (string, os.FileInfo, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, os.ErrNotExist
	}
	file, err := os.Open(filePath)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	prefix := make([]byte, 512)
	n, _ := file.Read(prefix)
	mime := http.DetectContentType(prefix[:n])
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return "", nil, os.ErrNotExist
	}
	return mime, info, nil
}

func copyCoverFile(ctx context.Context, source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return out.Sync()
		}
		if readErr != nil {
			return readErr
		}
	}
}

func (s *Service) ensureCoverCache(ctx context.Context, f sourceFile, source coverSource) error {
	key := digest(fmt.Sprintf("music-cover-v2:%s:%s:%s:%d", source.kind, source.version, source.rel, source.picture))
	target := filepath.Join(s.cache.dir, key+".media")
	if cached, err := s.store.CoverCache(f.row.ID); err == nil &&
		cached.CacheKey == key && cached.SourceVersion == source.version {
		if _, statErr := os.Stat(target); statErr == nil {
			return nil
		}
	}
	mime := "image/jpeg"
	if source.kind == "file" {
		var info os.FileInfo
		var err error
		mime, info, err = coverMIME(source.path)
		if err != nil {
			return err
		}
		coverFile := sourceFile{bucket: f.bucket, path: source.path, info: info, version: source.version}
		if err = s.cache.generateTarget(ctx, coverFile, target, func(ctx context.Context, tmp string) error {
			return copyCoverFile(ctx, source.path, tmp)
		}); err != nil {
			return err
		}
	} else {
		if err := s.cache.generateTarget(ctx, f, target, func(ctx context.Context, tmp string) error {
			args := append([]string{"-v", "error", "-xerror", "-nostdin", "-y"}, mediaInput(f.path)...)
			args = append(args, "-map", fmt.Sprintf("0:%d", source.picture), "-frames:v", "1", "-vf", "scale=600:600:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-f", "image2", tmp)
			return runMedia(ctx, "ffmpeg", args, nil)
		}); err != nil {
			return err
		}
	}
	return s.store.SetCoverCache(f.row.ID, db.MusicCoverCache{
		CacheKey: key, SourceVersion: source.version, MIME: mime,
	})
}

func (s *Service) warmCover(ctx context.Context, f sourceFile, picture int, nfo musicNFO, folder coverCandidate) error {
	source, ok := s.coverSource(f, picture, nfo, folder)
	if !ok {
		return s.store.ClearCoverCache(f.row.ID)
	}
	return s.ensureCoverCache(ctx, f, source)
}

func (s *Service) warmScanCover(ctx context.Context, f sourceFile, picture int, nfo musicNFO, folder coverCandidate, warmed map[string]warmedCover) {
	source, ok := s.coverSource(f, picture, nfo, folder)
	if !ok {
		_ = s.store.ClearCoverCache(f.row.ID)
		return
	}
	key := fmt.Sprintf("%d:%s", f.row.BucketID, path.Dir(f.row.Path))
	if previous, found := warmed[key]; found {
		if source.kind == "file" && previous.source.kind == "file" &&
			source.rel == previous.source.rel && source.version == previous.source.version {
			_ = s.store.SetCoverCache(f.row.ID, previous.row)
			return
		}
		if source.kind == "embedded" {
			if current, err := s.store.CoverCache(f.row.ID); err == nil && current.SourceVersion == source.version {
				return
			}
			_ = s.store.ClearCoverCache(f.row.ID)
			return
		}
	}
	if err := s.ensureCoverCache(ctx, f, source); err != nil {
		_ = s.store.ClearCoverCache(f.row.ID)
		return
	}
	row, err := s.store.CoverCache(f.row.ID)
	if err == nil {
		warmed[key] = warmedCover{source: source, row: row}
	}
}
