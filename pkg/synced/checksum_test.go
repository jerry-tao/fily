package synced

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestBackupChecksumSelection(t *testing.T) {
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	bucket := &db.Bucket{Name: "docs", Location: t.TempDir()}
	bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(bucket))
	other := &db.Bucket{Name: "other", Location: t.TempDir()}
	require.NoError(t, store.CreateBucket(other))
	dir := filepath.Join(bucket.Location, "nested")
	require.NoError(t, os.Mkdir(dir, 0700))
	// Deliberately distinguish the cached digest from the bytes on disk.
	cachedSum := []byte("12345678")
	cases := []struct {
		name     string
		bucketID int
		size     int64
		delta    time.Duration
		sum      []byte
	}{
		{"unchanged", bucket.ID, 4, 0, cachedSum},
		{"size", bucket.ID, 3, 0, cachedSum},
		{"mtime", bucket.ID, 4, -time.Second, cachedSum},
		{"null", bucket.ID, 4, 0, nil},
		{"malformed", bucket.ID, 4, 0, []byte("short")},
		{"new", other.ID, 4, 0, cachedSum},
	}
	stamp := time.Unix(1690000000, 0)
	for _, tc := range cases {
		filename := filepath.Join(dir, tc.name)
		require.NoError(t, os.WriteFile(filename, []byte("data"), 0600))
		require.NoError(t, os.Chtimes(filename, stamp, stamp))
		info, err := os.Stat(filename)
		require.NoError(t, err)
		require.NoError(t, store.CreateFile(&db.File{BucketID: tc.bucketID, Path: "/nested/" + tc.name,
			Name: tc.name, Directory: "/nested", Size: tc.size, ModTime: info.ModTime().Add(tc.delta), Checksum: tc.sum}))
	}
	service, err := NewService(&Config{MarkerID: &bucket.MarkerID, Location: bucket.Location, Target: []Target{{Location: t.TempDir()}}})
	require.NoError(t, err)
	cache, err := store.FileChecksums(bucket.ID)
	require.NoError(t, err)
	files, err := service.collectFiles(cache)
	require.NoError(t, err)
	digest, err := fs.Hash("xxh3", filepath.Join(dir, "mtime"))
	require.NoError(t, err)
	// Removing the cache hit after the metadata walk proves the hash selection
	// does not open that file. Cache misses must still read real contents.
	hit := filepath.Join(dir, "unchanged")
	require.NoError(t, os.Remove(hit))
	ready, err := service.filesForTarget(files, nil, nil)
	require.NoError(t, err)
	require.Len(t, ready, len(cases)+1)
	for _, file := range ready {
		switch file.Info.Name() {
		case "nested":
			require.Empty(t, file.Checksum)
		case "unchanged":
			require.Equal(t, hex.EncodeToString(cachedSum), file.Checksum)
		default:
			require.Equal(t, hex.EncodeToString(digest), file.Checksum, file.Rel)
		}
	}
	// A first-time managed backup must still verify actual transfer bytes.
	record, err := store.GetFile(bucket.ID, "/nested/unchanged")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(hit, []byte("data"), 0600))
	require.NoError(t, os.Chtimes(hit, record.ModTime, record.ModTime))
	require.ErrorIs(t, service.SyncBucket(store, bucket.ID), ErrChecksumNotMatch)
}

func TestBackupManifestChecksumReuse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		encrypted bool
	}{{"mirror", false}, {"encrypted", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root, dst := t.TempDir(), t.TempDir()
			key, err := GenerateKey()
			require.NoError(t, err)
			service, err := NewService(&Config{Location: root, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: dst, Encrypted: tc.encrypted}}})
			require.NoError(t, err)
			filename := filepath.Join(root, "doc")
			require.NoError(t, os.WriteFile(filename, []byte("original"), 0600))
			require.NoError(t, service.Sync())
			// A timestamp-only change must advance the manifest even when the
			// same mirror payload or encrypted object can be kept.
			stamp := time.Unix(1690000000, 0)
			require.NoError(t, os.Chtimes(filename, stamp, stamp))
			require.NoError(t, service.Sync())
			var last *Index
			if tc.encrypted {
				last, err = service.ReadIndex(dst)
			} else {
				last, err = service.readPlainIndex(filepath.Join(dst, ".sync", "latest"))
			}
			require.NoError(t, err)
			old := last.byRelativePath(tc.encrypted)
			require.True(t, old["doc"].ModTime.Equal(stamp))
			files, err := service.collectFiles(nil)
			require.NoError(t, err)
			require.NoError(t, os.Remove(filename))
			ready, err := service.filesForTarget(files, last, old)
			require.NoError(t, err)
			require.Equal(t, old["doc"].Checksum, ready[0].Checksum)
			require.Empty(t, files[0].Checksum, "a target's cached hash must stay local to that target")
			last.Source = t.TempDir()
			_, err = service.filesForTarget(files, last, old)
			require.ErrorIs(t, err, os.ErrNotExist)
			last.Source = root
			old["doc"].Checksum = ""
			_, err = service.filesForTarget(files, last, old)
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestManagedBackupCachesMissingHashes(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "encrypted"}[encrypted], func(t *testing.T) {
			store, err := db.Initialize(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			b := &db.Bucket{Name: "docs", Location: t.TempDir()}
			b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
			require.NoError(t, err)
			require.NoError(t, store.CreateBucket(b))
			key, err := GenerateKey()
			require.NoError(t, err)
			target := t.TempDir()
			service, err := NewService(&Config{Location: b.Location, MarkerID: &b.MarkerID, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: target, Encrypted: encrypted}}})
			require.NoError(t, err)
			src := filepath.Join(b.Location, "a.md")
			require.NoError(t, os.WriteFile(filepath.Join(b.Location, "b.md"), []byte("12345"), 0600))
			index := fs.NewFS(store)
			for i, data := range []string{"abc", "abcde", "other"} {
				require.NoError(t, os.WriteFile(src, []byte(data), 0600))
				stamp := time.Unix(1660000000+int64(i), 0)
				require.NoError(t, os.Chtimes(src, stamp, stamp))
				require.NoError(t, index.IndexBucket(b.Name))
				row, err := store.GetFile(b.ID, "/a.md")
				require.NoError(t, err)
				require.Empty(t, row.Checksum)
				require.NoError(t, service.SyncBucket(store, b.ID))
				row, err = store.GetFile(b.ID, "/a.md")
				require.NoError(t, err)
				want, err := fs.Hash("xxh3", src)
				require.NoError(t, err)
				require.Equal(t, want, row.Checksum)
				output := target
				if encrypted {
					output = t.TempDir()
					_, err = service.Restore(target, output)
					require.NoError(t, err)
				}
				got, err := os.ReadFile(filepath.Join(output, "a.md"))
				require.NoError(t, err)
				require.Equal(t, data, string(got))
			}
		})
	}
}
