package fily

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/http"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
)

const (
	indexJobName   = "indexBucket"
	indexPathsTask = "indexPaths"
	syncJobName    = "syncBucket"
)

// All fields are protected by Service.bucketMu. A worker finishes an in-flight
// operation before taking pending work from the latest configuration.
type bucketWorker struct {
	retrySync                 *time.Timer
	cancelWatch               context.CancelFunc
	watchReady                <-chan struct{}
	checkWatch                chan<- struct{}
	paths                     fs.PathChanges
	name                      string
	config                    synced.Config
	syncer                    *synced.Service
	indexPending, syncPending bool
	offline, sourceMoved      bool
	running                   bool
	activeTask                string
}

func (s *Service) handleBucketReload() {
	if err := s.reloadBuckets(); err != nil {
		log.Error("reload bucket configuration: ", err)
	}
}

func (s *Service) reloadBuckets() error {
	// Serialize the read as well as the update. Concurrent notifications can
	// arrive in a different order from the database commits.
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	if s.buckets == nil {
		return nil
	}
	general, err := settings.Get("General")
	if err != nil {
		return err
	}
	s.hashAllFiles.Store(general.Bool("hash_all_files"))
	audit.SetEnabled(general.Bool("audit_log"))
	syncSettings, err := settings.Get("Sync")
	if err != nil {
		return err
	}
	buckets, err := db.ListBucketConfigsLookup(s.db)
	if err != nil {
		return err
	}

	active := make(map[int]bool, len(buckets))
	var bucketErr error
	key := syncSettings.String("key")
	for _, b := range buckets {
		if err := s.configureBucket(b, key); err != nil {
			bucketErr = errors.Join(bucketErr, fmt.Errorf("bucket %q: %w", b.Name, err))
			if errors.Is(err, fs.ErrPathNotAllowed) {
				continue
			}
		}
		active[b.ID] = true
	}
	for id := range s.buckets {
		if !active[id] {
			s.buckets[id].cancelWatch()
			s.buckets[id].stopSyncRetry()
			delete(s.buckets, id)
			if s.music != nil {
				s.music.RemoveBucket(id)
			}
		}
	}

	indexSpec := general.String("default_check_interval")
	syncSpec := syncSettings.String("sync_interval")
	if indexSpec == "" {
		syncSpec = ""
	}
	indexErr := s.setBucketSchedule(indexJobName, &s.indexSpec, indexSpec, true)
	syncErr := s.setBucketSchedule(syncJobName, &s.syncSpec, syncSpec, false)
	return errors.Join(bucketErr, indexErr, syncErr, s.setDuplicateSchedule())
}

// Called with bucketMu held.
func (s *Service) configureBucket(b *db.Bucket, key string) error {
	if s.policy != nil {
		if _, err := s.policy.CheckPath(b.Location); err != nil {
			return err
		}
	}
	id := b.MarkerID
	cfg := synced.Config{MarkerID: &id, Location: b.Location, Encrypt: synced.EncryptConfig{Key: key}}
	for _, backup := range b.Backups {
		if backup == nil || backup.Location == "" {
			return errors.New("missing backup location")
		}
		if s.policy != nil {
			if _, err := s.policy.CheckPath(backup.Location); err != nil {
				return err
			}
		}
		if backup.Encrypted && key == "" {
			continue
		}
		cfg.Target = append(cfg.Target, synced.Target{
			Location:   backup.Location,
			Encrypted:  backup.Encrypted,
			Compressed: backup.Compressed,
			Version:    backup.Version,
		})
	}
	w := s.buckets[b.ID]
	if w == nil {
		w = &bucketWorker{}
	}
	sourceChanged := w.config.Location != cfg.Location || w.config.MarkerID == nil || *w.config.MarkerID != id
	moved := sourceChanged && w.config.MarkerID != nil
	indexChanged := w.name != b.Name || sourceChanged
	backupChanged := sourceChanged || w.config.Encrypt != cfg.Encrypt || !slices.Equal(w.config.Target, cfg.Target)
	if !indexChanged && !backupChanged {
		return nil
	}
	var syncer *synced.Service
	if len(cfg.Target) > 0 {
		var err error
		syncer, err = synced.NewService(&cfg)
		if err != nil {
			return err
		}
	}
	w.syncPending = w.syncPending || w.retrySync != nil
	w.stopSyncRetry()
	w.name, w.config, w.syncer = b.Name, cfg, syncer
	w.sourceMoved = w.sourceMoved || moved
	w.indexPending = w.indexPending || indexChanged
	w.syncPending = syncer != nil && (w.syncPending || backupChanged)
	s.buckets[b.ID] = w
	if sourceChanged {
		s.startBucketWatch(b.ID, w)
	}
	s.startBucketWorker(b.ID, w)
	return nil
}

