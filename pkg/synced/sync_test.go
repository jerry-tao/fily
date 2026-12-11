package synced

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	fs2 "github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testSyncKey(t *testing.T) string {
	t.Helper()
	key, err := GenerateKey()
	require.NoError(t, err)
	return key
}

func TestNewServiceReturnsServiceInstance(t *testing.T) {
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: t.TempDir(),
		Target:   []Target{},
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if service == nil {
		t.Error("expected service instance, got nil")
	}
}

func TestNewServiceReturnsErrorForInvalidKey(t *testing.T) {
	config := &Config{
		Encrypt: EncryptConfig{
			Key: "invalidkey",
		},
		Location: t.TempDir(),
		Target:   []Target{},
	}

	service, err := NewService(config)
	if err == nil {
		t.Error("expected error for invalid key, got nil")
	}
	if service != nil {
		t.Error("expected nil service, got instance")
	}
}

func TestSyncCreatesIndexFiles(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "file1"), []byte("test"), 0o600))
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: source,
		Target: []Target{
			{Location: target, Encrypted: false, Version: 0},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSyncHandlesHiddenFiles(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, ".file1"), []byte("test"), 0o600))
	require.NoError(t, fs2.MakeHidden(filepath.Join(source, ".file1")))
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: source,
		Target: []Target{
			{Location: target, Encrypted: false, Version: 0},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ".file1")); !os.IsNotExist(err) {
		t.Error("expected hidden file to be ignored, but it exists")
	}
}

func TestSyncHandlesEncryption(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "file1"), []byte("test"), 0o600))
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: source,
		Target: []Target{
			{Location: target, Encrypted: true, Version: 0},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSyncHandlesVersion(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "file1"), []byte("test"), 0o600))
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: source,
		Target: []Target{
			{Location: target, Encrypted: false, Version: 1},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	f, err := os.OpenFile(filepath.Join(source, "file1"), os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	_, err = f.Write([]byte("append"))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	f.Close()

	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, "file1")); os.IsNotExist(err) {
		t.Error("expected file to be copied, but it does not exist")
	}
	var found bool

	if err := filepath.Walk(filepath.Join(target, ".sync"), func(path string, info fs.FileInfo, err error) error {
		if filepath.Base(path) == "file1" {
			found = true
			data, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if string(data) != "test" {
				t.Errorf("expected file to contain 'test', got %v", string(data))
			}
		}
		return nil
	}); err != nil {
		t.Error("unexpected err:", err)
	}

	if !found {
		t.Error("expected to found old file")
	}

	f, err = os.Open(filepath.Join(target, "file1"))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if string(data) != "testappend" {
		t.Errorf("expected file to contain 'testappend', got %v", string(data))
	}
	f.Close()
}

func TestSyncHandlesEncryptVersion(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "file"), []byte("test"), 0o600))
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: source,
		Target: []Target{
			{Location: target, Encrypted: true, Version: 1},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	for i := 0; i < 10; i++ {
		// TODO otherwise the filename will be the same,consider use millsecond
		file, err := os.OpenFile(filepath.Join(source, "file"), os.O_APPEND|os.O_WRONLY, 0o644)
		require.NoError(t, err)
		_, err = file.Write([]byte("append"))
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		assert.NoError(t, file.Close())
		err = service.Sync()
		assert.NoError(t, err, i)
	}

	dirs, err := os.ReadDir(filepath.Join(target, ".sync", "v2-history"))
	assert.NoError(t, err)
	assert.Len(t, dirs, 1)
}

func TestSyncHandlesErrorsDuringWalk(t *testing.T) {
	config := &Config{
		Encrypt: EncryptConfig{
			Key: testSyncKey(t),
		},
		Location: filepath.Join(t.TempDir(), "missing"),
		Target: []Target{
			{Location: t.TempDir(), Encrypted: false, Version: 0},
		},
	}
	service, err := NewService(config)
	require.NoError(t, err)
	err = service.Sync()
	if err == nil {
		t.Error("expected error during filepath walk, got nil")
	}
}

