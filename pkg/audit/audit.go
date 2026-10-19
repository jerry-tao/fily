package audit

import (
	"path/filepath"
	"sync/atomic"

	"github.com/jerry-tao/fily/pkg/log"
	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	defaultLogMaxSize    = 500
	defaultLogMaxBackups = 3
	defaultLogMaxAge     = 28
)

func Init(path string) {
	output := &lumberjack.Logger{
		Filename:   filepath.Join(path, "logs", "audit.log"),
		MaxSize:    defaultLogMaxSize, // megabytes
		MaxBackups: defaultLogMaxBackups,
		MaxAge:     defaultLogMaxAge, // days
	}
	logger := log.NewLogger(log.LevelInfo, "audit", output)
	defaultAuditLog.logger = logger
}

func Enable() {
	defaultAuditLog.enable()
}

func Disable() {
	defaultAuditLog.disable()
}

var defaultAuditLog = &auditLog{}

type auditLog struct {
	enabled atomic.Bool
	logger  log.Logger
}

func (l *auditLog) enable() {
	l.enabled.Store(true)
}

func (l *auditLog) disable() {
	l.enabled.Store(false)
}

func Audit(key, value string) {
	if !defaultAuditLog.enabled.Load() {
		return
	}

	defaultAuditLog.logger.Info("Event: ", key, " Value: ", value)
}