// All buckets use the same two configured intervals. Resolve the active buckets
// at each tick so a rename or deletion never leaves a scheduled closure behind.
func (s *Service) setBucketSchedule(name string, current *string, spec string, index bool) error {
	if *current == spec {
		return nil
	}
	if spec == "" {
		cron.RemoveTask(name)
	} else {
		err := cron.UpdateTask(&cron.Job{Name: name, Spec: spec, Task: func(log.Logger) { s.queueScheduledBuckets(index) }})
		if err != nil {
			return err
		}
	}
	*current = spec
	return nil
}

func (s *Service) queueScheduledBuckets(index bool) {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	for id, w := range s.buckets {
		if index {
			w.indexPending = true
		} else {
			w.syncPending = w.syncer != nil
		}
		s.startBucketWorker(id, w)
	}
}

// A manual scan must cover the whole bucket even if a file event is being processed.
func (s *Service) queueBucketTask(id int, scan bool) error {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	w := s.buckets[id]
	if w == nil {
		return http.NewHTTPError(409, 409, "存储桶配置已变更，请刷新后重试。")
	}
	if scan {
		if w.activeTask == indexJobName {
			return nil
		}
		w.indexPending = true
	} else {
		if w.syncer == nil {
			return http.NewHTTPError(409, 409, "没有可用的备份目标，请检查存储桶的备份配置。")
		}
		if w.activeTask == syncJobName {
			return nil
		}
		w.stopSyncRetry()
		w.syncPending = true
	}
	s.startBucketWorker(id, w)
	return nil
}

func (s *Service) startBucketWorker(id int, w *bucketWorker) {
	if w.running || (!w.indexPending && !w.syncPending && len(w.paths) == 0) {
		return
	}
	w.running = true
	s.workers.Add(1)
	go s.runBucket(id, w)
}

