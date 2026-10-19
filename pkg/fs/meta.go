package fs

import (
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/util"
)

var (
	_ Bucket   = &dbb{}
	_ File     = &dbf{}
	_ FileInfo = &dbs{}
)

type File interface {
	// If its implements fs.File, it must be a opened file, so it should have a os.File
	fs.File
	// It also should implements os.File or
	SetChecksum(checksum []byte)
	io.WriteCloser
	io.ReaderFrom
	SetSize(size int64)
	Checksum() []byte
	Seek(offset int64, whence int) (int64, error)
	Readdir(count int) ([]fs.FileInfo, error)
}

type FileInfo interface {
	fs.FileInfo
	AbsPath() string
}

type Bucket interface {
	Create(name string) (File, error)
}

type dbs struct {
	file     *db.File
	stat     os.FileInfo
	location string
}

func (d *dbs) Name() string {
	return d.file.Name
}

func (d *dbs) Size() int64 {
	return d.file.Size
}

func (d *dbs) Mode() fs.FileMode {
	// TODO implement me
	panic("implement me")
}

func (d *dbs) ModTime() time.Time {
	// TODO implement me
	panic("implement me")
}

func (d *dbs) IsDir() bool {
	return d.file.IsDir
}

func (d *dbs) Sys() any {
	// TODO implement me
	panic("implement me")
}

func (d *dbs) AbsPath() string {
	return filepath.Join(d.location, d.file.Path)
}

type dbb struct {
	db     db.Database
	bucket *db.Bucket
}

type dbf struct {
	db       db.Database
	f        *os.File
	file     *db.File
	tmpKey   string
	location string
	callback func(*dbf) error
}

func (d *dbf) Readdir(count int) ([]fs.FileInfo, error) {
	files, _, err := d.db.ListFile(d.file.BucketID, d.file.Path, "", 0, 0)
	if err != nil {
		return nil, err
	}
	infos := make([]fs.FileInfo, 0, len(files))
	for _, file := range files {
		stat, err := os.Stat(filepath.Join(d.location, file.Path))
		// maybe some new file not indexed yet, just log and continue
		if err != nil {
			log.Error(err)
			continue
		}

		infos = append(infos, &dbs{
			file:     file,
			stat:     stat,
			location: d.location,
		})
	}

	return infos, nil
}

func (d *dbf) Seek(offset int64, whence int) (int64, error) {
	return d.f.Seek(offset, whence)
}

func (d *dbf) Checksum() []byte {
	return d.file.Checksum
}

// TODO should they auto set when closed.
func (d *dbf) SetSize(size int64) {
	d.file.Size = size
}

func (d *dbf) SetChecksum(checksum []byte) {
	d.file.Checksum = checksum
}

func (d *dbf) Write(p []byte) (int, error) {
	return d.f.Write(p)
}

func (d *dbf) ReadFrom(r io.Reader) (int64, error) {
	return d.f.ReadFrom(r)
}

func (d *dbf) Stat() (fs.FileInfo, error) {
	return d.f.Stat()
}

func (d *dbf) Read(bytes []byte) (int, error) {
	return d.f.Read(bytes)
}

func (d *dbf) Close() error {
	err := d.f.Close()
	if err != nil {
		return err
	}
	if d.callback == nil {
		return nil
	}

	return d.callback(d)
}

func (d *dbf) Size() int64 {
	return d.file.Size
}

// TODO does all create tmp first?
func (d *dbb) Create(name string) (File, error) {
	err := d.makeSureTmpDirExist()
	if err != nil {
		return nil, err
	}
	const (
		tmpFileKeyLen = 12
	)
	tmpKey := util.GenRandomKey(tmpFileKeyLen)
	tmpFile, err := os.Create(filepath.Join(d.TmpDir(), tmpKey))
	if err != nil {
		return nil, err
	}

	return &dbf{
		f:      tmpFile,
		tmpKey: tmpKey,
		file: &db.File{
			BucketID:  d.bucket.ID,
			Name:      filepath.Base(d.cleanName(name)),
			Path:      d.cleanName(name),
			Directory: filepath.Dir(d.cleanName(name)),
		},
		location: d.cleanName(name),
		callback: d.onFileClosed, //
	}, nil
}

func (d *dbb) TmpDir() string {
	return filepath.Join(d.bucket.Location, ".tmp")
}

