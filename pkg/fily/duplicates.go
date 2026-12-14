package fily

import (
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/http"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/jerry-tao/fily/pkg/settings"
)

const duplicateJobName = "detectDuplicates"

// Called with bucketMu held. Remember the schedule so unrelated settings
// changes leave the next scheduled run in place.
func (s *Service) setDuplicateSchedule() error {
	setting, err := settings.Get("Duplicates")
	if err != nil {
		return err
	}
	spec := setting.String("schedule")
	if !setting.Bool("enabled") {
		spec = ""
	}
	if s.duplicateSpec == spec {
		return nil
	}
	if spec == "" {
		cron.RemoveTask(duplicateJobName)
	} else if err := cron.UpdateTask(&cron.Job{Name: duplicateJobName, Spec: spec, Task: func(log.Logger) {
		_ = s.detectDuplicates()
	}}); err != nil {
		return err
	}
	s.duplicateSpec = spec
	return nil
}

func (s *Service) detectDuplicates() error {
	s.bucketMu.Lock()
	if s.buckets == nil || s.duplicateSpec == "" || s.duplicateRunning {
		s.bucketMu.Unlock()
		return http.NewHTTPError(409, 409, "检测已关闭或正在运行")
	}
	s.duplicateRunning = true
	s.workers.Add(1)
	s.bucketMu.Unlock()
	run := db.NewTaskRun(duplicateJobName)
	defer func() {
		s.bucketMu.Lock()
		s.duplicateRunning = false
		s.bucketMu.Unlock()
		s.workers.Done()
	}()
	if err := fs.ScanDuplicates(s.db); err != nil {
		log.Error("duplicate scan: ", err)
		run.Status, run.Summary = db.TaskFailed, err.Error()
		s.db.FinishTask(run, "重复文件检测失败")
		return err
	}
	setting, err := settings.Get("Duplicates")
	if err != nil {
		run.Status, run.Summary = db.TaskFailed, err.Error()
		s.db.FinishTask(run, "")
		return err
	}
	run.Summary = "重复文件检测完成"
	if setting.Bool("similar_images") {
		if err := photos.ScanSimilarImages(s.db); err != nil {
			log.Error("similar image scan: ", err)
			run.Status, run.Summary = db.TaskFailed, err.Error()
			s.db.FinishTask(run, "相似图片检测失败")
			return err
		}
		run.Summary = "重复文件和相似图片检测完成"
	}
	s.db.FinishTask(run, "")
	return nil
}

func (s *Service) duplicateActivity() http.BackgroundTask {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	task := http.BackgroundTask{Name: duplicateJobName}
	if s.duplicateRunning {
		task.Running = 1
	}
	return task
}