func (s *Service) runBucket(id int, w *bucketWorker) {
	defer s.workers.Done()
	lastWasIndex := false
	for {
		s.bucketMu.Lock()
		if s.buckets[id] != w || (!w.indexPending && !w.syncPending && len(w.paths) == 0) {
			w.running = false
			w.activeTask = ""
			s.bucketMu.Unlock()
			return
		}
		name, syncer, targets := w.name, w.syncer, len(w.config.Target)
		full := w.indexPending
		watchReady := w.watchReady
		checkWatch := w.checkWatch
		source := db.Bucket{ID: id, Name: name, Location: w.config.Location, MarkerID: *w.config.MarkerID}
		var changes fs.PathChanges
		index := (full || len(w.paths) > 0) && (!w.syncPending || !lastWasIndex)
		encrypted := !index && slices.ContainsFunc(w.config.Target, func(t synced.Target) bool { return t.Encrypted })
		if encrypted {
			s.activeEncryptedSyncs.Add(1)
		}
		if index {
			w.activeTask = indexPathsTask
			if full {
				w.activeTask = indexJobName
			}
			w.indexPending = false
			// A real write can preserve size and mtime, or already have been
			// published by a transfer. A full walk cannot replace those events.
			if !full {
				changes, w.paths = w.paths, nil
			}
		} else {
			w.activeTask = syncJobName
			w.syncPending = false
			w.stopSyncRetry()
		}
		s.bucketMu.Unlock()
		lastWasIndex = index

		var retry []string
		if index && !full {
			var indexed []string
			var err error
			run := db.NewTaskRun(indexJobName)
			indexed, retry, err = fs.IndexBucketPaths(s.db, &source, changes, s.hashAllFiles.Load())
			run.Summary = fmt.Sprintf("「%s」增量索引了 %d 个文件。", name, len(indexed))
			if err != nil {
				run.Status = db.TaskFailed
				run.Summary = fmt.Sprintf("「%s」：%s", name, source.IndexIssue("", err.Error()).Reason)
				log.Warnf("index changed paths in %s: %v", name, err)
			} else if len(retry) > 0 {
				run.Status = db.TaskDeferred
				run.Summary = fmt.Sprintf("「%s」：%v", name, fs.DeferredPaths(retry))
			}
			s.db.FinishTask(run, "")
			if s.media != nil && err == nil {
				s.media.BucketChanged(id, changes)
			}
			if err == nil || len(indexed) > 0 {
				s.publishPaths(&source, indexed, changes)
			}
		} else if index {
			<-watchReady
			select {
			case checkWatch <- struct{}{}:
			default:
			}
			retry = s.indexFullBucket(&source, w, watchReady)
		} else {
			run := db.NewTaskRun(syncJobName)
			err := syncer.SyncBucket(s.db, id)
			switch {
			case err == nil:
				run.Summary = fmt.Sprintf("「%s」已同步到 %d 个备份目标。", name, targets)
				s.db.FinishTask(run, "备份同步完成")
			case errors.Is(err, fs.ErrFileChanging):
				s.retryBusyBackup(id, w, syncer)
				run.Status = db.TaskDeferred
				run.Summary = fmt.Sprintf("「%s」：%v", name, fs.ErrFileChanging)
				s.db.FinishTask(run, "")
			default:
				log.Error("sync bucket ", name, ": ", err)
				run.Status = db.TaskFailed
				run.Summary = fmt.Sprintf("「%s」：%v", name, err)
				s.db.FinishTask(run, "备份同步失败")
			}
		}
		if len(retry) > 0 {
			s.bucketMu.Lock()
			if s.buckets[id] == w && w.watchReady == watchReady {
				if w.paths == nil {
					w.paths = make(fs.PathChanges)
				}
				for _, p := range retry {
					key := strings.TrimPrefix(p, "/")
					w.paths[key] = w.paths[key] || changes[key]
				}
			}
			s.bucketMu.Unlock()
		}
		if encrypted {
			s.activeEncryptedSyncs.Add(-1)
		}
	}
}

// File events and differences found during a scheduled walk share the same
// scoped refresh. Removed companions have no row in indexed.
func (s *Service) publishPaths(source *db.Bucket, indexed []string, changes fs.PathChanges) {
	if len(changes) == 0 {
		return
	}
	if s.music != nil {
		s.music.BucketChanged(source.ID, indexed, changes)
	}
	if s.photos != nil {
		for rel, removed := range changes {
			if removed {
				indexed = append(indexed, "/"+rel)
			}
		}
		if len(indexed) > 0 {
			s.photos.ScanPaths(source, indexed)
		}
	}
}

