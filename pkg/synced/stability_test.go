package synced

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestBackupKeepsPreviousVersionDuringCopy(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		t.Run(map[bool]string{false: "mirror", true: "encrypted"}[encrypted], func(t *testing.T) {
			root, target := t.TempDir(), t.TempDir()
			src := filepath.Join(root, "movie")
			key, err := GenerateKey()
			require.NoError(t, err)
			s, err := NewService(&Config{Location: root, Encrypt: EncryptConfig{Key: key}, Target: []Target{{Location: target, Encrypted: encrypted}}})
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(src, []byte("previous"), 0600))
			require.NoError(t, s.Sync())
			manifest := filepath.Join(target, ".sync", "latest", "index")
			before, err := os.ReadFile(manifest)
			require.NoError(t, err)
			f, err := os.Create(src)
			require.NoError(t, err)
			stop, done := make(chan struct{}), make(chan error, 1)
			go func() {
				for {
					if _, err := f.Write([]byte("copying")); err != nil {
						done <- err
						return
					}
					select {
					case <-stop:
						done <- f.Close()
						return
					case <-time.After(25 * time.Millisecond):
					}
				}
			}()
			err = s.Sync()
			close(stop)
			require.NoError(t, <-done)
			require.ErrorIs(t, err, fs.ErrFileChanging)
			after, err := os.ReadFile(manifest)
			require.NoError(t, err)
			require.Equal(t, before, after)
			output := target
			if encrypted {
				output = t.TempDir()
				_, err = s.Restore(target, output)
				require.NoError(t, err)
			}
			bytes, err := os.ReadFile(filepath.Join(output, "movie"))
			require.NoError(t, err)
			require.Equal(t, "previous", string(bytes))
			require.NoError(t, s.Sync())
		})
	}
}
