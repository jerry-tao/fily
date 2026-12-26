// Package people coordinates face inference and user review for the selected photo sources.
package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/face"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
)

type Config struct {
	Enabled   bool `json:"enabled"`
	Threshold int  `json:"threshold"`
}

func Configured() (Config, error) {
	s, err := settings.Get("Photos")
	if err != nil {
		return Config{}, err
	}
	n := s.Int("face-number")
	if n < 1 {
		n = 5
	}
	return Config{s.Bool("face-enabled"), n}, nil
}

type Service struct {
	finishTask func(db.TaskRun, string, ...db.NotificationDetail)
	Store      *db.PeopleStore
	Sources    func() []int
	dir        string
	cancel     context.CancelFunc
	done       chan struct{}
	wake       chan struct{}
	mu         sync.Mutex
	issue      string
	running    bool
}

func Start(root string, database db.Database, sources func() []int) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{finishTask: database.FinishTask, Store: database.People(), Sources: sources, dir: filepath.Join(root, "models", "face"), cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go s.loop(ctx)
	return s
}
func (s *Service) Stop() { s.cancel(); <-s.done }
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *Service) state(running bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = running
	s.issue = ""
	if err != nil {
		s.issue = err.Error()
	}
}

type Status struct {
	Available   bool `json:"available"`
	ModelsReady bool `json:"modelsReady"`
	Config
	db.ScanStats
	Running bool   `json:"running"`
	Issue   string `json:"issue"`
	Unnamed int    `json:"unnamed"`
}

func (s *Service) Status() (Status, error) {
	cfg, err := Configured()
	if err != nil {
		return Status{}, err
	}
	ids := s.Sources()
	stats, err := s.Store.Stats(ids)
	if err != nil {
		return Status{}, err
	}
	n, err := s.Store.PendingPeople(ids, cfg.Threshold)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	issue := s.issue
	if !face.Available {
		issue = face.UnavailableMessage
	}
	return Status{Available: face.Available, ModelsReady: face.Available, Config: cfg, ScanStats: stats, Running: s.running, Issue: issue, Unnamed: n}, nil
}
func (s *Service) Configure(cfg Config) error {
	if cfg.Threshold < 1 {
		return db.ErrInvalidValue
	}
	if cfg.Enabled && !face.Available {
		return errors.New(face.UnavailableMessage)
	}
	err := settings.Update(&settings.Setting{Group: "Photos", Items: []*settings.SettingItem{{Key: "face-enabled", Value: cfg.Enabled}, {Key: "face-number", Value: cfg.Threshold}}})
	if err == nil {
		s.Wake()
	}
	return err
}

type process struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	send    *json.Encoder
	receive *json.Decoder
}

func (p *process) close() { p.input.Close(); _ = p.cmd.Process.Kill(); _ = p.cmd.Wait() }

func (p *process) reply() (face.Result, error) {
	var r face.Result
	// A broken codec must not stall shutdown or the entire photo library indefinitely.
	timer := time.AfterFunc(2*time.Minute, func() { _ = p.cmd.Process.Kill() })
	defer timer.Stop()
	err := p.receive.Decode(&r)
	return r, err
}
func startProcess(ctx context.Context, dir string) (*process, error) {
	if !face.Available {
		return nil, errors.New(face.UnavailableMessage)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := executable.HideWindow(exec.CommandContext(ctx, exe, "face-worker", dir))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	p := &process{cmd, in, json.NewEncoder(in), json.NewDecoder(out)}
	handshake, err := p.reply()
	if err != nil || handshake.Version != face.Version || handshake.Error != "" {
		p.close()
		if handshake.Error != "" {
			return nil, errors.New(handshake.Error)
		}
		if err != nil {
			return nil, fmt.Errorf("识别进程启动失败: %w", err)
		}
		return nil, errors.New("识别进程版本不匹配")
	}
	return p, nil
}

func (s *Service) loop(ctx context.Context) {
	defer close(s.done)
	var previousIssue string
	for ctx.Err() == nil {
		var result scanResult
		run := db.NewTaskRun("recognizeFaces")
		err := s.scan(ctx, &result)
		if ctx.Err() != nil {
			return
		}
		issue := ""
		if err != nil {
			issue = err.Error()
		}
		if result.done+len(result.failures)+result.grouped > 0 || (issue != "" && issue != previousIssue) {
			title := "人脸识别完成"
			content := fmt.Sprintf("扫描成功 %d 张，失败 %d 张，处理了 %d 张人脸的分组。", result.done, len(result.failures), result.grouped)
			if err != nil || len(result.failures) > 0 {
				title = "人脸识别有错误"
				run.Status = db.TaskWarning
			}
			if issue != "" {
				run.Status = db.TaskFailed
				content += issue
			}
			run.Summary = content
			s.finishTask(run, title, result.failures...)
		}
		previousIssue = issue
		s.state(false, err)
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-time.After(15 * time.Second):
		}
	}
}