// makeSureTmpDirExist makes sure the tmp dir exist
// it should be created when the bucket is created
func (d *dbb) makeSureTmpDirExist() error {
	// if it's exist, we won't change it hidden anymore.
	if _, err := os.Stat(d.TmpDir()); err == nil {
		return nil
	}
	_ = os.MkdirAll(filepath.Join(d.bucket.Location, ".tmp"), os.ModePerm)
	// if windows {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("attrib", "+h", d.TmpDir())
		if err := cmd.Run(); err != nil {
			log.Error("create hidden fold fail", err)
		}
	}

	return nil
}

func (d *dbb) onFileClosed(file *dbf) error {
	target := filepath.Join(d.bucket.Location, file.location)
	// TODO maybe 0755 is better
	_ = os.MkdirAll(filepath.Dir(target), os.ModePerm)
	// TODO should be move
	err := CopyFile(filepath.Join(d.TmpDir(), file.tmpKey), filepath.Join(d.bucket.Location, file.location))
	if err != nil {
		return err
	}
	if len(file.file.Checksum) == 0 {
		file.file.Checksum, err = Hash("xxh3", filepath.Join(d.bucket.Location, file.location))
		if err != nil {
			return err
		}
	}
	if file.file.Size == 0 {
		stat, err := os.Stat(filepath.Join(d.bucket.Location, file.location))
		if err != nil {
			return err
		}
		file.file.Size = stat.Size()
	}

	return d.db.CreateFile(file.file)
}

func (d *dbb) Stat(name string) (FileInfo, error) {
	name = d.cleanName(name)
	// TODO clean and the result is too complex
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	file, err := d.db.GetFile(d.bucket.ID, name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		}

		return nil, err
	}
	stat, err := os.Stat(filepath.Join(d.bucket.Location, file.Path))
	if err != nil {
		return nil, err
	}

	return &dbs{
		file:     file,
		stat:     stat,
		location: d.bucket.Location,
	}, nil
}

