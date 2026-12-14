package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func start(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	Init(root)
	t.Cleanup(Close)
	return filepath.Join(root, "logs", "audit.log")
}

func TestAuditLifecycle(t *testing.T) {
	filename := start(t)
	require.False(t, Enabled())
	Audit("ignored", "disabled")
	require.NoFileExists(t, filename)

	Enable()
	require.True(t, Enabled())
	Audit("test-key", "line 1\nline 2")
	require.True(t, IsOutput(filename))
	require.False(t, IsOutput(filepath.Join(t.TempDir(), "audit.log")))
	Disable()
	Audit("ignored", "disabled")
	Close()
	Audit("ignored", "closed")
	data, err := os.ReadFile(filename)
	require.NoError(t, err)
	require.Equal(t, 1, bytes.Count(data, []byte("\n")))
	var event Event
	require.NoError(t, json.Unmarshal(data, &event))
	require.False(t, event.Time.IsZero())
	require.Equal(t, "test-key", event.Action)
	require.Equal(t, "line 1\nline 2", event.Value)
}

func TestRotateTenMegabytesAndKeepTenFilesIncludingCurrent(t *testing.T) {
	filename := start(t)
	dir := filepath.Dir(filename)
	require.NoError(t, os.MkdirAll(dir, 0700))
	// Sparse file just below the limit. The first event fits, the second rotates.
	require.NoError(t, os.WriteFile(filename, nil, 0600))
	require.NoError(t, os.Truncate(filename, 10<<20-512))
	for i := 1; i <= 9; i++ {
		old := filepath.Join(dir, fmt.Sprintf("audit-2000-01-%02dT00-00-00.000.log", i))
		require.NoError(t, os.WriteFile(old, nil, 0600))
	}
	Enable()
	Audit("first", "fits")
	info, err := os.Stat(filename)
	require.NoError(t, err)
	require.Greater(t, info.Size(), int64(10<<20-512))
	Audit("second", string(bytes.Repeat([]byte("x"), 512)))
	data, err := os.ReadFile(filename)
	require.NoError(t, err)
	require.Contains(t, string(data), "second")
	require.NotContains(t, string(data), "first")
	require.Eventually(t, func() bool {
		files, err := filepath.Glob(filepath.Join(dir, "audit*.log"))
		return err == nil && len(files) == 10
	}, 3*time.Second, 10*time.Millisecond)
	require.NoFileExists(t, filepath.Join(dir, "audit-2000-01-01T00-00-00.000.log"))
	require.FileExists(t, filepath.Join(dir, "audit-2000-01-02T00-00-00.000.log"))
}

func TestConcurrentRecords(t *testing.T) {
	filename := start(t)
	Enable()
	var writers sync.WaitGroup
	for i := 0; i < 32; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			File(Actor{Source: "web"}, "upload", "/docs/a\nb").Record(os.ErrExist)
		}()
	}
	writers.Wait()
	data, err := os.ReadFile(filename)
	require.NoError(t, err)
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	require.Len(t, lines, 32)
	for _, line := range lines {
		var event Event
		require.NoError(t, json.Unmarshal(line, &event))
		require.Equal(t, "/a\nb", event.Path)
		require.Equal(t, "failed", event.Status)
		require.NotEmpty(t, event.Error)
	}
}
