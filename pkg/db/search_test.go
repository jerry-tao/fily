package db

import (
	"context"
	"path"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFileSearchScopeAndRanking(t *testing.T) {
	store := initTestDatabase(t)
	defer store.Close()
	for _, name := range []string{"Home", "Work"} {
		b := &Bucket{Name: name, Location: name}
		require.NoError(t, store.CreateBucket(b))
		for _, p := range []string{"/", "/a_%!", "/a_%!/合同", "/a_%!/合同/副本.txt", "/a_%!/合同.PDF",
			"/a_%!/租赁合同.pdf", "/a_%!2/合同.PDF", "/axy!/合同.PDF", "/A_%!/other.pdf"} {
			require.NoError(t, store.CreateFile(&File{BucketID: b.ID, Path: p, Name: path.Base(p),
				Directory: path.Dir(p), IsDir: path.Ext(p) == "", Ext: path.Ext(p), Size: 42,
				ModTime: time.Unix(1700000000, 0).In(time.FixedZone("test", 8*3600))}))
		}
	}
	search := FileSearch{Query: "合", Directory: "/a_%!/", BucketID: 1, Limit: 2}
	run := func(wantMore bool, paths ...string) {
		t.Helper()
		page, err := store.SearchFiles(context.Background(), search)
		require.NoError(t, err)
		require.Equal(t, wantMore, page.HasMore)
		var got []string
		for _, f := range page.Items {
			require.Equal(t, search.BucketID, f.BucketID)
			got = append(got, f.Path)
		}
		require.Equal(t, paths, got)
	}
	run(true, "/a_%!/合同", "/a_%!/合同.PDF")
	search.Offset = 2
	run(false, "/a_%!/租赁合同.pdf", "/a_%!/合同/副本.txt")
	search = FileSearch{Query: "合同", BucketID: 2, Limit: 1}
	run(true, "/a_%!/合同")
	search = FileSearch{Query: "  pdf   租赁 ", BucketID: 2, Limit: 50}
	run(false, "/a_%!/租赁合同.pdf")
	search.Query = `a_%!\合同\副本`
	run(false, "/a_%!/合同/副本.txt")
	search.Query = "/"
	search.FoldersOnly = true
	run(false, "/a_%!", "/a_%!/合同")
	search = FileSearch{Query: "pdf", BucketID: 2, Directory: "/a_%!", Extensions: []string{".pdf"}, Limit: 50}
	minSize, maxSize, since := int64(42), int64(42), int64(1700000000)
	search.MinSize, search.MaxSize, search.ModifiedSince = &minSize, &maxSize, &since
	run(false, "/a_%!/合同.PDF", "/a_%!/租赁合同.pdf")
	since++
	run(false)
	since--
	search.MinSize = nil
	maxSize--
	run(false)
	search.MaxSize = nil
	minSize++
	search.MinSize = &minSize
	run(false)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := store.SearchFiles(ctx, FileSearch{Query: "合同", Limit: 50})
	require.ErrorIs(t, err, context.Canceled)
}
