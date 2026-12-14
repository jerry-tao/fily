package cron

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/log"
	"github.com/robfig/cron/v3"
)

// Midnight uses the scheduler's local time zone.
const Midnight = "0 0 * * *"

type singleton struct {
	dir  string
	c    *cron.Cron
	m    sync.Mutex
	jobs map[string]cron.EntryID
}

func (s1 *singleton) updateTask(job *Job) error {
	s1.m.Lock()
	defer s1.m.Unlock()

	id, err := s1.c.AddFunc(job.Spec, s1.generateFunc(job))
	if err != nil {
		log.Errorf("failed to add task %s: %v", job.Name, err)
		return err
	}

	if previous, ok := s1.jobs[job.Name]; ok {
		s1.c.Remove(previous)
	}
	s1.jobs[job.Name] = id

	return nil
}

func (s1 *singleton) generateFunc(job *Job) func() {
	return func() {
		var logger log.Logger
		if job.LogLevel == -1 {
			logger = log.NewStubLogger()
		} else {
			now := time.Now().Unix()
			logfile := filepath.Join(s1.dir, fmt.Sprintf("%s-%d.log", job.Name, now))
			file, err := os.Create(logfile)
			if err != nil {
				log.Errorf("failed to create log file %s: %v", logfile, err)
				return
			}

			defer file.Close()
			logger = log.NewLogger(job.LogLevel, job.Name, file)
		}

		job.Task(logger)
	}
}

var defaultCron *singleton

// Init initializes the cron service, if dir is empty, it will use the system temp directory.
func Init(dir string) {
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "fily-corn")
	}

	if _, err := os.Stat(dir); os.IsNotExist(err) {
		_ = os.MkdirAll(dir, os.ModePerm)
	}

	defaultCron = &singleton{
		dir:  dir,
		c:    cron.New(),
		jobs: make(map[string]cron.EntryID),
	}
	defaultCron.c.Start()
}

type Job struct {
	Name     string
	Spec     string
	LogLevel int32
	Task     func(logger log.Logger)
}

func UpdateTask(j *Job) error {
	return defaultCron.updateTask(j)
}

func RemoveTask(name string) {
	s := defaultCron
	s.m.Lock()
	defer s.m.Unlock()
	if id, ok := s.jobs[name]; ok {
		s.c.Remove(id)
		delete(s.jobs, name)
	}
}

func ValidateSpec(spec string) error {
	_, err := cron.ParseStandard(spec)
	return err
}

// NextRun returns the scheduler's next trigger, or nil for an unscheduled job.
func NextRun(name string) *time.Time {
	s := defaultCron
	s.m.Lock()
	defer s.m.Unlock()
	id, ok := s.jobs[name]
	if !ok {
		return nil
	}
	next := s.c.Entry(id).Next
	if next.IsZero() {
		return nil
	}
	return &next
}
