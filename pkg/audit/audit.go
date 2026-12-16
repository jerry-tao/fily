// Package audit records file operations separately from diagnostic logging.
package audit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry-tao/fily/pkg/log"
	"gopkg.in/natefinch/lumberjack.v2"
)

const maxFiles = 10 // Including the active audit.log.

var (
	mu      sync.Mutex
	output  *lumberjack.Logger
	enabled atomic.Bool
)

func Init(root string) {
	mu.Lock()
	defer mu.Unlock()
	closeOutput()
	output = &lumberjack.Logger{
		Filename:   filepath.Join(root, "logs", "audit.log"),
		MaxSize:    10,
		MaxBackups: maxFiles - 1,
	}
}

func Close() {
	mu.Lock()
	defer mu.Unlock()
	closeOutput()
}

func closeOutput() {
	enabled.Store(false)
	if output != nil {
		if err := output.Close(); err != nil {
			log.Error("close audit log: ", err)
		}
		output = nil
	}
}

func Enabled() bool { return enabled.Load() }
func Enable()       { SetEnabled(true) }
func Disable()      { SetEnabled(false) }

func SetEnabled(on bool) {
	mu.Lock()
	defer mu.Unlock()
	enabled.Store(on && output != nil)
}

// IsOutput prevents a watch event for the log from starting another scan
// which would itself write to that log. The bucket may be a symlink.
func IsOutput(name string) bool {
	if !strings.EqualFold(filepath.Base(name), "audit.log") {
		return false
	}
	mu.Lock()
	defer mu.Unlock()
	if output == nil {
		return false
	}
	if name == output.Filename {
		return true
	}
	a, err := os.Stat(name)
	if err != nil {
		return false
	}
	b, err := os.Stat(output.Filename)
	return err == nil && os.SameFile(a, b)
}

type Actor struct {
	Source    string `json:"source"`
	AccountID int    `json:"accountId,omitempty"`
	TokenID   int    `json:"tokenId,omitempty"`
}

type State struct {
	FileID   int       `json:"fileId,omitempty"`
	IsDir    bool      `json:"isDir"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"modTime"`
	Checksum string    `json:"checksum,omitempty"`
}

func Snapshot(info os.FileInfo) *State {
	return &State{IsDir: info.IsDir(), Size: info.Size(), ModTime: info.ModTime().UTC()}
}

type Counts struct {
	Added     int `json:"added"`
	Modified  int `json:"modified"`
	Removed   int `json:"removed"`
	Unchanged int `json:"unchanged"`
	Deferred  int `json:"deferred"`
	Failed    int `json:"failed"`
}

type Event struct {
	Time time.Time `json:"time"`
	Actor
	Action   string  `json:"action"`
	Status   string  `json:"status"`
	Bucket   string  `json:"bucket,omitempty"`
	BucketID int     `json:"bucketId,omitempty"`
	Path     string  `json:"path,omitempty"`
	From     string  `json:"from,omitempty"`
	Before   *State  `json:"before,omitempty"`
	After    *State  `json:"after,omitempty"`
	ScanID   string  `json:"scanId,omitempty"`
	Change   string  `json:"change,omitempty"`
	Counts   *Counts `json:"counts,omitempty"`
	Error    string  `json:"error,omitempty"`
	Value    string  `json:"value,omitempty"`
}

// File takes a virtual path, never an HTTP URL or a server directory.
func File(actor Actor, action, name string) Event {
	bucket, rel, _ := strings.Cut(strings.TrimPrefix(name, "/"), "/")
	return Event{Actor: actor, Action: action, Bucket: bucket, Path: "/" + rel}
}

// Record writes one complete JSON line. Audit failures must not change the
// outcome of a file operation that may already have committed.
func (e Event) Record(err error) {
	if !Enabled() {
		return
	}
	if err != nil {
		e.Error = reason(err)
		if e.Status == "" {
			e.Status = "failed"
		}
	}
	if e.Status == "" {
		e.Status = "success"
	}
	mu.Lock()
	defer mu.Unlock()
	if !Enabled() {
		return
	}
	e.Time = time.Now().UTC()
	if err := json.NewEncoder(output).Encode(e); err != nil {
		log.Error("write audit log: ", err)
	}
}

// Avoid leaking host paths or private staging names in filesystem errors.
func reason(err error) string {
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		return pathErr.Op + ": " + pathErr.Err.Error()
	case errors.As(err, &linkErr):
		return linkErr.Op + ": " + linkErr.Err.Error()
	default:
		return err.Error()
	}
}

func Audit(key, value string) {
	Event{Actor: Actor{Source: "system"}, Action: key, Value: value}.Record(nil)
}
