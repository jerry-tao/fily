package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/tmdb"
	"github.com/jerry-tao/fily/pkg/scraper/tvmaze"
	"github.com/jerry-tao/fily/pkg/video"
	"net/http"
)

var ErrOffline = errors.New("媒体来源离线或目录身份已变化")
var ErrOverlap = errors.New("与已有媒体来源重叠")

type Service struct {
	dataRoot           string
	db                 *sql.DB
	buckets            db.Database
	requestBucketIndex func(int) error
	configMu           sync.Mutex
	scrapeMu           sync.Mutex
	scrapers           *scraper.Registry
	assrtToken         string
	openSubtitlesKey   string
	subtitleHTTP       *http.Client
	downloadClient     *http.Client
	posterSlots        chan struct{}
	vsOnce             sync.Once
	vs                 *video.Service
	remuxOnce          sync.Once
	remux              *video.RemuxManager
	mu                 sync.Mutex
	// A nil set requests the whole source. Otherwise rescan these top-level folders.
	snapshots map[int]directorySnapshot
	pending   map[int]map[string]bool
	activeID  int
	stopScan  context.CancelFunc
	wake      chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}

	autoScrape   bool
	autoLanguage string
	autoForced   bool
	autoRunning  bool
	autoPace     time.Duration
	autoWake     chan struct{}
	autoDone     chan struct{}
}

func New(root string, buckets db.Database, requestBucketIndex func(int) error, registries ...*scraper.Registry) (*Service, error) {
	catalog, err := openCatalog(root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	var reg *scraper.Registry
	if len(registries) != 0 {
		reg = registries[0]
	}
	if reg == nil {
		reg = scraper.NewRegistry()
		_ = reg.Register(tmdb.New())
		_ = reg.Register(tvmaze.New())
	}
	s := &Service{
		dataRoot: root, db: catalog, buckets: buckets, requestBucketIndex: requestBucketIndex,
		scrapers: reg, subtitleHTTP: scraper.NewHTTPClient(20 * time.Second),
		snapshots: make(map[int]directorySnapshot), pending: make(map[int]map[string]bool),
		posterSlots: make(chan struct{}, 2), wake: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}),
		autoScrape: true, autoLanguage: "zh-CN", autoPace: 300 * time.Millisecond,
		autoWake: make(chan struct{}, 1), autoDone: make(chan struct{}),
	}
	if err := s.SyncBuckets(); err != nil {
		cancel()
		catalog.Close()
		return nil, err
	}
	s.QueueScan()
	go s.work(ctx)
	go s.autoScrapeLoop(ctx)
	return s, nil
}
func (s *Service) Close() error {
	s.cancel()
	<-s.done
	<-s.autoDone
	if s.remux != nil {
		_ = s.remux.Close()
	}
	if s.vs != nil {
		_ = s.vs.Stop()
	}
	return s.db.Close()
}

func within(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && filepath.IsLocal(rel)
}
func (s *Service) location(src Source) (string, error) {
	if src.BucketID == 0 {
		return filepath.Clean(src.Path), nil
	}
	bucket, err := s.buckets.GetBucketConfig(src.BucketID)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(src.identity, "bucket:") && src.identity != "bucket:"+bucket.MarkerID {
		return "", ErrOffline
	}
	if err = fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(bucket.Location)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(src.Path)))
	if err == nil && !within(base, root) {
		return "", errors.New("子目录超出存储桶")
	}
	return root, err
}
func inspectRoot(path string) (string, string, error) {
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	f, err := os.Open(root)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", errors.New("请选择目录")
	}
	identity, err := directoryID(f)
	return root, identity, err
}
func (s *Service) root(src Source) (string, error) {
	loc, err := s.location(src)
	if err != nil {
		return "", fmt.Errorf("%w：%v", ErrOffline, err)
	}
	// Whole buckets follow the verified marker even when the directory moves.
	if src.BucketID > 0 && strings.HasPrefix(src.identity, "bucket:") {
		return loc, nil
	}
	root, id, err := inspectRoot(loc)
	if err != nil {
		return "", fmt.Errorf("%w：%v", ErrOffline, err)
	}
	if id != src.identity {
		return "", ErrOffline
	}
	return root, nil
}

