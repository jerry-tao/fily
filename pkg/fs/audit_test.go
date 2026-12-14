package fs

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/stretchr/testify/require"
)

func captureAudit(t *testing.T) func() []audit.Event {
	t.Helper()
	root := t.TempDir()
	audit.Init(root)
	audit.Enable()
	t.Cleanup(audit.Close)
	return func() []audit.Event {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, "logs", "audit.log"))
		if os.IsNotExist(err) {
			return nil
		}
		require.NoError(t, err)
		var events []audit.Event
		for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
			var event audit.Event
			require.NoError(t, json.Unmarshal(line, &event))
			events = append(events, event)
		}
		return events
	}
}

func TestAuditStagedWrites(t *testing.T) {
	files, root := newTestFS(t)
	events := captureAudit(t)
	const name = "/test/report"
	open := func() File {
		t.Helper()
		f, err := files.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		require.NoError(t, err)
		_, err = f.Write([]byte("abc"))
		require.NoError(t, err)
		return f
	}
	first, second := open(), open()
	require.Empty(t, events())
	require.NoError(t, first.Close())
	require.ErrorIs(t, second.Close(), os.ErrExist)

	broken, err := files.Create(name)
	require.NoError(t, err)
	_, err = broken.ReadFrom(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.ErrorIs(t, broken.Close(), io.ErrUnexpectedEOF)
	got, err := os.ReadFile(filepath.Join(root, "report"))
	require.NoError(t, err)
	require.Equal(t, "abc", string(got))

	require.NoError(t, files.Copy(name, "/test/other"))
	require.NoError(t, files.Rename("/test/other", "/test/final"))
	log := events()
	require.Len(t, log, 5)
	require.Equal(t, "upload", log[0].Action)
	require.Equal(t, "success", log[0].Status)
	require.EqualValues(t, 3, log[0].After.Size)
	require.NotEmpty(t, log[0].After.Checksum)
	for _, failure := range log[1:3] {
		require.Equal(t, "failed", failure.Status)
		require.NotEmpty(t, failure.Error)
		require.Equal(t, "/report", failure.Path)
		require.Nil(t, failure.After)
	}
	require.Equal(t, "copy", log[3].Action)
	require.Equal(t, name, log[3].From)
	require.Equal(t, "move", log[4].Action)
	require.Equal(t, "/final", log[4].Path)
}

func TestAuditScanChanges(t *testing.T) {
	files, root := newTestFS(t)
	store := files.(*fsDB).db
	b, err := store.GetBucketByName("test")
	require.NoError(t, err)
	events := captureAudit(t)
	name := filepath.Join(root, "a")
	require.NoError(t, os.WriteFile(name, []byte("old"), 0600))
	require.NoError(t, files.IndexBucket(b.Name))
	require.NoError(t, files.IndexBucket(b.Name))
	log := events()
	require.Len(t, log, 5)
	require.Equal(t, "started", log[0].Status)
	require.Equal(t, "full", log[0].Source)
	require.NotEmpty(t, log[0].ScanID)
	require.Equal(t, log[0].ScanID, log[1].ScanID)
	require.Equal(t, log[0].ScanID, log[2].ScanID)
	require.Equal(t, "added", log[1].Change)
	require.Equal(t, 1, log[2].Counts.Added)
	require.Equal(t, 1, log[4].Counts.Unchanged)

	// Same size and timestamp, but a watcher recheck sees a different hash.
	require.NoError(t, os.WriteFile(name, []byte("new"), 0600))
	stamp := log[1].After.ModTime
	require.NoError(t, os.Chtimes(name, stamp, stamp))
	_, _, err = IndexBucketPaths(store, b, PathChanges{"a": false}, true)
	require.NoError(t, err)
	require.NoError(t, os.Remove(name))
	_, _, err = IndexBucketPaths(store, b, PathChanges{"a": true}, true)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(root, BucketMarkerName)))
	require.ErrorIs(t, files.IndexBucket(b.Name), ErrBucketOffline)
	log = events()[5:]
	require.Len(t, log, 8)
	require.Equal(t, "incremental", log[1].Source)
	require.Equal(t, "modified", log[1].Change)
	require.NotEqual(t, log[1].Before.Checksum, log[1].After.Checksum)
	require.Equal(t, 1, log[2].Counts.Modified)
	require.Equal(t, "removed", log[4].Change)
	require.Equal(t, log[1].After, log[4].Before)
	require.Equal(t, 1, log[5].Counts.Removed)
	require.Equal(t, "failed", log[7].Status)
	require.NotEmpty(t, log[7].Error)
	require.Zero(t, log[7].Counts.Removed)
}
