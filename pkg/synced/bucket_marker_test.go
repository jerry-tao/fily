package synced

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestWrongOrMissingSourceMarkerPreservesBackups(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		name := "mirror"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source")
			target := filepath.Join(root, "backup")
			original := filepath.Join(root, "unmounted")
			require.NoError(t, os.Mkdir(source, 0700))
			id, err := fs.BindBucketMarker(source, "")
			require.NoError(t, err)
			key, err := GenerateKey()
			require.NoError(t, err)
			config := Config{Location: source, MarkerID: &id, Encrypt: EncryptConfig{Key: key},
				Target: []Target{{Location: target, Encrypted: encrypted}}}
			service, err := NewService(&config)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(source, "doc"), []byte("original"), 0600))
			require.NoError(t, service.Sync())
			indexPath := filepath.Join(target, ".sync", "latest", "index")
			indexBefore, err := os.ReadFile(indexPath)
			require.NoError(t, err)
			payload := filepath.Join(target, "doc")
			if encrypted {
				idx, err := service.ReadIndex(target)
				require.NoError(t, err)
				require.Len(t, idx.Items, 1)
				payload = filepath.Join(target, idx.Items[0].Target)
			} else {
				require.NoFileExists(t, filepath.Join(target, fs.BucketMarkerName))
			}
			dataBefore, err := os.ReadFile(payload)
			require.NoError(t, err)
			require.NoError(t, os.Rename(source, original))
			require.NoError(t, os.Mkdir(source, 0700))
			for _, wrongDisk := range []bool{false, true} {
				if wrongDisk {
					_, err := fs.BindBucketMarker(source, "")
					require.NoError(t, err)
				}
				require.ErrorIs(t, service.Sync(), fs.ErrBucketOffline)
				// A CLI without a bucket ID must also preserve a managed target.
				cliConfig := config
				cliConfig.MarkerID = nil
				cli, err := NewService(&cliConfig)
				require.NoError(t, err)
				require.ErrorIs(t, cli.Sync(), fs.ErrBucketOffline)
				got, err := os.ReadFile(indexPath)
				require.NoError(t, err)
				require.Equal(t, indexBefore, got)
				got, err = os.ReadFile(payload)
				require.NoError(t, err)
				require.Equal(t, dataBefore, got)
				if !wrongDisk {
					require.NoFileExists(t, filepath.Join(source, fs.BucketMarkerName))
				}
			}
			// A genuine empty source with its original marker still propagates deletions.
			require.NoError(t, os.RemoveAll(source))
			require.NoError(t, os.Rename(original, source))
			require.NoError(t, os.Remove(filepath.Join(source, "doc")))
			require.NoError(t, service.Sync())
			require.NoFileExists(t, payload)
		})
	}
}
