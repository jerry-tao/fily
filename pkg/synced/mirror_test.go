package synced

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMirrorChanges(t *testing.T) {
	for _, scenario := range []string{"case", "missing", "nested", "history", "link", "index", "wrong file", "overlap", "tree", "foreign child"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			src, dst := t.TempDir(), t.TempDir()
			ver := 0
			if scenario == "nested" || scenario == "tree" || scenario == "index" {
				ver = -1
			}
			if scenario == "history" {
				ver = 1
			}
			name := "file"
			if scenario == "nested" || scenario == "tree" || scenario == "foreign child" {
				name = "nested/file"
				require.NoError(t, os.Mkdir(filepath.Join(src, "nested"), 0700))
			}
			if scenario == "index" {
				name = "index"
			}
			if scenario == "overlap" {
				dst = filepath.Join(src, "backup")
			}
			put := func(s string) { require.NoError(t, os.WriteFile(filepath.Join(src, name), []byte(s), 0600)) }
			put("one")
			if scenario == "link" {
				err := os.Symlink("file", filepath.Join(src, "shortcut"))
				if runtime.GOOS == "windows" && err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
				require.NoError(t, err)
			}
			s, e := NewService(&Config{Location: src, Target: []Target{{Location: dst, Version: ver}}})
			require.NoError(t, e)
			if scenario == "overlap" {
				require.ErrorContains(t, s.Sync(), "overlapping")
				require.NoDirExists(t, dst)
				return
			}
			require.NoError(t, s.Sync())
			if scenario == "link" {
				require.NoFileExists(t, filepath.Join(dst, "shortcut"))
			}
			switch scenario {
			case "case":
				require.NoError(t, os.Rename(filepath.Join(src, "file"), filepath.Join(src, "File")))
				name = "File"
			case "missing":
				require.NoError(t, os.Remove(filepath.Join(dst, "file")))
			case "tree", "foreign child":
				if scenario == "foreign child" {
					require.NoError(t, os.WriteFile(filepath.Join(dst, "nested", "independent.txt"), []byte("other"), 0600))
				}
				require.NoError(t, os.RemoveAll(filepath.Join(src, "nested")))
				err := s.Sync()
				if scenario == "foreign child" {
					require.NoError(t, err)
					require.FileExists(t, filepath.Join(dst, "nested", "independent.txt"))
					return
				}
				require.NoError(t, err)
				require.NoDirExists(t, filepath.Join(dst, "nested"))
				return
			case "nested":
				require.NoError(t, os.Remove(filepath.Join(src, name)))
			case "history", "index":
				put("second")
			case "wrong file":
				require.NoError(t, os.WriteFile(filepath.Join(dst, "file"), []byte("bad copy"), 0600))
			}
			require.NoError(t, s.Sync())
			if scenario == "history" {
				put("third version")
				require.NoError(t, s.Sync())
				entries, err := os.ReadDir(filepath.Join(dst, ".sync"))
				require.NoError(t, err)
				require.Len(t, entries, 2)
				for _, entry := range entries {
					if entry.Name() != "latest" {
						b, err := os.ReadFile(filepath.Join(dst, ".sync", entry.Name(), "file"))
						require.NoError(t, err)
						require.Equal(t, "second", string(b))
					}
				}
			}
			if scenario == "index" {
				_, err := s.readPlainIndex(filepath.Join(dst, ".sync", "latest"))
				require.NoError(t, err)
			}
			if scenario == "nested" {
				require.NoFileExists(t, filepath.Join(dst, name))
			}
			if scenario != "nested" {
				b, err := os.ReadFile(filepath.Join(dst, name))
				require.NoError(t, err, fmt.Sprintf("missing %s after sync", name))
				a, err := os.ReadFile(filepath.Join(src, name))
				require.NoError(t, err)
				require.Equal(t, string(a), string(b))
			}
		})
	}
}

func TestEncryptedRepairsTruncatedObject(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	key, e := GenerateKey()
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(src, "file"), []byte("data"), 0600))
	s, e := NewService(&Config{Location: src, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: dst, Encrypted: true}}})
	require.NoError(t, e)
	require.NoError(t, s.Sync())
	idx, e := s.ReadIndex(dst)
	require.NoError(t, e)
	require.NoError(t, os.Truncate(filepath.Join(dst, idx.Items[0].Target), 0))
	require.NoError(t, s.Sync())
	output := t.TempDir()
	_, e = s.Restore(dst, output)
	require.NoError(t, e)
	data, e := os.ReadFile(filepath.Join(output, "file"))
	require.NoError(t, e)
	require.Equal(t, "data", string(data))
}

