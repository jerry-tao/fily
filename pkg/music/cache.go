package music

import (
	"context"
	"errors"
	"fmt"
	"github.com/jerry-tao/fily/pkg/fs"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type mediaCache struct {
	dir     string
	mu      sync.Mutex
	readers map[string]int
	jobs    map[string]*cacheJob
	budget  int64
	slots   chan struct{}
}

func newCache(dir string) *mediaCache {
	return &mediaCache{dir: dir, jobs: map[string]*cacheJob{}, budget: 4 << 30, readers: map[string]int{}, slots: make(chan struct{}, 2)}
}
func (c *mediaCache) name(f sourceFile, mode string) string {
	return filepath.Join(c.dir, digest("music-v1:"+f.version+":"+mode)+".media")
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
	target := c.name(f, mode)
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
	now, err := resolveFile(f.bucket, f.row)
	if err != nil || now.version != f.version {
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
	f, err := s.file(id)
	if err != nil {
		return Preparation{}, err
	}
	if version != f.version {
		return Preparation{}, errors.New("源文件已更新")
	}
	c := s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	job := c.jobs[c.name(f, mode)]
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

func (s *Service) Prepare(ctx context.Context, id int, version, mode string) (Audio, error) {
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
	err = s.cache.generate(ctx, f, mode, func(ctx context.Context, tmp string) error {
		args := append([]string{"-v", "error", "-xerror", "-nostdin", "-y"}, mediaInput(f.path)...)
		args = append(args, "-map", fmt.Sprintf("0:%d", m.Index), "-map_metadata", "-1", "-map_chapters", "-1")
		switch mode {
		case "flac":
			if m.Bits == 32 {
				args = append(args, "-strict", "experimental")
			}
			args = append(args, "-c:a", "flac", "-bits_per_raw_sample", strconv.Itoa(m.Bits), "-f", "flac")
		case "copy":
			mux := map[string]string{"flac": "flac", "aac": "mp4", "alac": "mp4", "mp3": "mp3", "opus": "ogg", "vorbis": "ogg"}[m.Codec]
			args = append(args, "-c:a", "copy", "-f", mux)
		case "aac", "mp3":
			codec, mux := "aac", "mp4"
			if mode == "mp3" {
				codec, mux = "libmp3lame", "mp3"
			}
			args = append(args, "-c:a", codec, "-ar", strconv.Itoa(opt.Rate), "-ac", strconv.Itoa(opt.Channels), "-b:a", "256k", "-f", mux)
		}
		progress := &progressWriter{duration: m.Duration, report: func(percent int) {
			c := s.cache
			c.mu.Lock()
			defer c.mu.Unlock()
			if job := c.jobs[c.name(f, mode)]; job != nil && ctx.Err() == nil {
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
	got, err := probe(ctx, s.cache.name(f, mode))
	return got.Audio, err
}
func (s *Service) ServeAudio(w http.ResponseWriter, r *http.Request, id int, version, mode string) error {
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
		return s.cache.serve(w, r, s.cache.name(f, mode), f.row.Name, mime, f.info.ModTime())
	}
	return errors.New("播放格式无效")
}
func (s *Service) Cover(w http.ResponseWriter, r *http.Request, id int) error {
	f, err := s.file(id)
	if err != nil {
		return err
	}
	m, err := s.inspect(r.Context(), f)
	if err != nil {
		return err
	}
	if m.Picture < 0 {
		for _, name := range []string{"cover.jpg", "folder.jpg"} {
			p, e := safePath(f.bucket.Location, filepath.Join(filepath.Dir(f.row.Path), name))
			if e != nil {
				continue
			}
			file, e := os.Open(p)
			if e != nil {
				continue
			}
			defer file.Close()
			prefix := make([]byte, 512)
			n, _ := file.Read(prefix)
			if http.DetectContentType(prefix[:n]) != "image/jpeg" {
				continue
			}
			if _, e = file.Seek(0, io.SeekStart); e != nil {
				return e
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, e = io.Copy(w, file)
			return e
		}
		return os.ErrNotExist
	}
	err = s.cache.generate(r.Context(), f, "cover", func(ctx context.Context, tmp string) error {
		args := append([]string{"-v", "error", "-xerror", "-nostdin", "-y"}, mediaInput(f.path)...)
		args = append(args, "-map", fmt.Sprintf("0:%d", m.Picture), "-frames:v", "1", "-vf", "scale=600:600:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-f", "image2", tmp)
		return runMedia(ctx, "ffmpeg", args, nil)
	})
	if err != nil {
		return err
	}
	return s.cache.serve(w, r, s.cache.name(f, "cover"), "cover.jpg", "image/jpeg", f.info.ModTime())
}
