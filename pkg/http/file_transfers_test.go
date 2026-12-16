package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

type stubAsyncFS struct {
	*mockFileSystem
	startMove func(source, target string) (*fs.PendingMove, error)
}

func (s *stubAsyncFS) StartMove(source, target string) (*fs.PendingMove, error) {
	return s.startMove(source, target)
}

func TestAsyncFileTransferLifecycleAndCancel(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	copyingEntered := make(chan struct{})
	releaseCopy := make(chan struct{})
	committingEntered := make(chan struct{})
	releaseCommit := make(chan struct{})
	mode := "cancel"

	stub := &stubAsyncFS{
		mockFileSystem: &mockFileSystem{files: map[string]*mockFile{}},
		startMove: func(source, target string) (*fs.PendingMove, error) {
			if mode == "instant" {
				return nil, nil
			}
			if mode == "cancel" {
				return fs.NewPendingMove("movie.mkv", false, source, target, target+"/movie.mkv", 1000, 1,
					func(ctx context.Context, onProgress func(fs.MoveProgress)) error {
						onProgress(fs.MoveProgress{
							Phase:       fs.MovePhaseCopying,
							BytesCopied: 400,
							BytesTotal:  1000,
							FilesCopied: 0,
							FilesTotal:  1,
						})
						close(copyingEntered)
						select {
						case <-ctx.Done():
							return ctx.Err()
						case <-releaseCopy:
							return nil
						}
					}), nil
			}
			return fs.NewPendingMove("clip.mp4", false, source, target, target+"/clip.mp4", 500, 1,
				func(ctx context.Context, onProgress func(fs.MoveProgress)) error {
					onProgress(fs.MoveProgress{
						Phase:       fs.MovePhaseCommitting,
						BytesCopied: 500,
						BytesTotal:  500,
						FilesCopied: 1,
						FilesTotal:  1,
					})
					close(committingEntered)
					<-releaseCommit
					return nil
				}), nil
		},
	}

	api := NewAPIService(NewAPIImpl(database))
	files := NewFileService(stub)
	api.RegisterFileTransfers(files.Transfers())

	server := New()
	server.Register("/api/", api)
	server.Register("/file/", files)

	doReq := func(method, target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		resp := httptest.NewRecorder()
		server.router.ServeHTTP(resp, req)
		return resp
	}
	moveAsync := func(src, dst string) *httptest.ResponseRecorder {
		q := url.Values{}
		q.Set("move", "1")
		q.Set("async", "1")
		q.Set("source", src)
		q.Set("file", dst)
		return doReq(http.MethodPost, "/file/?"+q.Encode())
	}
	listTasks := func() []FileTransferTask {
		resp := doReq(http.MethodGet, "/api/system/file-transfers")
		require.Equal(t, http.StatusOK, resp.Code)
		var out struct {
			Tasks []FileTransferTask `json:"tasks"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
		return out.Tasks
	}
	waitStatus := func(id, want string) FileTransferTask {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, task := range listTasks() {
				if task.ID == id && task.Status == want {
					return task
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for task %s to reach status %s", id, want)
		return FileTransferTask{}
	}

	// 1. Same-volume instant move returns 200 OK without creating a background task.
	mode = "instant"
	resp := moveAsync("/docs/a.txt", "/docs/sub")
	require.Equal(t, http.StatusOK, resp.Code)
	require.Empty(t, listTasks())

	// 2. Cross-device move returns 202 Accepted, blocks duplicate source ops, and supports cancel + dismiss.
	mode = "cancel"
	resp = moveAsync("/docs/movie.mkv", "/archive")
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	var started struct {
		Task FileTransferTask `json:"task"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &started))
	require.NotEmpty(t, started.Task.ID)
	require.Equal(t, transferStatusCopying, started.Task.Status)

	<-copyingEntered
	tasks := listTasks()
	require.Len(t, tasks, 1)
	require.Equal(t, int64(400), tasks[0].BytesCopied)
	require.Equal(t, int64(1000), tasks[0].BytesTotal)

	// Duplicate move, rename, or delete on the active source must be rejected with 409.
	dupMove := moveAsync("/docs/movie.mkv", "/archive")
	require.Equal(t, http.StatusConflict, dupMove.Code)
	dupDel := doReq(http.MethodDelete, "/file/docs/movie.mkv")
	require.Equal(t, http.StatusConflict, dupDel.Code)
	// Cannot dismiss while still active.
	require.Equal(t, http.StatusConflict, doReq(http.MethodDelete, "/api/system/file-transfers/"+started.Task.ID).Code)

	// Cancel during copying.
	cancelResp := doReq(http.MethodPost, "/api/system/file-transfers/"+started.Task.ID+"/cancel")
	require.Equal(t, http.StatusOK, cancelResp.Code, cancelResp.Body.String())
	cancelled := waitStatus(started.Task.ID, transferStatusCancelled)
	require.NotNil(t, cancelled.FinishedAt)

	// Dismiss cancelled task.
	dismissResp := doReq(http.MethodDelete, "/api/system/file-transfers/"+started.Task.ID)
	require.Equal(t, http.StatusNoContent, dismissResp.Code)
	require.Empty(t, listTasks())

	// 3. Cannot cancel once a move enters the atomic committing phase.
	mode = "commit"
	resp = moveAsync("/docs/clip.mp4", "/archive")
	require.Equal(t, http.StatusAccepted, resp.Code)
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &started))
	<-committingEntered

	waitStatus(started.Task.ID, transferStatusCommitting)
	rejectCancel := doReq(http.MethodPost, "/api/system/file-transfers/"+started.Task.ID+"/cancel")
	require.Equal(t, http.StatusConflict, rejectCancel.Code)

	close(releaseCommit)
	completed := waitStatus(started.Task.ID, transferStatusCompleted)
	require.Equal(t, int64(500), completed.BytesCopied)
	require.Equal(t, 1, completed.FilesCopied)
}