func (s *Service) indexFullBucket(source *db.Bucket, w *bucketWorker, watchReady <-chan struct{}) []string {
	id, name := source.ID, source.Name
	run := db.NewTaskRun(indexJobName)
	changes, err := s.fs.IndexBucketChanges(name)
	var deferred fs.DeferredPaths
	var partial fs.IndexFailures
	busy := errors.As(err, &deferred)
	failedEntries := errors.As(err, &partial)
	// Availability is part of the library state. Refresh on a transition,
	// including a remount with identical files, but not on each offline retry.
	offline := errors.Is(err, fs.ErrBucketOffline)
	s.bucketMu.Lock()
	current := s.buckets[id] == w && w.watchReady == watchReady
	if current && (err == nil || busy || failedEntries || offline) {
		changes.Full = changes.Full || w.offline != offline || w.sourceMoved
		w.offline, w.sourceMoved = offline, false
	}
	s.bucketMu.Unlock()
	if current && changes.Full {
		if s.media != nil {
			s.media.BucketChanged(id, nil)
		}
		if s.music != nil {
			s.music.BucketChanged(id, nil, nil)
		}
		if s.photos != nil && !offline {
			s.photos.QueueBucket(id)
		}
	} else if current && len(changes.Paths) > 0 {
		if s.media != nil {
			s.media.BucketFilesChanged(id, changes.Paths)
		}
		var indexed []string
		for rel, removed := range changes.Paths {
			if !removed {
				indexed = append(indexed, "/"+rel)
			}
		}
		s.publishPaths(source, indexed, changes.Paths)
	}
	switch {
	case err == nil:
		run.Summary = fmt.Sprintf("已更新「%s」的文件索引。", name)
		s.db.FinishTask(run, "存储桶索引完成")
	case busy && !failedEntries:
		run.Status = db.TaskDeferred
		run.Summary = fmt.Sprintf("「%s」：%v", name, err)
		s.db.FinishTask(run, "")
	default:
		log.Error("index bucket ", name, ": ", err)
		var issues fs.IndexIssues
		if !errors.As(err, &issues) {
			issues = fs.IndexIssues{{BucketID: id, Bucket: name, Reason: err.Error()}}
		}
		run.Status = db.TaskFailed
		if failedEntries {
			run.Status = db.TaskWarning
		}
		run.Summary = fmt.Sprintf("「%s」：%v", name, err)
		s.db.FinishTask(run, "存储桶索引有错误", issues...)
	}
	return deferred
}

// Called with bucketMu held. A newly scheduled sync supersedes a delayed attempt.
func (w *bucketWorker) stopSyncRetry() {
	if w.retrySync != nil {
		w.retrySync.Stop()
		w.retrySync = nil
	}
}

func (s *Service) retryBusyBackup(id int, w *bucketWorker, syncer *synced.Service) {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	if s.buckets[id] != w || w.syncer != syncer || w.syncPending {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(30*time.Second, func() {
		s.bucketMu.Lock()
		defer s.bucketMu.Unlock()
		if w.retrySync != timer {
			return
		}
		w.retrySync = nil
		w.syncPending = true
		s.startBucketWorker(id, w)
	})
	w.retrySync = timer
}

func (s *Service) stopBucketJobs() {
	s.bucketMu.Lock()
	for _, w := range s.buckets {
		w.cancelWatch()
		w.stopSyncRetry()
	}
	s.buckets = nil
	cron.RemoveTask(indexJobName)
	cron.RemoveTask("indexMedia")
	cron.RemoveTask("indexPhoto")
	cron.RemoveTask(syncJobName)
	cron.RemoveTask(duplicateJobName)
	s.bucketMu.Unlock()
	s.workers.Wait()
	s.watchers.Wait()
}

func (s *Service) bucketIndexing(id int) bool {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	w := s.buckets[id]
	return w != nil && (w.indexPending || w.activeTask == indexJobName)
}

func (s *Service) bucketActivity() (index, syncTask http.BackgroundTask) {
	index.Name, syncTask.Name = indexJobName, syncJobName
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	for _, w := range s.buckets {
		switch w.activeTask {
		case index.Name, indexPathsTask:
			index.Running++
		case syncTask.Name:
			syncTask.Running++
		}
		if w.indexPending || len(w.paths) > 0 {
			index.Pending++
		}
		if w.syncPending || w.retrySync != nil {
			syncTask.Pending++
		}
	}
	return index, syncTask
}
