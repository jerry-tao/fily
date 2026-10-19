package fs

import (
	"io"
	"io/fs"
	"time"
)

var (
	_ File        = &vfile{}
	_ fs.FileInfo = &vinfo{}
)

// vfile only used for virtual directory.
// TODO merge vfile with dbf
type vfile struct {
	info fs.FileInfo
	dirs []fs.FileInfo
}

type vinfo struct {
	name    string
	size    int64
	mode    fs.FileMode
	modTime time.Time
	isDir   bool
}

func (v *vinfo) AbsPath() string {
	return ""
}

func (v *vinfo) Name() string {
	return v.name
}

func (v *vinfo) Size() int64 {
	return v.size
}

func (v *vinfo) Mode() fs.FileMode {
	return v.mode
}

func (v *vinfo) ModTime() time.Time {
	return v.modTime
}

func (v *vinfo) IsDir() bool {
	return v.isDir
}

func (v *vinfo) Sys() any {
	return nil
}

func (v *vfile) Stat() (fs.FileInfo, error) {
	return v.info, nil
}

func (v *vfile) Read(bytes []byte) (int, error) {
	return 0, nil
}

func (v *vfile) Close() error {
	return nil
}

func (v *vfile) SetChecksum(checksum []byte) {
}

func (v *vfile) Write(p []byte) (int, error) {
	return 0, nil
}

func (v *vfile) ReadFrom(r io.Reader) (int64, error) {
	return 0, nil
}

func (v *vfile) SetSize(size int64) {
}

func (v *vfile) Checksum() []byte {
	return nil
}

func (v *vfile) Seek(offset int64, whence int) (int64, error) {
	return 0, nil
}

func (v *vfile) Readdir(count int) ([]fs.FileInfo, error) {
	return v.dirs, nil
}