func TestRestoreConflictingSpellings(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	key, e := GenerateKey()
	require.NoError(t, e)
	s, e := NewService(&Config{Location: src, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: dst, Encrypted: true}}})
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(src, "One"), []byte("Upper"), 0600))
	require.NoError(t, s.Sync())
	idx, e := s.ReadIndex(dst)
	require.NoError(t, e)
	first := idx.Items[0]
	require.NoError(t, os.Remove(filepath.Join(src, "One")))
	require.NoError(t, os.WriteFile(filepath.Join(src, "one"), []byte("lower"), 0600))
	s.config.Target[0].Version = -1
	require.NoError(t, s.Sync())
	idx, e = s.ReadIndex(dst)
	require.NoError(t, e)
	// Simulate a backup from a case-sensitive source using two real objects.
	idx.Items = append(idx.Items, first)
	require.NoError(t, s.writeIndex(filepath.Join(dst, ".sync/latest/index"), idx))
	dest := t.TempDir()
	result, e := s.Restore(dst, dest)
	if e != nil {
		require.ErrorIs(t, e, os.ErrExist)
		files, err := os.ReadDir(dest)
		require.NoError(t, err)
		require.Empty(t, files)
		return
	}
	files, e := os.ReadDir(dest)
	require.NoError(t, e)
	require.Len(t, result.Items, 2)
	require.Len(t, files, len(result.Items))
}

func TestNewMirrorRejectsUnrelatedFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "notes"), []byte("source"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dst, "notes"), []byte("unrelated"), 0600))
	s, e := NewService(&Config{Location: src, Target: []Target{{Location: dst}}})
	require.NoError(t, e)
	require.ErrorIs(t, s.Sync(), ErrNonEmptyMirror)
	got, e := os.ReadFile(filepath.Join(dst, "notes"))
	require.NoError(t, e)
	require.Equal(t, "unrelated", string(got))
}

func TestRejectInvalidRetention(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NotPanics(t, func() {
		s, e := NewService(&Config{Location: src, Target: []Target{{Location: dst, Version: -2}}})
		if e == nil {
			require.Error(t, s.Sync())
		}
	})
}

func TestMirrorRollsBackPublishConflict(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	s, err := NewService(&Config{Location: src, Target: []Target{{Location: dst, Version: 1}}})
	require.NoError(t, err)
	put := func(dir, name, value string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(value), 0600))
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dst, name))
		require.NoError(t, err)
		return string(b)
	}
	put(src, "a", "original")
	require.NoError(t, s.Sync())
	old := read(".sync/latest/index")
	put(src, "a", "replaced")
	put(src, "z", "another")
	put(dst, "z", "personal")
	require.ErrorIs(t, s.Sync(), os.ErrExist)
	require.Equal(t, old, read(".sync/latest/index"))
	require.Equal(t, "original", read("a"))
	require.Equal(t, "personal", read("z"))
	require.NoError(t, os.Remove(filepath.Join(dst, "z")))
	require.NoError(t, s.Sync())
	require.Equal(t, "replaced", read("a"))
}

func TestVerifyRepairsSameSizeSameTime(t *testing.T) {
	for _, encrypted := range []bool{true, false} {
		t.Run(fmt.Sprint(encrypted), func(t *testing.T) {
			t.Parallel()
			src, dst := t.TempDir(), t.TempDir()
			key, err := GenerateKey()
			require.NoError(t, err)
			s, err := NewService(&Config{Location: src, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: dst, Encrypted: encrypted, Verify: true}}})
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(src, "data"), []byte("original"), 0600))
			require.NoError(t, s.Sync())
			name := "data"
			if encrypted {
				idx, err := s.ReadIndex(dst)
				require.NoError(t, err)
				name = idx.Items[0].Target
			}
			file := filepath.Join(dst, name)
			info, err := os.Stat(file)
			require.NoError(t, err)
			bytes, err := os.ReadFile(file)
			require.NoError(t, err)
			bytes[len(bytes)-1] ^= 1
			require.NoError(t, os.WriteFile(file, bytes, 0600))
			require.NoError(t, os.Chtimes(file, info.ModTime(), info.ModTime()))
			require.NoError(t, s.Sync())
			output := dst
			if encrypted {
				output = t.TempDir()
				_, err = s.Restore(dst, output)
				require.NoError(t, err)
			}
			got, err := os.ReadFile(filepath.Join(output, "data"))
			require.NoError(t, err)
			require.Equal(t, "original", string(got))
		})
	}
}
