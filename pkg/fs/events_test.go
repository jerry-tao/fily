package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestFileEventsLifecycleAndDeduplication(t *testing.T) {
	// Events must record even when audit logging is disabled.
	audit.Disable()

	store, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	bucketDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bucketDir, "existing.txt"), []byte("preexisting"), 0o600))

	markerID, err := BindBucketMarker(bucketDir, "")
	require.NoError(t, err)
	bucket := &db.Bucket{Name: "docs", Location: bucketDir, MarkerID: markerID}
	require.NoError(t, store.CreateBucket(bucket))

	files := NewFSWithHashPolicy(store, func() bool { return true })
	ctx := context.Background()

	// 1. Initial full bucket index must NOT emit events for pre-existing files.
	require.NoError(t, files.IndexBucket(bucket.Name))
	page, err := store.ListFileEvents(ctx, db.FileEventQuery{After: 0})
	require.NoError(t, err)
	require.Empty(t, page.Events)
	cursor := page.NextCursor

	// 2. Upload a new file via API actor -> created.
	apiFS := WithActor(files, audit.Actor{Source: "api", AccountID: 1, TokenID: 2})
	f, err := apiFS.Create("/docs/upload.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceAPI, page.Events[0].Source)
	require.Equal(t, bucket.ID, page.Events[0].BucketID)
	require.Equal(t, "docs", page.Events[0].Bucket)
	require.Equal(t, "/upload.txt", page.Events[0].Path)
	require.Equal(t, int64(5), page.Events[0].Size)
	require.NotEmpty(t, page.Events[0].Checksum)
	cursor = page.NextCursor

	// 3. Simulated fsnotify incremental index right after upload -> NO duplicate event.
	_, retry, err := IndexBucketPaths(store, bucket, PathChanges{"upload.txt": false}, true)
	require.NoError(t, err)
	require.Empty(t, retry)
	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Empty(t, page.Events)

	// 4. Overwrite existing file via Web actor -> modified.
	webFS := WithActor(files, audit.Actor{Source: "web", AccountID: 1})
	f, err = webFS.Create("/docs/upload.txt")
	require.NoError(t, err)
	_, err = f.Write([]byte("hello world"))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventModified, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceWeb, page.Events[0].Source)
	require.Equal(t, "/upload.txt", page.Events[0].Path)
	require.Equal(t, int64(11), page.Events[0].Size)
	cursor = page.NextCursor

	// 5. Create directory + move file into directory -> created (isDir) + moved.
	require.NoError(t, webFS.MkdirAll("/docs/archive", 0o755))
	require.NoError(t, webFS.Move("/docs/upload.txt", "/docs/archive"))

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.True(t, page.Events[0].IsDir)
	require.Equal(t, "/archive", page.Events[0].Path)

	require.Equal(t, db.FileEventMoved, page.Events[1].Type)
	require.Equal(t, "/upload.txt", page.Events[1].FromPath)
	require.Equal(t, "/archive/upload.txt", page.Events[1].Path)
	require.Equal(t, bucket.ID, page.Events[1].FromBucketID)
	require.Equal(t, "docs", page.Events[1].FromBucket)
	cursor = page.NextCursor

	// 6. Remove directory recursively -> deleted for dir and child.
	require.NoError(t, apiFS.RemoveAll("/docs/archive"))
	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, db.FileEventDeleted, page.Events[0].Type)
	require.Equal(t, "/archive", page.Events[0].Path)
	require.Equal(t, db.FileEventDeleted, page.Events[1].Type)
	require.Equal(t, "/archive/upload.txt", page.Events[1].Path)
	cursor = page.NextCursor

	// 7. External local disk create / modify / delete via watch (IndexBucketPaths).
	diskFile := filepath.Join(bucketDir, "local.txt")
	require.NoError(t, os.WriteFile(diskFile, []byte("v1"), 0o600))
	_, retry, err = IndexBucketPaths(store, bucket, PathChanges{"local.txt": false}, true)
	require.NoError(t, err)
	require.Empty(t, retry)

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceWatch, page.Events[0].Source)
	require.Equal(t, "/local.txt", page.Events[0].Path)
	cursor = page.NextCursor

	require.NoError(t, os.WriteFile(diskFile, []byte("v2-updated"), 0o600))
	future := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(diskFile, future, future))
	_, retry, err = IndexBucketPaths(store, bucket, PathChanges{"local.txt": false}, true)
	require.NoError(t, err)
	require.Empty(t, retry)

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventModified, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceWatch, page.Events[0].Source)
	cursor = page.NextCursor

	require.NoError(t, os.Remove(diskFile))
	_, retry, err = IndexBucketPaths(store, bucket, PathChanges{"local.txt": true}, true)
	require.NoError(t, err)
	require.Empty(t, retry)

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventDeleted, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceWatch, page.Events[0].Source)
	cursor = page.NextCursor

	// 8. Subsequent full scan detects an external file -> created with source=scan.
	require.NoError(t, os.WriteFile(filepath.Join(bucketDir, "scanned.txt"), []byte("scan"), 0o600))
	require.NoError(t, files.IndexBucket(bucket.Name))

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceScan, page.Events[0].Source)
	require.Equal(t, "/scanned.txt", page.Events[0].Path)
	cursor = page.NextCursor

	// 9. WebDAV MKCOL, PUT, MOVE, COPY emit source=webdav.
	dav := ToWebDAVFileSystem(files).(DAVBuckets).WithActor(audit.Actor{Source: "webdav", AccountID: 1})
	require.NoError(t, dav.Mkdir(ctx, "/docs/davdir", 0o755))

	wFile, err := dav.OpenFile(ctx, "/docs/davdir/a.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	require.NoError(t, err)
	_, err = wFile.Write([]byte("dav"))
	require.NoError(t, err)
	require.NoError(t, wFile.Close())

	moveTx, err := dav.BeginTransfer("MOVE", "/docs/davdir/a.txt", "/docs/davdir/b.txt")
	require.NoError(t, err)
	require.NoError(t, moveTx.Rename(ctx, "/docs/davdir/a.txt", "/docs/davdir/b.txt"))
	moveTx.Close()

	page, err = store.ListFileEvents(ctx, db.FileEventQuery{After: cursor})
	require.NoError(t, err)
	require.Len(t, page.Events, 3)
	require.Equal(t, db.FileEventCreated, page.Events[0].Type)
	require.Equal(t, db.FileEventSourceWebDAV, page.Events[0].Source)
	require.Equal(t, "/davdir", page.Events[0].Path)
	require.True(t, page.Events[0].IsDir)

	require.Equal(t, db.FileEventCreated, page.Events[1].Type)
	require.Equal(t, db.FileEventSourceWebDAV, page.Events[1].Source)
	require.Equal(t, "/davdir/a.txt", page.Events[1].Path)

	require.Equal(t, db.FileEventMoved, page.Events[2].Type)
	require.Equal(t, db.FileEventSourceWebDAV, page.Events[2].Source)
	require.Equal(t, "/davdir/a.txt", page.Events[2].FromPath)
	require.Equal(t, "/davdir/b.txt", page.Events[2].Path)
}
