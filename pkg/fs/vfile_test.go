package fs

import (
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestVfile(t *testing.T) {
	file := &vfile{
		info: &vinfo{
			name:    "/",
			size:    192,
			mode:    ModeReadonly,
			modTime: time.Unix(0, 0),
			isDir:   true,
		},
		dirs: []fs.FileInfo{
			&vinfo{
				name:    "root",
				size:    192,
				mode:    ModeReadonly,
				modTime: time.Unix(0, 0),
				isDir:   true,
			},
		},
	}

	info, err := file.Stat()
	assert.NoError(t, err)
	assert.Equal(t, "/", info.Name())
	assert.Equal(t, int64(192), info.Size())
	assert.Equal(t, ModeReadonly, info.Mode())
	assert.Equal(t, time.Unix(0, 0), info.ModTime())
	assert.True(t, info.IsDir())

	n, err := file.Read(nil)
	assert.Equal(t, 0, n)
	assert.NoError(t, err)

	err = file.Close()
	assert.NoError(t, err)

	file.SetChecksum(nil)

	n, err = file.Write(nil)
	assert.Equal(t, 0, n)
	assert.NoError(t, err)

	n64, err := file.ReadFrom(nil)
	assert.Equal(t, int64(0), n64)
	assert.NoError(t, err)

	file.SetSize(0)

	checksum := file.Checksum()
	assert.Nil(t, checksum)

	offset, err := file.Seek(0, 0)
	assert.Equal(t, int64(0), offset)
	assert.NoError(t, err)

	dirs, err := file.Readdir(0)
	assert.NoError(t, err)
	assert.Equal(t, 1, len(dirs))
	assert.Equal(t, "root", dirs[0].Name())
}
