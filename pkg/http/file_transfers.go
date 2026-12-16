package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/fs"
)

const (
	transferStatusCopying    = "copying"
	transferStatusCommitting = "committing"
	transferStatusCompleted  = "completed"
	transferStatusCancelled  = "cancelled"
	transferStatusFailed     = "failed"

	finishedTransferTTL   = 15 * time.Minute
	maxFinishedTransfers  = 50
)

type FileTransferTask struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	IsDir       bool       `json:"isDir"`
	Source      string     `json:"source"`
	TargetDir   string     `json:"targetDir"`
	Target      string     `json:"target"`
	Status      string     `json:"status"`
	BytesCopied int64      `json:"bytesCopied"`
	BytesTotal  int64      `json:"bytesTotal"`
	FilesCopied int        `json:"filesCopied"`
	FilesTotal  int        `json:"filesTotal"`
	Error       string     `json:"error,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

func (t FileTransferTask) active() bool {
	return t.Status == transferStatusCopying || t.Status == transferStatusCommitting
}

type managedTransfer struct {
	task   FileTransferTask
	cancel context.CancelFunc
}

type FileTransferManager struct {
	mu    sync.Mutex
	seq   atomic.Uint64
	tasks map[string]*managedTransfer
}

func NewFileTransferManager() *FileTransferManager {
	return &FileTransferManager{
		tasks: make(map[string]*managedTransfer),
	}
}

func pathsOverlap(a, b string) bool {
	a = path.Clean("/" + strings.TrimPrefix(a, "/"))
	b = path.Clean("/" + strings.TrimPrefix(b, "/"))
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func (m *FileTransferManager) CheckActiveSource(source string) error {
	if m == nil || source == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range m.tasks {
		if !entry.task.active() {
			continue
		}
		if pathsOverlap(entry.task.Source, source) {
			return NewHTTPError(http.StatusConflict, http.StatusConflict, "该文件或文件夹正在移动中，请稍候")
		}
	}
	return nil
}

func (m *FileTransferManager) Start(pending *fs.PendingMove) (FileTransferTask, error) {
	if pending == nil {
		return FileTransferTask{}, ErrInvalidParam
	}
	now := time.Now().UTC()
	m.mu.Lock()
	m.pruneLocked(now)
	for _, entry := range m.tasks {
		if !entry.task.active() {
			continue
		}
		if pathsOverlap(entry.task.Source, pending.SourcePath) {
			m.mu.Unlock()
			return FileTransferTask{}, NewHTTPError(http.StatusConflict, http.StatusConflict, "该文件或文件夹正在移动中，请稍候")
		}
		if pathsOverlap(entry.task.Target, pending.TargetPath) || pathsOverlap(entry.task.Source, pending.TargetPath) {
			m.mu.Unlock()
			return FileTransferTask{}, NewHTTPError(http.StatusConflict, http.StatusConflict, "目标位置已有正在进行的移动任务")
		}
	}

	id := fmt.Sprintf("move-%d", m.seq.Add(1))
	ctx, cancel := context.WithCancel(context.Background())
	entry := &managedTransfer{
		task: FileTransferTask{
			ID:         id,
			Kind:       "move",
			Name:       pending.Name,
			IsDir:      pending.IsDir,
			Source:     pending.SourcePath,
			TargetDir:  pending.TargetDir,
			Target:     pending.TargetPath,
			Status:     transferStatusCopying,
			BytesTotal: pending.BytesTotal,
			FilesTotal: pending.FilesTotal,
			CreatedAt:  now,
			UpdatedAt:  now,
		},
		cancel: cancel,
	}
	m.tasks[id] = entry
	snapshot := entry.task
	m.mu.Unlock()

	go m.run(id, ctx, pending)
	return snapshot, nil
}

func (m *FileTransferManager) run(id string, ctx context.Context, pending *fs.PendingMove) {
	err := pending.Run(ctx, func(progress fs.MoveProgress) {
		m.mu.Lock()
		defer m.mu.Unlock()
		entry, ok := m.tasks[id]
		if !ok {
			return
		}
		entry.task.BytesCopied = progress.BytesCopied
		entry.task.BytesTotal = progress.BytesTotal
		entry.task.FilesCopied = progress.FilesCopied
		entry.task.FilesTotal = progress.FilesTotal
		if progress.Phase == fs.MovePhaseCommitting {
			entry.task.Status = transferStatusCommitting
		} else {
			entry.task.Status = transferStatusCopying
		}
		entry.task.UpdatedAt = time.Now().UTC()
	})

	finished := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.tasks[id]
	if !ok {
		return
	}
	entry.cancel = nil
	entry.task.UpdatedAt = finished
	entry.task.FinishedAt = &finished
	switch {
	case err == nil:
		entry.task.Status = transferStatusCompleted
		if entry.task.BytesTotal > 0 {
			entry.task.BytesCopied = entry.task.BytesTotal
		}
		if entry.task.FilesTotal > 0 {
			entry.task.FilesCopied = entry.task.FilesTotal
		}
	case errors.Is(err, context.Canceled):
		entry.task.Status = transferStatusCancelled
	default:
		entry.task.Status = transferStatusFailed
		_, msg := fileMutationError("move", err)
		entry.task.Error = msg
	}
	m.pruneLocked(finished)
}

func (m *FileTransferManager) List() []FileTransferTask {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)
	result := make([]FileTransferTask, 0, len(m.tasks))
	for _, entry := range m.tasks {
		result = append(result, entry.task)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].active() != result[j].active() {
			return result[i].active()
		}
		if !result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].CreatedAt.After(result[j].CreatedAt)
		}
		return result[i].ID > result[j].ID
	})
	return result
}

func (m *FileTransferManager) Cancel(id string) (FileTransferTask, error) {
	m.mu.Lock()
	entry, ok := m.tasks[id]
	if !ok {
		m.mu.Unlock()
		return FileTransferTask{}, NewHTTPError(http.StatusNotFound, http.StatusNotFound, "移动任务不存在")
	}
	switch entry.task.Status {
	case transferStatusCopying:
		cancel := entry.cancel
		snapshot := entry.task
		m.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return snapshot, nil
	case transferStatusCommitting:
		m.mu.Unlock()
		return FileTransferTask{}, NewHTTPError(http.StatusConflict, http.StatusConflict, "移动即将完成，无法取消")
	case transferStatusCancelled:
		snapshot := entry.task
		m.mu.Unlock()
		return snapshot, nil
	default:
		m.mu.Unlock()
		return FileTransferTask{}, NewHTTPError(http.StatusConflict, http.StatusConflict, "移动任务已结束")
	}
}

func (m *FileTransferManager) Dismiss(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.tasks[id]
	if !ok {
		return NewHTTPError(http.StatusNotFound, http.StatusNotFound, "移动任务不存在")
	}
	if entry.task.active() {
		return NewHTTPError(http.StatusConflict, http.StatusConflict, "进行中的移动任务无法关闭，请先取消")
	}
	delete(m.tasks, id)
	return nil
}

func (m *FileTransferManager) pruneLocked(now time.Time) {
	var finished []*managedTransfer
	for id, entry := range m.tasks {
		if entry.task.active() || entry.task.FinishedAt == nil {
			continue
		}
		if now.Sub(*entry.task.FinishedAt) > finishedTransferTTL {
			delete(m.tasks, id)
			continue
		}
		finished = append(finished, entry)
	}
	if len(finished) <= maxFinishedTransfers {
		return
	}
	sort.Slice(finished, func(i, j int) bool {
		return finished[i].task.FinishedAt.Before(*finished[j].task.FinishedAt)
	})
	for _, entry := range finished[:len(finished)-maxFinishedTransfers] {
		delete(m.tasks, entry.task.ID)
	}
}

func (s *APIService) RegisterFileTransfers(transfers *FileTransferManager) {
	if transfers == nil {
		return
	}
	s.router.HandleFunc("/system/file-transfers", func(w http.ResponseWriter, r *http.Request) {
		JSONResponse(map[string]any{"tasks": transfers.List()}, w)
	}).Methods(http.MethodGet)
	s.router.HandleFunc("/system/file-transfers/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		id := mux.Vars(r)["id"]
		task, err := transfers.Cancel(id)
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(task, w)
	}).Methods(http.MethodPost)
	s.router.HandleFunc("/system/file-transfers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := mux.Vars(r)["id"]
		if err := transfers.Dismiss(id); err != nil {
			ErrorResponse(err, w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodDelete)
}
