package music

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

const ScanTask = "indexMusic"

type scanReport struct {
	name     string
	offline  bool
	checked  int
	warnings []db.NotificationDetail
}

// One worker services all sources. A nil directory set requests a full bucket.
type scanQueue struct {
	reload  sync.Mutex
	mu      sync.Mutex
	reports map[int]scanReport // keys are the selected buckets
	pending map[int]map[string]bool
	running int
	cancel  context.CancelFunc
	wake    chan struct{}
	stop    context.CancelFunc
	done    chan struct{}
}

func newScanQueue() *scanQueue {
	return &scanQueue{
		reports: make(map[int]scanReport), pending: make(map[int]map[string]bool),
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
}

func (s *Service) Start() error {
	if err := s.QueueScan(); err != nil {
		return err
	}
	if err := cron.UpdateTask(&cron.Job{
		Name: ScanTask, Spec: cron.Midnight, LogLevel: -1,
		Task: func(log.Logger) {
			if err := s.QueueScan(); err != nil {
				log.Error("queue music index: ", err)
			}
		},
	}); err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
	s.scans.stop = stop
	go s.runScans(ctx)
	go s.autoScrapeLoop(ctx)
	return nil
}

func (s *Service) Close() {
	cron.RemoveTask(ScanTask)
	s.scans.stop()
	<-s.scans.done
	<-s.autoDone
}

func (s *Service) QueueScan() error { return s.syncSources(0) }

// Serialize reloads so a concurrent source removal always wins over an older
// snapshot. Neither the queue lock nor a database transaction spans a probe.
func (s *Service) syncSources(changed int) error {
	q := s.scans
	q.reload.Lock()
	defer q.reload.Unlock()
	sources, err := s.store.Sources()
	if err != nil {
		return err
	}
	selected := make(map[int]bool)
	for _, src := range sources {
		selected[src.BucketID] = true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for id := range q.reports {
		if !selected[id] {
			q.remove(id)
		}
	}
	for id := range selected {
		if _, ok := q.reports[id]; !ok {
			q.reports[id] = scanReport{}
		}
		if changed == 0 || changed == id {
			q.enqueue(id, nil)
		}
	}
	return nil
}

func (q *scanQueue) remove(id int) {
	delete(q.pending, id)
	delete(q.reports, id)
	if q.running == id {
		q.cancel()
	}
}

func (s *Service) RemoveBucket(id int) {
	s.scans.reload.Lock()
	defer s.scans.reload.Unlock()
	s.scans.mu.Lock()
	defer s.scans.mu.Unlock()
	s.scans.remove(id)
}

// Rescan the containing directory so replacing just a CUE, cover or lyric file
// also updates the audio records. Deletions aren't present in indexed.
func (s *Service) BucketChanged(id int, indexed []string, changes fs.PathChanges) {
	var dirs map[string]bool
	var changed []string
	if changes != nil {
		dirs = make(map[string]bool)
		add := func(p string) {
			name := strings.ToLower(path.Base(p))
			if IsAudio(name) || strings.HasSuffix(name, ".cue") || strings.HasSuffix(name, ".lrc") || strings.HasSuffix(name, ".nfo") || isCoverName(name) {
				d := path.Dir("/" + strings.TrimPrefix(p, "/"))
				dirs[d] = true
				if strings.HasSuffix(name, ".lrc") && strings.EqualFold(path.Base(d), lyricsDirName) {
					dirs[path.Dir(d)] = true
				}
			}
		}
		for _, p := range indexed {
			if IsAudio(p) {
				changed = append(changed, "/"+strings.TrimPrefix(p, "/"))
			}
			add(p)
		}
		for p, removed := range changes {
			if removed {
				add(p)
			}
		}
		if len(dirs) == 0 {
			return
		}
	}
	if len(changed) > 0 {
		if err := s.store.Invalidate(id, changed); err != nil {
			log.Error("invalidate music metadata: ", err)
		}
	}
	s.scans.mu.Lock()
	defer s.scans.mu.Unlock()
	s.scans.enqueue(id, dirs)
}

func (q *scanQueue) enqueue(id int, dirs map[string]bool) {
	if _, selected := q.reports[id]; !selected {
		return
	}
	if prev, ok := q.pending[id]; ok {
		if prev == nil {
			return
		}
		if dirs != nil {
			maps.Copy(dirs, prev)
		}
	}
	// Keep large change batches within SQLite's bind-parameter limit.
	if len(dirs) > 500 {
		dirs = nil
	}
	q.pending[id] = dirs
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (s *Service) ScanActivity() (running, pending int) {
	q := s.scans
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running != 0 {
		running = 1
	}
	return running, len(q.pending)
}

func (q *scanQueue) snapshot() (map[int]scanReport, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return maps.Clone(q.reports), q.running != 0 || len(q.pending) > 0
}

func (s *Service) runScans(ctx context.Context) {
	q := s.scans
	defer close(q.done)
	for ctx.Err() == nil {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-q.wake:
				continue
			}
		}
		var id int
		for id = range q.pending {
			break
		}
		dirs := q.pending[id]
		delete(q.pending, id)
		job, cancel := context.WithCancel(ctx)
		q.running, q.cancel = id, cancel
		q.mu.Unlock()

		run := db.NewTaskRun(ScanTask)
		result := scanReport{name: fmt.Sprintf("存储桶 #%d", id)}
		err := s.scanBucket(job, id, slices.Collect(maps.Keys(dirs)), &result)
		if err != nil && job.Err() == nil {
			log.Errorf("index music bucket %d: %v", id, err)
			result.warnings = append(result.warnings, db.NotificationDetail{
				BucketID: id, Bucket: result.name, Reason: "音乐索引失败：" + err.Error(),
			})
		}
		q.mu.Lock()
		completed := job.Err() == nil
		if completed {
			q.reports[id] = result
		}
		q.running, q.cancel = 0, nil
		q.mu.Unlock()
		cancel()
		run.Summary = fmt.Sprintf("「%s」检查了 %d 个音频文件，%d 条提示。", result.name, result.checked, len(result.warnings))
		title := ""
		switch {
		case !completed:
			run.Status = db.TaskCanceled
		case err != nil || result.offline:
			run.Status, title = db.TaskFailed, "音乐索引有错误"
		case len(result.warnings) > 0:
			run.Status, title = db.TaskWarning, "音乐索引有错误"
		case dirs == nil:
			title = "音乐索引完成"
		}
		s.database.FinishTask(run, title, result.warnings...)
		if completed && err == nil && !result.offline {
			s.wakeAutoScrape()
		}
	}
}
