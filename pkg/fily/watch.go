package fily

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

// Start before the initial index. Reconnects always reconcile the gap.
// The caller holds bucketMu; callbacks from superseded configurations are ignored.
func (s *Service) startBucketWatch(id int, w *bucketWorker) {
	if w.cancelWatch != nil {
		w.cancelWatch()
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	check := make(chan struct{}, 1)
	w.checkWatch = check
	w.cancelWatch, w.watchReady, w.paths = cancel, ready, nil
	location, marker := w.config.Location, *w.config.MarkerID
	queue := func(paths fs.PathChanges) {
		s.bucketMu.Lock()
		defer s.bucketMu.Unlock()
		if ctx.Err() != nil || s.buckets[id] != w {
			return
		}
		if paths == nil {
			w.indexPending = true
		} else {
			if w.paths == nil {
				w.paths = make(fs.PathChanges)
			}
			for p, removed := range paths {
				w.paths[p] = w.paths[p] || removed
			}
		}
		s.startBucketWorker(id, w)
	}
	s.watchers.Add(1)
	go func() {
		defer s.watchers.Done()
		first := true
		retry := 2 * time.Second
		initialReady := sync.OnceFunc(func() { close(ready) })
		defer initialReady()
		for ctx.Err() == nil {
			attached := false
			err := watchDirectory(ctx, location, marker, check, func() {
				attached = true
				if !first {
					queue(nil)
				}
				initialReady()
			}, queue)
			initialReady()
			if ctx.Err() != nil {
				return
			}
			if attached {
				retry = 2 * time.Second
				queue(nil)
			}
			log.Warnf("file watch %s: %v; retrying in %s", location, err, retry)
			first = false
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
				retry = min(retry*2, 5*time.Minute)
			}
		}
	}()
}

type watchSource struct {
	events <-chan fsnotify.Event
	errors <-chan error
	close  func()
	perDir *fsnotify.Watcher // nil when the OS watches the entire subtree
}

func watchDirectory(ctx context.Context, location, marker string, check <-chan struct{}, ready func(), queue func(fs.PathChanges)) error {
	if err := fs.CheckBucketMarker(location, marker); err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(location)
	if err != nil {
		return err
	}
	identity, err := os.Stat(root)
	if err != nil {
		return err
	}
	watcher, err := newWatchSource(root)
	if err != nil {
		return err
	}
	// Keep draining even while registering a directory tree or closing it.
	var mu sync.Mutex
	type pendingEvent struct {
		op   fsnotify.Op
		last time.Time
	}
	const debounce = 200 * time.Millisecond
	batch := make(map[string]pendingEvent)
	wake := make(chan struct{}, 1)
	fail := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		events, errs := watcher.events, watcher.errors
		for events != nil || errs != nil {
			select {
			case e, ok := <-events:
				if !ok {
					events = nil
					continue
				}
				mu.Lock()
				batch[e.Name] = pendingEvent{op: batch[e.Name].op | e.Op, last: time.Now()}
				mu.Unlock()
				select {
				case wake <- struct{}{}:
				default:
				}
			case err, ok := <-errs:
				if !ok {
					errs = nil
					continue
				}
				select {
				case fail <- err:
				default:
				}
			}
		}
	}()
	defer func() { watcher.close(); <-done }()
	dirs := make(map[string]bool)
	addTree := func(start string) error {
		if watcher.perDir == nil {
			return nil
		}
		return filepath.WalkDir(start, func(name string, e os.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if os.IsNotExist(err) && name != root {
				return nil
			}
			if err != nil || !e.IsDir() {
				return err
			}
			rel, err := filepath.Rel(root, name)
			if err != nil {
				return err
			}
			if name != root && (fs.IsHidden(name) || fs.IsBucketStagingPath(rel) || fs.IsBucketMarker(root, name)) {
				return filepath.SkipDir
			}
			if !dirs[name] {
				if err := watcher.perDir.Add(name); err != nil {
					return err
				}
				dirs[name] = true
			}
			return nil
		})
	}
	if err := addTree(root); err != nil {
		return err
	}
	// A mount can be replaced without a notification on the old handle.
	// Verify it when the bucket is already being accessed, never on an idle timer.
	checkRoot := func() error {
		info, err := os.Stat(location)
		if err != nil || !os.SameFile(identity, info) {
			return fmt.Errorf("bucket root changed: %s", location)
		}
		return nil
	}
	ready()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("file watcher closed")
		case err := <-fail:
			return err
		case <-check:
			if err := checkRoot(); err != nil {
				return err
			}
			if err := fs.CheckBucketMarker(location, marker); err != nil {
				return err
			}
		case <-wake:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(debounce):
			}
			mu.Lock()
			events := make(map[string]fsnotify.Op)
			for name, e := range batch {
				if time.Since(e.last) >= debounce {
					events[name] = e.op
					delete(batch, name)
				}
			}
			if len(batch) > 0 {
				select {
				case wake <- struct{}{}:
				default:
				}
			}
			mu.Unlock()
			if err := checkRoot(); err != nil {
				return err
			}
			paths := make(fs.PathChanges)
			// Retire old watch paths before attaching new ones.
			for name, op := range events {
				if !dirs[name] || op&(fsnotify.Rename|fsnotify.Remove) == 0 {
					continue
				}
				if name == root {
					return fs.ErrBucketOffline
				}
				for dir := range dirs {
					if dir == name || strings.HasPrefix(dir, name+string(os.PathSeparator)) {
						_ = watcher.perDir.Remove(dir)
						delete(dirs, dir)
					}
				}
			}
			for name, op := range events {
				rel, err := filepath.Rel(root, name)
				if err != nil || !filepath.IsLocal(rel) || fs.IsBucketStagingPath(rel) || rel == "." || audit.IsOutput(name) {
					continue
				}
				removed := op&(fsnotify.Remove|fsnotify.Rename) != 0
				if fs.IsBucketMarker(root, name) {
					if err := fs.CheckBucketMarker(location, marker); err != nil {
						return err
					}
					continue
				}
				if op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove|fsnotify.Chmod) == 0 {
					continue
				}
				info, err := os.Lstat(name)
				if err == nil && info.IsDir() {
					if (watcher.perDir == nil || dirs[name]) && !removed && op&fsnotify.Create == 0 {
						continue
					}
					// Add only the destination spelling. A tombstone alone does
					// not announce a new directory on a case-insensitive disk.
					if removed && !op.Has(fsnotify.Create) {
						paths[filepath.ToSlash(rel)] = true
						continue
					}
					if err := addTree(name); err != nil {
						return err
					}
				}
				paths[filepath.ToSlash(rel)] = removed
			}
			if len(paths) > 0 {
				queue(paths)
			}
		}
	}
}