func TestEncryptedFileRoundTrip(t *testing.T) {
	key, err := GenerateKey()
	require.NoError(t, err)
	s, err := NewService(&Config{Encrypt: EncryptConfig{Key: key}})
	require.NoError(t, err)
	root := t.TempDir()
	plain := []byte("a file to restore")
	checksum, err := fs2.XXHash(bytes.NewReader(plain))
	require.NoError(t, err)
	meta := Metadata{Version: encryptVersion, Path: "notes.txt", Size: int64(len(plain)), Checksum: hex.EncodeToString(checksum)}
	src, blob, dst := filepath.Join(root, "source"), filepath.Join(root, "blob"), filepath.Join(root, "restored")
	require.NoError(t, os.WriteFile(src, plain, 0o600))
	require.NoError(t, s.EncryptCopy(meta, src, blob))
	first, err := os.ReadFile(blob)
	require.NoError(t, err)
	require.NoError(t, s.EncryptCopy(meta, src, blob))
	second, err := os.ReadFile(blob)
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	got, name, err := s.DecryptCopy(blob, dst)
	require.NoError(t, err)
	require.Equal(t, meta, *got)
	require.Equal(t, dst, name)
	content, err := os.ReadFile(dst)
	require.NoError(t, err)
	require.Equal(t, plain, content)

	meta.Checksum = "incorrect"
	require.ErrorIs(t, s.EncryptCopy(meta, src, blob), ErrChecksumNotMatch)
	require.Error(t, s.EncryptCopy(meta, src, filepath.Join(root, "missing", "file")))
	after, err := os.ReadFile(blob)
	require.NoError(t, err)
	require.Equal(t, second, after)
	_, _, err = s.DecryptCopy(filepath.Join(root, "missing"), dst)
	require.Error(t, err)
}

func TestIndexAuthenticatesBeyondJSON(t *testing.T) {
	key, err := GenerateKey()
	require.NoError(t, err)
	s, err := NewService(&Config{Encrypt: EncryptConfig{Key: key}})
	require.NoError(t, err)
	root := t.TempDir()
	file := filepath.Join(root, ".sync", "latest", "index")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
	require.NoError(t, s.writeEncrypted(file, indexHeader, func(w io.Writer) error {
		if err := json.NewEncoder(w).Encode(Index{}); err != nil {
			return err
		}
		_, err := w.Write(bytes.Repeat([]byte(" "), 2*segmentSize))
		return err
	}))
	_, err = s.ReadIndex(root)
	require.NoError(t, err)
	st, err := os.Stat(file)
	require.NoError(t, err)
	require.NoError(t, os.Truncate(file, st.Size()-1))
	_, err = s.ReadIndex(root)
	require.Error(t, err)
}

func TestEncryptedSnapshotRetention(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "backup")
	require.NoError(t, os.Mkdir(src, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "keep"), []byte("unchanged"), 0o600))
	key, err := GenerateKey()
	require.NoError(t, err)
	config := &Config{Encrypt: EncryptConfig{Key: key}, Location: src, Target: []Target{{Location: dst, Encrypted: true, Version: 1}}}
	service, err := NewService(config)
	require.NoError(t, err)

	var versions, shared []string
	for _, value := range []string{"one", "two", "three"} {
		require.NoError(t, os.WriteFile(filepath.Join(src, "edit"), []byte(value), 0o600))
		require.NoError(t, service.Sync())
		latest, err := service.ReadIndex(dst)
		require.NoError(t, err)
		for _, item := range latest.Items {
			switch item.Path {
			case "keep":
				shared = append(shared, item.Target)
			case "edit":
				versions = append(versions, item.Target)
			}
		}
	}
	require.Len(t, versions, 3)
	require.Len(t, shared, 3)
	require.Equal(t, shared[0], shared[2])
	require.NoFileExists(t, filepath.Join(dst, versions[0]))
	require.FileExists(t, filepath.Join(dst, versions[1]))
	require.FileExists(t, filepath.Join(dst, versions[2]))
	require.FileExists(t, filepath.Join(dst, shared[0]))

	latest := filepath.Join(dst, ".sync", "latest", "index")
	original, err := os.ReadFile(latest)
	require.NoError(t, err)
	wrongConfig := *config
	wrongConfig.Encrypt.Key, err = GenerateKey()
	require.NoError(t, err)
	wrong, err := NewService(&wrongConfig)
	require.NoError(t, err)
	require.Error(t, wrong.Sync())
	after, err := os.ReadFile(latest)
	require.NoError(t, err)
	require.Equal(t, original, after)
	require.NoError(t, os.Remove(latest))
	require.Error(t, wrong.Sync())
	require.FileExists(t, filepath.Join(dst, versions[2]))
	require.NoFileExists(t, latest)
}