// SyncBuckets also reconciles changes made while the media service was stopped.
func (s *Service) SyncBuckets() error {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	sources, err := s.Sources()
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.BucketID == 0 {
			continue
		}
		bucket, err := s.buckets.GetBucketConfig(src.BucketID)
		if errors.Is(err, sql.ErrNoRows) {
			if err := s.Remove(src.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if src.Path == "." && src.Name != bucket.Name {
			if _, err := s.db.Exec("UPDATE sources SET name=? WHERE id=?", bucket.Name, src.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Add records the selection without opening the bucket or reading its files.
// The worker validates the marker before consuming the published file index.
func (s *Service) Add(src Source) (int, error) {
	if src.BucketID <= 0 || (src.Path != "" && src.Path != ".") {
		return 0, errors.New("请选择已有存储桶作为媒体来源")
	}
	if src.Kind != "movie" && src.Kind != "show" && src.Kind != "mixed" {
		return 0, errors.New("请选择电影、剧集或混合类型")
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	bucket, err := s.buckets.GetBucketConfig(src.BucketID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("存储桶已不存在，请刷新后重试")
	}
	if err != nil {
		return 0, err
	}
	existing, err := s.Sources()
	if err != nil {
		return 0, err
	}
	for _, other := range existing {
		if other.BucketID == bucket.ID {
			if other.Path == "." && src.Kind == other.Kind {
				return other.ID, nil
			}
			return 0, fmt.Errorf("%w：%s", ErrOverlap, other.Name)
		}
		root := other.Path
		if other.BucketID > 0 {
			b, err := s.buckets.GetBucketConfig(other.BucketID)
			if err != nil {
				return 0, err
			}
			root = filepath.Join(b.Location, filepath.FromSlash(other.Path))
		}
		if within(root, bucket.Location) || within(bucket.Location, root) {
			return 0, fmt.Errorf("%w：%s", ErrOverlap, other.Name)
		}
	}
	result, err := s.db.Exec("INSERT INTO sources(name,kind,bucket,path,identity) VALUES(?,?,?,'.',?)",
		bucket.Name, src.Kind, bucket.ID, "bucket:"+bucket.MarkerID)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err == nil {
		s.queue(int(id), nil)
	}
	return int(id), err
}

func (s *Service) Remove(id int) error {
	s.mu.Lock()
	if s.activeID == id && s.stopScan != nil {
		s.stopScan()
	}
	delete(s.snapshots, id)
	delete(s.pending, id)
	s.mu.Unlock()
	res, err := s.db.Exec("DELETE FROM sources WHERE id=?", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if n == 0 && err == nil {
		return sql.ErrNoRows
	}
	return err
}
func (s *Service) queue(id int, scopes map[string]bool) {
	s.mu.Lock()
	old, found := s.pending[id]
	switch {
	case !found || scopes == nil:
		s.pending[id] = scopes
	case old != nil:
		for k := range scopes {
			old[k] = true
		}
	}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *Service) Refresh(id int) error {
	src, err := s.source(id)
	if err != nil {
		return err
	}
	if src.BucketID != 0 && s.requestBucketIndex != nil {
		if err := s.requestBucketIndex(src.BucketID); err != nil {
			return err
		}
	}
	s.queue(id, nil)
	return nil
}

// Rebind an offline standalone source only after the operator identifies its mounted directory.
func (s *Service) Rebind(id int) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	src, err := s.source(id)
	if err != nil {
		return err
	}
	if src.BucketID != 0 || src.State != "offline" {
		return errors.New("只能重新确认已离线的独立来源")
	}
	_, identity, err := inspectRoot(src.Path)
	if err != nil {
		return err
	}
	if _, err = s.db.Exec("UPDATE sources SET identity=?,state='pending',message='' WHERE id=?", identity, id); err != nil {
		return err
	}
	s.queue(id, nil)
	return nil
}

// BucketChanged receives raw watch paths. A directory event can stand for a
// whole subtree, even if the directory name looks like a non-video file.
func (s *Service) BucketChanged(bucket int, paths fs.PathChanges) {
	s.bucketChanged(bucket, paths, false)
}

// BucketFilesChanged receives a complete list of published differences, so
// unrelated files can be skipped even when a parent directory also changed.
func (s *Service) BucketFilesChanged(bucket int, paths fs.PathChanges) {
	s.bucketChanged(bucket, paths, true)
}

func (s *Service) bucketChanged(bucket int, paths fs.PathChanges, complete bool) {
	rows, err := s.db.Query("SELECT id,path FROM sources WHERE bucket=?", bucket)
	if err != nil {
		log.Error(err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var src Source
		if err := rows.Scan(&src.ID, &src.Path); err != nil {
			log.Error(err)
			return
		}
		if paths == nil {
			s.queue(src.ID, nil)
			continue
		}
		scopes := map[string]bool{}
		for p := range paths {
			rel, err := filepath.Rel(filepath.FromSlash(src.Path), filepath.FromSlash(strings.TrimPrefix(p, "/")))
			if err != nil {
				continue
			}
			if within(filepath.FromSlash(p), filepath.FromSlash(src.Path)) {
				scopes = nil
				break
			}
			if !filepath.IsLocal(rel) {
				continue
			}
			if complete {
				name := filepath.Base(rel)
				ext := filepath.Ext(name)
				if !videoFile(name) && !strings.EqualFold(ext, ".nfo") && !imageExt(ext) {
					continue
				}
			}
			first, _, nested := strings.Cut(filepath.ToSlash(rel), "/")
			if !nested {
				scopes = nil
				break
			}
			scopes[first] = true
		}
		if scopes == nil || len(scopes) > 0 {
			s.queue(src.ID, scopes)
		}
	}
	if err := rows.Err(); err != nil {
		log.Error(err)
	}
}

// QueueScan covers both bucket-backed and legacy standalone sources.
func (s *Service) QueueScan() {
	all, err := s.Sources()
	if err != nil {
		log.Error(err)
		return
	}
	for _, src := range all {
		s.queue(src.ID, nil)
	}
}
func (s *Service) ScanActivity() (running, pending int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != 0 {
		running = 1
	}
	return running, len(s.pending)
}

func (s *Service) work(ctx context.Context) {
	defer close(s.done)
	retries := map[int]bool{}
	retryTicker := time.NewTicker(5 * time.Second)
	defer retryTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retryTicker.C:
			for id := range retries {
				s.queue(id, nil)
				delete(retries, id)
			}
		case <-s.wake:
			s.mu.Lock()
			ids := slices.Collect(maps.Keys(s.pending))
			s.mu.Unlock()
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				if errors.Is(s.scanPending(ctx, id), fs.ErrFileChanging) {
					retries[id] = true
				} else {
					delete(retries, id)
				}
			}
		}
	}
}

func (s *Service) scanPending(parent context.Context, id int) error {
	s.mu.Lock()
	scopes, ok := s.pending[id]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	delete(s.pending, id)
	ctx, cancel := context.WithCancel(parent)
	s.activeID, s.stopScan = id, cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.activeID, s.stopScan = 0, nil
		s.mu.Unlock()
	}()

	run := db.NewTaskRun("indexMedia")
	src, err := s.source(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		_, err = s.db.ExecContext(ctx, "UPDATE sources SET state='scanning',message='' WHERE id=?", id)
	}
	if err == nil {
		err = s.scan(ctx, src, scopes, &run)
	}
	if err != nil && ctx.Err() == nil {
		state := "error"
		if errors.Is(err, ErrOffline) {
			state = "offline"
		}
		if _, saveErr := s.db.Exec("UPDATE sources SET state=?,message=? WHERE id=?", state, err.Error(), id); saveErr != nil {
			log.Error(saveErr)
		}
	}
	if err != nil {
		run.Status = db.TaskFailed
		reason := err.Error()
		if ctx.Err() != nil {
			run.Status, reason = db.TaskCanceled, "已取消"
		} else if errors.Is(err, fs.ErrFileChanging) {
			run.Status, reason = db.TaskDeferred, fs.ErrFileChanging.Error()
		}
		if filepath.IsAbs(src.Path) {
			reason = strings.ReplaceAll(reason, src.Path, src.Name)
		}
		run.Summary = fmt.Sprintf("「%s」：%s", src.Name, reason)
	}
	s.buckets.FinishTask(run, "")
	return err
}

// Only expose stored, regular files inside the registered root. Recheck the path
// against the opened handle so a concurrent rename cannot redirect a read.
func openRelative(root, rel string) (*os.File, error) {
	local, err := filepath.Localize(rel)
	if err != nil || !filepath.IsLocal(local) || local == "." {
		return nil, os.ErrNotExist
	}
	name := filepath.Join(root, local)
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	if !within(root, resolved) {
		return nil, os.ErrPermission
	}
	observed, err := os.Lstat(resolved)
	if err != nil {
		return nil, err
	}
	if !observed.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	f, err := fs.OpenFileVersion(resolved, observed)
	if err != nil {
		return nil, err
	}
	check, err := filepath.EvalSymlinks(name)
	if err == nil && within(root, check) {
		info, err := os.Stat(check)
		if err == nil && os.SameFile(observed, info) {
			return f, nil
		}
	}
	f.Close()
	return nil, os.ErrPermission
}
func (s *Service) Open(id, role string) (*os.File, error) {
	item, err := s.item(id)
	if err != nil {
		return nil, err
	}
	src, err := s.source(item.SourceID)
	if err != nil {
		return nil, err
	}
	root, err := s.root(src)
	if err != nil {
		return nil, err
	}
	var rel string
	switch role {
	case "poster":
		rel = item.Poster
	case "backdrop":
		rel = item.Backdrop
	case "file", "download":
		if item.Kind == "movie" || item.Kind == "episode" {
			rel = item.Path
		}
	}
	if rel == "" {
		return nil, os.ErrNotExist
	}
	file, err := openRelative(root, rel)
	if err != nil {
		return nil, err
	}
	if _, err = s.root(src); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