// Not allowed to create "/"
func (d *dbb) MkdirAll(name string, perm fs.FileMode) error {
	name = d.cleanName(name)
	err := os.MkdirAll(filepath.Join(d.bucket.Location, name), perm)
	if err != nil {
		return err
	}
	paths := strings.Split(strings.TrimPrefix(name, Sep), Sep)

	var path string
	for i := range paths {
		path = path + Sep + paths[i]
		dir := filepath.Join(d.bucket.Location, path)
		stat, err := os.Stat(dir)
		if err != nil {
			// TODO it should not be nil at all
			return err
		}
		// if it's already exist, we ignore it.
		f, err := d.db.GetFile(d.bucket.ID, path)
		if err == nil && f.IsDir {
			continue
		}
		err = d.db.CreateFile(&db.File{
			BucketID:  d.bucket.ID,
			Name:      paths[i],
			ModTime:   stat.ModTime(),
			Directory: filepath.Dir(path),
			Path:      path,
			Mod:       stat.Mode(),
			IsDir:     true,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// TODO final used for implements trash, not implemented yet.
func (d *dbb) RemoveAll(file string, final bool) error {
	// Remove file first, even the remove from db failed, it will be removed when sync.
	// TODO dir/ or dir?
	file = d.cleanName(file)
	// make sure the file exists
	_, err := d.Stat(file)
	if err != nil {
		return err
	}
	err = os.RemoveAll(filepath.Join(d.bucket.Location, file))
	if err != nil {
		return err
	}
	files, _, err := d.db.ListFile(d.bucket.ID, "", file, 0, 0)
	if err != nil {
		return err
	}

	for _, f := range files {
		_ = d.db.DeleteFile(f.ID)
	}

	return nil
}

func (d *dbb) cleanName(name string) string {
	name = strings.TrimPrefix(name, "/")
	name = strings.TrimSuffix(name, "/")
	name = strings.TrimPrefix(name, d.bucket.Name)
	if name == "" {
		return "/"
	}

	return name
}

func (d *dbb) Walk(root string, fn WalkFunc) error {
	return d.walkDB(root, fn)
}

// This will real walk fs, not just db.
func (d *dbb) walkInternal(root string, fn filepath.WalkFunc) error {
	root = d.cleanName(root)

	return filepath.Walk(filepath.Join(d.bucket.Location, root), func(path string, info fs.FileInfo, err error) error {
		if IsHidden(path) {
			if info.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}
		file := path[len(d.bucket.Location):]
		// TODO create buckets should make the .tmp dir and set its hidden
		// The tmp file may not
		if file == ".tmp" {
			return filepath.SkipDir
		}

		return fn(file, info, err)
	})
}

type WalkFunc func(path string, info *db.File, err error) error

func (d *dbb) walkDB(root string, fn WalkFunc) error {
	files, _, err := d.db.ListFile(d.bucket.ID, "", root, 0, 0)
	if err != nil {
		return err
	}
	// TODO not implements yet, do we change walkFn?
	for _, f := range files {
		if err := fn(filepath.Join(d.bucket.Location, f.Path), f, nil); err != nil {
			return err
		}
	}

	return nil
}

func (d *dbb) collectFiles() (map[string]os.FileInfo, error) {
	indexes := make(map[string]os.FileInfo)
	err := d.walkInternal("/", func(path string, info os.FileInfo, err error) error {
		// TODO create buckets should make the .tmp dir and set its hidden
		// The tmp file may not
		if len(path) == 0 {
			path = "/"
		}
		// All path in db should be / separator
		indexes[filepath.ToSlash(path)] = info

		return nil
	})

	return indexes, err
}

func (d *dbb) Index() error {
	if err := d.makeSureTmpDirExist(); err != nil {
		return err
	}
	indexes, err := d.collectFiles()
	if err != nil {
		return err
	}

	files, _, err := d.db.ListFile(d.bucket.ID, "", "", 0, 0)
	if err != nil {
		log.Println(err)
		return err
	}
	dbfiles := make(map[string]*db.File)

	log.Infof("full file in db: %d", len(files))

	for _, file := range files {
		if _, ok := indexes[file.Path]; !ok {
			err = d.db.DeleteFile(file.ID)
			if err != nil {
				log.Println(err)
				return err
			}
		} else {
			dbfiles[file.Path] = file
		}
	}

	for file, info := range indexes {
		log.Debugf("index file:%s", file)
		dbf, ok := dbfiles[file]
		if !ok {
			if err = d.createFile(file, info); err != nil {
				log.Error("create file fail:", err)
			}

			continue
		}
		// We only recalculate the checksum when the file is modified
		if dbf.Size != info.Size() || !info.ModTime().Equal(dbf.ModTime) {
			// TODO folder->file & file->folder 同名文件删了换成文件夹
			if err = d.updateFile(file, info, dbf); err != nil {
				log.Error("update file fail:", err)
			}
		}
	}

	return nil
}

func (d *dbb) Open(name string) (File, error) {
	name = d.cleanName(name)
	// TODO What's the point of query db anyway?
	dbFile, err := d.db.GetFile(d.bucket.ID, name)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(d.bucket.Location, dbFile.Path))
	if err != nil {
		return nil, err
	}

	return &dbf{
		db:       d.db,
		f:        file,
		file:     dbFile,
		location: d.bucket.Location,
	}, nil
}

func (d *dbb) createFile(file string, info os.FileInfo) error {
	var err error
	// TODO if we using slash on windows, will filepath work?
	newFile := &db.File{
		BucketID:  d.bucket.ID,
		Name:      path.Base(file),
		Size:      info.Size(),
		ModTime:   info.ModTime(),
		Directory: path.Dir(file),
		Path:      file,
		Ext:       strings.ToLower(filepath.Ext(file)),
		IsDir:     info.IsDir(),
		Mod:       info.Mode(),
	}
	if !newFile.IsDir {
		// 18G才54s，
		newFile.Checksum, err = Hash("xxh3", filepath.Join(d.bucket.Location, newFile.Path))
		if err != nil {
			log.Error(err)
		}
	}

	log.Debug("create file:", file)

	return d.db.CreateFile(newFile)
}

func (d *dbb) updateFile(file string, info os.FileInfo, dbf *db.File) error {
	var (
		checksum []byte
		err      error
	)
	if !dbf.IsDir {
		checksum, err = Hash("xxh3", filepath.Join(d.bucket.Location, file))
		if err != nil {
			log.Error(err)
		}
	}

	return d.db.UpdateFile(&db.File{
		BucketID: d.bucket.ID,
		Name:     file,
		Size:     info.Size(),
		Checksum: checksum,
		ModTime:  info.ModTime(),
	})
}