type scanResult struct {
	done, grouped int
	failures      []db.NotificationDetail
}

func (r *scanResult) failed(job db.ScanJob, reason string) {
	b := db.Bucket{ID: job.BucketID, Name: job.BucketName, Location: job.Directory}
	r.failures = append(r.failures, b.IndexIssue(job.Path, reason))
}

func (s *Service) scan(ctx context.Context, result *scanResult) error {
	var worker *process
	defer func() {
		if worker != nil {
			worker.close()
		}
	}()
	processed := 0
	offline := map[int]bool{}
	for ctx.Err() == nil {
		cfg, err := Configured()
		if err != nil || !cfg.Enabled {
			return err
		}
		ids := s.Sources()
		if processed >= 16 {
			count, err := s.Store.GroupPending(ids)
			if err != nil {
				return err
			}
			result.grouped += count
			processed = 0
		}
		var available []int
		for _, id := range ids {
			if !offline[id] {
				available = append(available, id)
			}
		}
		job, err := s.Store.Next(available)
		if errors.Is(err, sql.ErrNoRows) {
			count, err := s.Store.GroupPending(ids)
			result.grouped += count
			if err != nil || count == 0 {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := fs.CheckBucketMarker(job.Directory, job.MarkerID); err != nil {
			// Do not consume per-photo retries for a disconnected volume.
			offline[job.BucketID] = true
			result.failed(job, err.Error())
			continue
		}
		if worker == nil {
			worker, err = startProcess(ctx, s.dir)
			if err != nil {
				return err
			}
			s.state(true, nil)
		}
		req := face.Request{ID: job.ID, Path: filepath.Join(job.Directory, job.Path), Checksum: job.Checksum}
		if len(req.Checksum) == 0 {
			job.ContentHash, err = fs.Hash("xxh3", req.Path)
			if err != nil {
				if saveErr := s.Store.Finish(s.Sources(), job, face.Result{ID: job.ID, Version: face.Version, Error: err.Error()}); saveErr != nil {
					return saveErr
				}
				result.failed(job, err.Error())
				continue
			}
			req.Checksum = job.ContentHash
		}
		var reply face.Result
		if err = worker.send.Encode(req); err == nil {
			reply, err = worker.reply()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || reply.ID != job.ID || reply.Version != face.Version {
			reply = face.Result{ID: job.ID, Version: face.Version, Error: "识别进程中断，等待重试"}
			if saveErr := s.Store.Finish(s.Sources(), job, reply); saveErr != nil {
				return saveErr
			}
			result.failed(job, reply.Error)
			return errors.New(reply.Error)
		}
		processed++
		if err = s.Store.Finish(s.Sources(), job, reply); err != nil {
			return err
		}
		if reply.Error != "" {
			result.failed(job, reply.Error)
		} else {
			result.done++
		}
	}
	return ctx.Err()
}

func (s *Service) InstallModels(ctx context.Context) error {
	return face.InstallModels(ctx, s.dir)
}
