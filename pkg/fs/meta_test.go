package fs

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDBF(t *testing.T) {
	file, err := tf.Create("/test/read.txt")
	assert.NoError(t, err)
	file.Write([]byte("hello world"))
	file.Close()

	file, err = tf.Open("/test/read.txt")
	assert.NoError(t, err)

	// TODO should have error
	dirs, err := file.Readdir(0)
	assert.NoError(t, err)
	assert.Equal(t, 0, len(dirs))

	info, err := file.Stat()
	assert.NoError(t, err)
	assert.Equal(t, "read.txt", info.Name())
	assert.Equal(t, int64(11), info.Size())
	// todo not same on windows
	//assert.Equal(t, os.FileMode(0o644), info.Mode())
	assert.False(t, info.IsDir())
	assert.Greater(t, info.ModTime().Unix(), int64(0))

	assert.Greater(t, len(file.Checksum()), 0)

}

func TestDBFDir(t *testing.T) {
	err := tf.MkdirAll("/test/dbfdir", os.ModePerm)
	assert.NoError(t, err)
	file, err := tf.Create("/test/dbfdir/read.txt")
	assert.NoError(t, err)
	file.Write([]byte("hello world"))
	file.Close()

	file, err = tf.Open("/test/dbfdir")
	assert.NoError(t, err)

	// TODO should have error
	// TODO why should have error?
	// TODO fail on windows
	//dirs, err := file.Readdir(0)
	//assert.NoError(t, err)
	//assert.Equal(t, 1, len(dirs))

	info, err := file.Stat()
	assert.NoError(t, err)
	assert.Equal(t, "dbfdir", info.Name())
	assert.True(t, info.IsDir())
	assert.Greater(t, info.ModTime().Unix(), int64(0))

}
