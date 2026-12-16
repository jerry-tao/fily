package db

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFileEventsPaginationFilteringAndPruning(t *testing.T) {
	store, err := Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	ctx := context.Background()

	// Empty database before any events.
	empty, err := store.ListFileEvents(ctx, FileEventQuery{})
	require.NoError(t, err)
	require.Empty(t, empty.Events)
	require.Equal(t, int64(0), empty.NextCursor)
	require.Equal(t, int64(0), empty.LatestCursor)
	require.False(t, empty.HasMore)
	require.False(t, empty.Truncated)

	latestEmpty, err := store.ListFileEvents(ctx, FileEventQuery{Latest: true})
	require.NoError(t, err)
	require.Empty(t, latestEmpty.Events)
	require.Equal(t, int64(0), latestEmpty.NextCursor)

	now := time.Now().UTC().Truncate(time.Millisecond)
	oldTime := now.Add(-48 * time.Hour)
	mod := now.Add(-time.Minute)

	require.NoError(t, store.RecordFileEvents(
		FileEvent{Time: oldTime, Type: FileEventCreated, Source: FileEventSourceAPI, BucketID: 1, Bucket: "docs", Path: "/inbox/a.txt", Size: 10, ModTime: &mod, Checksum: "0102030405060708"},
		FileEvent{Time: now, Type: FileEventCreated, Source: FileEventSourceWeb, BucketID: 1, Bucket: "docs", Path: "/inbox2/b.txt", Size: 20},
		FileEvent{Time: now, Type: FileEventModified, Source: FileEventSourceWatch, BucketID: 2, Bucket: "photos", Path: "/2026/p.jpg", Size: 30},
		FileEvent{Time: now, Type: FileEventMoved, Source: FileEventSourceWebDAV, BucketID: 2, Bucket: "photos", Path: "/archive/a.txt", FromBucketID: 1, FromBucket: "docs", FromPath: "/inbox/a.txt", Size: 10},
		FileEvent{Time: now, Type: FileEventDeleted, Source: FileEventSourceScan, BucketID: 1, Bucket: "docs", Path: "/other/c.txt", Size: 40},
	))

	// after=latest returns current cursor without replaying history.
	latest, err := store.ListFileEvents(ctx, FileEventQuery{Latest: true})
	require.NoError(t, err)
	require.Empty(t, latest.Events)
	require.Equal(t, int64(5), latest.NextCursor)
	require.Equal(t, int64(5), latest.LatestCursor)
	require.False(t, latest.HasMore)
	require.False(t, latest.Truncated)

	// Paginate all events 2 at a time.
	p1, err := store.ListFileEvents(ctx, FileEventQuery{After: 0, Limit: 2})
	require.NoError(t, err)
	require.Len(t, p1.Events, 2)
	require.Equal(t, int64(1), p1.Events[0].ID)
	require.Equal(t, int64(2), p1.Events[1].ID)
	require.Equal(t, "0102030405060708", p1.Events[0].Checksum)
	require.NotNil(t, p1.Events[0].ModTime)
	require.True(t, p1.Events[0].ModTime.Equal(mod))
	require.Equal(t, int64(2), p1.NextCursor)
	require.Equal(t, int64(5), p1.LatestCursor)
	require.True(t, p1.HasMore)
	require.False(t, p1.Truncated)

	p2, err := store.ListFileEvents(ctx, FileEventQuery{After: p1.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Len(t, p2.Events, 2)
	require.Equal(t, int64(3), p2.Events[0].ID)
	require.Equal(t, int64(4), p2.Events[1].ID)
	require.Equal(t, int64(4), p2.NextCursor)
	require.True(t, p2.HasMore)

	p3, err := store.ListFileEvents(ctx, FileEventQuery{After: p2.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Len(t, p3.Events, 1)
	require.Equal(t, int64(5), p3.Events[0].ID)
	require.Equal(t, int64(5), p3.NextCursor)
	require.False(t, p3.HasMore)

	// Directory filter matches /inbox/* and moves out of /inbox, excluding /inbox2/*.
	inbox, err := store.ListFileEvents(ctx, FileEventQuery{BucketID: 1, Directory: "/inbox"})
	require.NoError(t, err)
	require.Len(t, inbox.Events, 2)
	require.Equal(t, int64(1), inbox.Events[0].ID)
	require.Equal(t, int64(4), inbox.Events[1].ID)
	require.Equal(t, FileEventMoved, inbox.Events[1].Type)
	require.Equal(t, "/inbox/a.txt", inbox.Events[1].FromPath)
	require.Equal(t, int64(5), inbox.NextCursor) // Advanced past trailing non-matching event 5.

	// Filter by type and source.
	filtered, err := store.ListFileEvents(ctx, FileEventQuery{
		Types:   []string{FileEventCreated, FileEventModified},
		Sources: []string{FileEventSourceWatch},
	})
	require.NoError(t, err)
	require.Len(t, filtered.Events, 1)
	require.Equal(t, int64(3), filtered.Events[0].ID)
	require.Equal(t, int64(5), filtered.NextCursor)

	// Prune by age (removes event 1, which is 48h old).
	deleted, err := store.PruneFileEvents(0, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted)

	stale, err := store.ListFileEvents(ctx, FileEventQuery{After: 0})
	require.NoError(t, err)
	require.True(t, stale.Truncated)
	require.Len(t, stale.Events, 4)
	require.Equal(t, int64(2), stale.Events[0].ID)

	fresh, err := store.ListFileEvents(ctx, FileEventQuery{After: 1})
	require.NoError(t, err)
	require.False(t, fresh.Truncated)
	require.Len(t, fresh.Events, 4)

	// Prune by maxRows (keep only latest 2 rows: IDs 4 and 5).
	deleted, err = store.PruneFileEvents(2, 0)
	require.NoError(t, err)
	require.Equal(t, int64(2), deleted)

	afterCountPrune, err := store.ListFileEvents(ctx, FileEventQuery{After: 2})
	require.NoError(t, err)
	require.True(t, afterCountPrune.Truncated)
	require.Len(t, afterCountPrune.Events, 2)
	require.Equal(t, int64(4), afterCountPrune.Events[0].ID)
	require.Equal(t, int64(5), afterCountPrune.Events[1].ID)

	// Monotonic AUTOINCREMENT after pruning.
	require.NoError(t, store.RecordFileEvents(FileEvent{
		Type: FileEventCreated, Source: FileEventSourceAPI, BucketID: 1, Bucket: "docs", Path: "/new.txt",
	}))
	next, err := store.ListFileEvents(ctx, FileEventQuery{After: 5})
	require.NoError(t, err)
	require.False(t, next.Truncated)
	require.Len(t, next.Events, 1)
	require.Equal(t, int64(6), next.Events[0].ID)
}

func TestFileEventsInvalidQueries(t *testing.T) {
	store, err := Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	ctx := context.Background()
	cases := []FileEventQuery{
		{After: -1},
		{BucketID: -1},
		{Directory: "/inbox"},
		{BucketID: 1, Directory: "inbox"},
		{BucketID: 1, Directory: "/inbox/../secret"},
		{Types: []string{"unknown"}},
		{Sources: []string{"unknown"}},
		{Limit: MaxFileEventLimit + 1},
	}
	for _, q := range cases {
		_, err := store.ListFileEvents(ctx, q)
		require.ErrorIs(t, err, ErrInvalidValue)
	}
}
