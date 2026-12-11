package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

func TestEncryptedBackupCLI(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "fily")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", exe, "./cmd")
	build.Dir = ".."
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command(exe, append([]string{"sync"}, args...)...)
		cmd.Dir = root
		return cmd.CombinedOutput()
	}
	key := func() string {
		out, err := run("key")
		require.NoError(t, err)
		return strings.TrimPrefix(strings.TrimSpace(string(out)), "Key: ")
	}
	config := func(name string, c synced.Config) string {
		filename := filepath.Join(root, name+".json")
		data, err := json.Marshal(c)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filename, data, 0o600))
		return filename
	}
	source := filepath.Join(root, "source")
	backup := filepath.Join(root, "backup")
	base := synced.Config{Encrypt: synced.EncryptConfig{Key: key()}}
	legacyRecovery := config("recovery", base)
	recovery := filepath.Join(root, "recovery.txt")
	require.NoError(t, os.WriteFile(recovery, []byte(base.Encrypt.Key), 0o600))
	badKey := config("wrong", synced.Config{Encrypt: synced.EncryptConfig{Key: key()}})
	base.Location = source
	base.Target = []synced.Target{{Location: backup, Encrypted: true}}
	backupConfig := config("backup", base)
	require.NoError(t, os.MkdirAll(filepath.Join(source, "empty-dir"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(source, "nested"), 0o755))
	contents := map[string][]byte{
		"a.txt": []byte("first file"), "empty": {}, "nested/z.bin": bytes.Repeat([]byte("12345678"), 300000),
	}
	for name, data := range contents {
		require.NoError(t, os.WriteFile(filepath.Join(source, name), data, 0o600))
	}
	out, err = run("-c", backupConfig)
	require.NoError(t, err, string(out))
	// The recovery process has no source directory or access to the backup config.
	require.NoError(t, os.RemoveAll(source))
	require.NoError(t, os.Remove(backupConfig))
	out, err = run("index", "-c", recovery, backup)
	require.NoError(t, err, string(out))
	out, err = run("index", "-c", legacyRecovery, backup)
	require.NoError(t, err, string(out))

	reader, err := synced.NewService(&synced.Config{Encrypt: base.Encrypt})
	require.NoError(t, err)
	index, err := reader.ReadIndex(backup)
	require.NoError(t, err)
	objects := map[string]string{}
	for _, item := range index.Items {
		if !item.IsDir {
			objects[item.Path] = filepath.Join(backup, item.Target)
		}
	}
	last := objects["nested/z.bin"]
	single := filepath.Join(root, "decrypted.txt")
	out, err = run("decrypt", "-c", recovery, objects["a.txt"], single)
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(single)
	require.NoError(t, err)
	require.Equal(t, contents["a.txt"], data)
	manifest := filepath.Join(backup, ".sync", "latest", "index")
	read := func(t *testing.T, name string) []byte {
		t.Helper()
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		return data
	}
	t.Run("offline-source", func(t *testing.T) {
		dst := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dst, "a.txt"), []byte("old"), 0o600))
		out, err := run("restore", "-c", recovery, backup, dst)
		require.NoError(t, err, string(out))
		for name, data := range contents {
			require.Equal(t, data, read(t, filepath.Join(dst, name)))
		}
		require.DirExists(t, filepath.Join(dst, "empty-dir"))
	})

	flipLast := func(data []byte) []byte { data[len(data)-1] ^= 1; return data }
	tests := []struct {
		name, config, damaged string
		change                func([]byte) []byte
	}{
		{"wrong-key", badKey, "", nil},
		{"damaged-index", recovery, manifest, flipLast},
		{"truncated-index", recovery, manifest, func(b []byte) []byte { return b[:len(b)-1] }},
		{"damaged-last-file", recovery, last, flipLast},
		{"appended-file", recovery, last, func(b []byte) []byte { return append(b, 0) }},
		{"appended-index", recovery, manifest, func(b []byte) []byte { return append(b, 0) }},
		{"unsupported-index", recovery, manifest, func([]byte) []byte { return []byte("legacy-index") }},
		{"truncated-last-file", recovery, last, func(b []byte) []byte { return b[:len(b)-(1<<20)] }},
		{"missing-last-file", recovery, last, nil},
		{"swapped-valid-object", recovery, last, func([]byte) []byte { return read(t, objects["a.txt"]) }},
		{"wrong-object-type", recovery, manifest, func([]byte) []byte { return read(t, objects["a.txt"]) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.damaged != "" {
				original := read(t, tc.damaged)
				t.Cleanup(func() { require.NoError(t, os.WriteFile(tc.damaged, original, 0o600)) })
				if tc.change == nil {
					require.NoError(t, os.Remove(tc.damaged))
				} else {
					require.NoError(t, os.WriteFile(tc.damaged, tc.change(bytes.Clone(original)), 0o600))
				}
			}
			dst := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dst, "nested"), 0o755))
			sentinel := []byte("keep existing bytes")
			for _, name := range []string{"a.txt", "nested/z.bin"} {
				require.NoError(t, os.WriteFile(filepath.Join(dst, name), sentinel, 0o600))
			}
			_, err := run("restore", "-c", tc.config, backup, dst)
			require.Error(t, err)
			for _, name := range []string{"a.txt", "nested/z.bin"} {
				require.Equal(t, sentinel, read(t, filepath.Join(dst, name)))
			}
			entries, err := os.ReadDir(dst)
			require.NoError(t, err)
			require.Len(t, entries, 2)
			if tc.name == "wrong-key" || tc.name == "damaged-last-file" {
				target := filepath.Join(dst, "a.txt")
				_, err := run("decrypt", "-c", tc.config, last, target)
				require.Error(t, err)
				require.Equal(t, sentinel, read(t, target))
			}
		})
	}
}
