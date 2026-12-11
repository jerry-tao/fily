package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

var ErrOffline = errors.New("媒体来源离线或目录身份已变化")
var ErrOverlap = errors.New("与已有媒体来源重叠")

type Service struct {
	db                 *sql.DB
	buckets            db.Database
	requestBucketIndex func(int) error
	configMu           sync.Mutex
	posterSlots        chan struct{}
	mu                 sync.Mutex
	// A nil set requests the whole source. Otherwise rescan these top-level folders.
	snapshots map[int]directorySnapshot
	pending   map[int]map[string]bool
	wake      chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}
}

func New(root string, buckets db.Database, requestBucketIndex func(int) error) (*Service, error) {
	catalog, err := openCatalog(root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		db: catalog, buckets: buckets, requestBucketIndex: requestBucketIndex,
		snapshots: make(map[int]directorySnapshot), pending: make(map[int]map[string]bool),
		posterSlots: make(chan struct{}, 2), wake: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}),
	}
	go s.work(ctx)
	return s, nil
}
func (s *Service) Close() error { s.cancel(); <-s.done; return s.db.Close() }

func within(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && filepath.IsLocal(rel)
}
func (s *Service) location(src Source) (string, error) {
	if src.BucketID == 0 {
		return filepath.Clean(src.Path), nil
	}
	bucket, err := s.buckets.GetBucket(src.BucketID)
	if err != nil {
		return "", err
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
	root, id, err := inspectRoot(loc)
	if err != nil {
		return "", fmt.Errorf("%w：%v", ErrOffline, err)
	}
	if id != src.identity {
		return "", ErrOffline
	}
	return root, nil
}
func (s *Service) Add(src Source) (int, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	src.Name = strings.TrimSpace(src.Name)
	if src.Name == "" || (src.Kind != "movie" && src.Kind != "show") {
		return 0, errors.New("需要来源名称和有效的内容类型")
	}
	if src.BucketID == 0 {
		if !filepath.IsAbs(src.Path) {
			return 0, errors.New("请选择已挂载的绝对路径")
		}
	} else {
		src.Path = filepath.ToSlash(filepath.Clean(filepath.FromSlash(src.Path)))
		if !filepath.IsLocal(filepath.FromSlash(src.Path)) {
			return 0, errors.New("需要桶内的相对路径")
		}
	}
	loc, err := s.location(src)
	if err != nil {
		return 0, err
	}
	root, identity, err := inspectRoot(loc)
	if err != nil {
		return 0, err
	}
	if src.BucketID == 0 {
		src.Path = root
	}
	existing, err := s.Sources()
	if err != nil {
		return 0, err
	}
	for _, other := range existing {
		old, err := s.location(other)
		if identity == other.identity || (err == nil && (within(old, root) || within(root, old))) {
			return 0, fmt.Errorf("%w：%s", ErrOverlap, other.Name)
		}
	}
	result, err := s.db.Exec("INSERT INTO sources(name,kind,bucket,path,identity) VALUES(?,?,?,?,?)", src.Name, src.Kind, src.BucketID, src.Path, identity)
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

// Called after a successful bucket index. Include removal events, whose rows are already gone.
func (s *Service) BucketChanged(bucket int, paths fs.PathChanges) {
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
func (s *Service) enqueueAll() {
	all, err := s.Sources()
	if err != nil {
		log.Error(err)
		return
	}
	for _, src := range all {
		s.queue(src.ID, nil)
	}
}
func (s *Service) work(ctx context.Context) {
	defer close(s.done)
	retries := map[int]bool{}
	retryTicker := time.NewTicker(5 * time.Second)
	defer retryTicker.Stop()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	s.enqueueAll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retryTicker.C:
			for id := range retries {
				s.queue(id, nil)
				delete(retries, id)
			}
		case <-ticker.C:
			s.enqueueAll()
		case <-s.wake:
			s.mu.Lock()
			jobs := s.pending
			s.pending = map[int]map[string]bool{}
			s.mu.Unlock()
			for id, scopes := range jobs {
				if ctx.Err() != nil {
					return
				}
				src, err := s.source(id)
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				if err == nil {
					_, err = s.db.Exec("UPDATE sources SET state='scanning',message='' WHERE id=?", id)
				}
				if err == nil {
					err = s.scan(ctx, src, scopes)
				}
				if err != nil && ctx.Err() == nil {
					state := "error"
					if errors.Is(err, ErrOffline) {
						state = "offline"
					}
					if _, saveErr := s.db.Exec("UPDATE sources SET state=?,message=? WHERE id=?", state, err.Error(), id); saveErr != nil {
						log.Error(saveErr)
					}
					if errors.Is(err, fs.ErrFileChanging) {
						retries[id] = true
					}
				}
			}
		}
	}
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
