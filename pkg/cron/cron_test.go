package cron

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/log"
	"github.com/stretchr/testify/assert"
)

func TestInitCreatesDirectoryIfNotExists(t *testing.T) {
	dir := filepath.Join(os.TempDir(), "fily-corn-test")
	defer os.RemoveAll(dir)

	Init(dir)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Errorf("expected directory %s to be created", dir)
	}
}

func TestInitUsesSystemTempDirectoryIfEmpty(t *testing.T) {
	Init("")
	expectedDir := filepath.Join(os.TempDir(), "fily-corn")
	if _, err := os.Stat(expectedDir); os.IsNotExist(err) {
		t.Errorf("expected directory %s to be created", expectedDir)
	}
}

func TestUpdateTaskAddsNewTask(t *testing.T) {
	Init("")
	job := &Job{
		Name:     "test-job",
		Spec:     "0 * * * *",
		LogLevel: 0,
		Task:     func(logger log.Logger) {},
	}
	err := UpdateTask(job)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if _, ok := defaultCron.jobs[job.Name]; !ok {
		t.Errorf("expected job %s to be added", job.Name)
	}
	assert.NotNil(t, NextRun(job.Name))
	RemoveTask(job.Name)
	assert.Nil(t, NextRun(job.Name))
}

func TestUpdateTaskReplacesExistingTask(t *testing.T) {
	Init("")
	job := &Job{
		Name:     "test-job",
		Spec:     "0 * * * *",
		LogLevel: 0,
		Task:     func(logger log.Logger) {},
	}
	_ = UpdateTask(job)
	initialID := defaultCron.jobs[job.Name]

	job.Spec = "0 0 * * *"
	err := UpdateTask(job)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if defaultCron.jobs[job.Name] == initialID {
		t.Errorf("expected job %s to be replaced", job.Name)
	}
}

func TestGenerateFuncCreatesLogFile(t *testing.T) {
	dir := filepath.Join(os.TempDir(), "fily-corn-test")
	defer os.RemoveAll(dir)
	Init(dir)

	job := &Job{
		Name:     "test-job",
		Spec:     "0 * * * *",
		LogLevel: 0,
		Task:     func(logger log.Logger) {},
	}
	fn := defaultCron.generateFunc(job)
	fn()

	logFiles, err := filepath.Glob(filepath.Join(dir, "test-job-*.log"))
	if err != nil || len(logFiles) == 0 {
		t.Errorf("expected log file to be created")
	}
}

func TestValidCronSpec(t *testing.T) {
	err := ValidateSpec("0 * * * *")
	assert.NoError(t, err)
}

func TestInvalidCronSpec(t *testing.T) {
	err := ValidateSpec("invalid spec")
	assert.Error(t, err)
}

func TestEmptyCronSpec(t *testing.T) {
	err := ValidateSpec("")
	assert.Error(t, err)
}

func TestSpecWithNonStandardFormat(t *testing.T) {
	err := ValidateSpec("@every 1h")
	assert.NoError(t, err)
}
