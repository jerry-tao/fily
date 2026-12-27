package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestBucketRootConfinesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	base := t.TempDir()
	bucketDir := filepath.Join(base, "bucket")
	outsideDir := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(bucketDir, 0o755))
	require.NoError(t, os.MkdirAll(outsideDir, 0o755))

	secretFile := filepath.Join(outsideDir, "secret.txt")
	require.NoError(t, os.WriteFile(secretFile, []byte("top-secret"), 0o600))

	insideFile := filepath.Join(bucketDir, "hello.txt")
	require.NoError(t, os.WriteFile(insideFile, []byte("hello"), 0o600))

	// Relative internal symlink is permitted by os.Root.
	require.NoError(t, os.Symlink("hello.txt", filepath.Join(bucketDir, "internal-link.txt")))
	// Escaping symlinks (both relative and absolute) must be blocked.
	require.NoError(t, os.Symlink(filepath.Join("..", "outside", "secret.txt"), filepath.Join(bucketDir, "escape-rel.txt")))
	require.NoError(t, os.Symlink(secretFile, filepath.Join(bucketDir, "escape-abs.txt")))
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(bucketDir, "escape-dir")))

	// Normal file and internal relative symlink work.
	f, err := OpenInBucket(bucketDir, "/hello.txt")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	f, err = OpenInBucket(bucketDir, "/internal-link.txt")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	// Escaping symlinks are blocked on Open, Stat, Hash, and VerifyPathInBucket.
	for _, escaped := range []string{"/escape-rel.txt", "/escape-abs.txt"} {
		_, err := OpenInBucket(bucketDir, escaped)
		require.Error(t, err, "expected OpenInBucket to block %s", escaped)

		_, err = StatInBucket(bucketDir, escaped)
		require.Error(t, err, "expected StatInBucket to block %s", escaped)

		_, err = HashInBucket(bucketDir, escaped)
		require.Error(t, err, "expected HashInBucket to block %s", escaped)

		_, err = VerifyPathInBucket(bucketDir, filepath.Join(bucketDir, escaped))
		require.ErrorIs(t, err, ErrPathNotAllowed)
	}

	// MkdirAllInBucket must refuse to create folders through an escaping symlink.
	err = MkdirAllInBucket(bucketDir, "/escape-dir/nested/pwn", 0o755)
	require.Error(t, err)
	_, statErr := os.Stat(filepath.Join(outsideDir, "nested"))
	require.True(t, os.IsNotExist(statErr))

	// RemoveAllInBucket unlinks the symlink itself without deleting outsideDir or secretFile.
	require.NoError(t, RemoveAllInBucket(bucketDir, "/escape-dir"))
	require.FileExists(t, secretFile)
	_, statErr = os.Lstat(filepath.Join(bucketDir, "escape-dir"))
	require.True(t, os.IsNotExist(statErr))

	// RemoveAllInBucket refuses to delete the bucket root itself.
	require.ErrorIs(t, RemoveAllInBucket(bucketDir, "/"), os.ErrPermission)
	require.DirExists(t, bucketDir)
}

func TestIndexAndOpenRejectEscapingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	base := t.TempDir()
	bucketDir := filepath.Join(base, "bucket")
	outsideDir := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(bucketDir, 0o755))
	require.NoError(t, os.MkdirAll(outsideDir, 0o755))

	secretFile := filepath.Join(outsideDir, "secret.txt")
	require.NoError(t, os.WriteFile(secretFile, []byte("secret"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(bucketDir, "ok.txt"), []byte("ok"), 0o600))
	require.NoError(t, os.Symlink(secretFile, filepath.Join(bucketDir, "leak.txt")))

	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()

	b := &db.Bucket{Name: "docs", Location: bucketDir}
	b.MarkerID, err = BindBucketMarker(bucketDir, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(b))

	// Even in lazy-hash mode (hashAll=false), indexing must reject the escaping symlink.
	fsys := NewFSWithHashPolicy(database, func() bool { return false })
	err = fsys.IndexBucket(b.Name)
	require.ErrorIs(t, err, IndexFailures(1))

	// Even if a malicious row existed in DB pointing to leak.txt, Open and Stat must fail via os.Root.
	require.NoError(t, database.CreateFile(&db.File{
		BucketID: b.ID, Name: "leak.txt", Directory: "/", Path: "/leak.txt",
	}))
	_, err = fsys.Open("/docs/leak.txt")
	require.Error(t, err)
	_, err = fsys.Stat("/docs/leak.txt")
	require.Error(t, err)

	// Legitimate file in the same bucket still opens cleanly.
	f, err := fsys.Open("/docs/ok.txt")
	require.NoError(t, err)
	require.NoError(t, f.Close())
}
