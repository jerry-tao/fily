package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCreatesLogFile(t *testing.T) {
	path := filepath.Join(os.TempDir(), "audit-test")
	os.MkdirAll(path, 0o755)
	defer os.RemoveAll(path)

	Init(path)
	Enable()
	Audit("test-key", "test-value")
	logFile := filepath.Join(path, "logs", "audit.log")
	if _, err := os.Stat(logFile); os.IsNotExist(err) {
		t.Errorf("expected log file %s to be created", logFile)
	}
}

func TestEnableSetsAuditLogEnabled(t *testing.T) {
	defaultAuditLog.disable()
	Enable()
	if !defaultAuditLog.enabled.Load() {
		t.Errorf("expected audit log to be enabled")
	}
}

func TestDisableSetsAuditLogDisabled(t *testing.T) {
	defaultAuditLog.enable()
	Disable()
	if defaultAuditLog.enabled.Load() {
		t.Errorf("expected audit log to be disabled")
	}
}

func TestAuditLogsEventWhenEnabled(t *testing.T) {
	path := filepath.Join(os.TempDir(), "audit-test")
	os.MkdirAll(path, 0o755)
	defer os.RemoveAll(path)
	Init(path)
	Enable()

	Audit("test-key", "test-value")

	logFile := filepath.Join(path, "logs", "audit.log")
	content, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("unexpected error reading log file: %v", err)
	}
	if !strings.Contains(string(content), "Event:  test-key  Value:  test-value") {
		t.Errorf("expected log file to contain audit event")
	}
}

func TestAuditDoesNotLogEventWhenDisabled(t *testing.T) {
	path := filepath.Join(os.TempDir(), "audit-test")
	os.MkdirAll(path, 0o755)
	defer os.RemoveAll(path)
	Init(path)
	Disable()

	Audit("test-key", "test-value")

	logFile := filepath.Join(path, "logs", "audit.log")
	content, err := os.ReadFile(logFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("unexpected error reading log file: %v", err)
	}
	if err == nil && strings.Contains(string(content), "Event: test-key Value: test-value") {
		t.Errorf("expected log file to not contain audit event")
	}
}
