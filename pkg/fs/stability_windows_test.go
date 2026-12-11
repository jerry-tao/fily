package fs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPausedWindowsWriter(t *testing.T) {
	name := filepath.Join(t.TempDir(), "large-file")
	writer, err := os.Create(name)
	require.NoError(t, err)
	t.Cleanup(func() { writer.Close() })
	_, err = writer.Write([]byte("first half"))
	require.NoError(t, err)
	before, err := os.Lstat(name)
	require.NoError(t, err)
	_, err = OpenFileVersion(name, before)
	require.ErrorIs(t, err, ErrFileChanging)
	require.NoError(t, writer.Close())
	after, err := os.Lstat(name)
	require.NoError(t, err)
	reader, err := OpenFileVersion(name, after)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
}
