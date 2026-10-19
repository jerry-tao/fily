package fs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

const (
	VirtualDirSize             = 192
	ModeReadonly   os.FileMode = 0o555
)

var _ FileSystem = &fsDB{}

func NewFS(db db.Database) FileSystem {
	return &fsDB{db: db}
}

type fsDB struct {
	db db.Database
}

var ErrInvalidPath = errors.New("invalid path")

func (fs *fsDB) Rename(source, target string) error {
	sourceBucket, err := fs.bucket(source)
	if err != nil {
		return err
	}
	sourceFile, err := sourceBucket.Stat(source)
	if err != nil {
		return err
	}

	targetBucket, err := fs.bucket(target)
	if err != nil {
		return err
	}
	var dirTarget bool
	targetFile, err := targetBucket.Stat(target)
	switch {
	case err == nil:
		dirTarget = targetFile.IsDir()
		if !dirTarget {
			if err = fs.RemoveAll(target); err != nil {
				return err
			}
		}
	case errors.Is(err, os.ErrNotExist):
		// do nothing
	default:
		return err
	}
	targetPath := filepath.Join(targetBucket.bucket.Location, targetBucket.cleanName(target))
	if dirTarget {
		targetPath = filepath.Join(targetPath, sourceFile.Name())
	}
	if err = os.Rename(sourceFile.AbsPath(), targetPath); err != nil {
		return err
	}

	// TODO add a way to query include self
	// todo cleanname return the path should start with "/"
	files, _, err := fs.db.ListFile(targetBucket.bucket.ID, "/"+sourceBucket.cleanName(source), "", 0, 0)
	if err != nil {
		return err
	}
	if dbStatus, ok := sourceFile.(*dbs); ok {
		files = append(files, dbStatus.file)
	}
	for _, file := range files {
		// source /dir/source   target /to/target (isdir)
		// after /to/target/source
		// source /dir/source   target /to/target (isfile)
		// after /to/target (replace dir/source
		// source /dir/source/file.txt
		// target /to/target

		file.Path = fs.getTargetPath(file.Path, sourceBucket.cleanName(source), targetBucket.cleanName(target), dirTarget)
		file.Directory = path.Dir(file.Path)
		file.Name = path.Base(file.Path)
		file.BucketID = targetBucket.bucket.ID
		err = fs.db.UpdateFile(file)
		if err != nil {
			return err
		}
	}

	return nil
}

func (fs *fsDB) getTargetPath(sourcePath, source, target string, isDir bool) string {
	if isDir {
		if !strings.HasPrefix(target, "/") {
			target = "/" + target
		}
		if !strings.HasSuffix(target, "/") {
			target = target + "/"
		}

		return strings.Replace(sourcePath, path.Dir("/"+source), target, 1)
	}

	return strings.Replace(sourcePath, source, target, 1)
}

func (fs *fsDB) OpenFile(name string, flag int, perm os.FileMode) (File, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		buckets, err := fs.db.ListBucket()
		if err != nil {
			return nil, err
		}
		infos := make([]os.FileInfo, 0, len(buckets))
		for _, bucket := range buckets {
			stat, err := os.Stat(bucket.Location)
			if err != nil {
				log.Error("bucket is not exist", err)
				continue
			}
			infos = append(infos, &vinfo{
				name:    bucket.Name,
				size:    stat.Size(),
				mode:    stat.Mode(),
				modTime: stat.ModTime(),
				isDir:   true,
			})
		}

		return &vfile{
			info: &vinfo{
				name:    "/",
				size:    VirtualDirSize,
				mode:    ModeReadonly,
				modTime: time.Unix(0, 0),
				isDir:   true,
			},
			dirs: infos,
		}, nil
	}
	bucket, err := fs.bucket(name)
	if err != nil {
		return nil, err
	}

	return bucket.Open(name)
}

func (fs *fsDB) Mkdir(name string, perm os.FileMode) error {
	return fs.MkdirAll(name, perm)
}

func (fs *fsDB) IndexBucket(bucket string) error {
	b, err := fs.db.GetBucketByName(bucket)
	if err != nil {
		return err
	}

	return fs.indexBucket(b)
}

func (fs *fsDB) Copy(source string, target string) error {
	sourceBucket, err := fs.bucket(source)
	if err != nil {
		return err
	}
	sourceFile, err := sourceBucket.Stat(source)
	if err != nil {
		return err
	}
	targetBucket, err := fs.bucket(target)
	if err != nil {
		return err
	}
	targetFile, err := targetBucket.Stat(target)
	if err != nil {
		return err
	}

	if sourceFile.IsDir() {
		return os.CopyFS(targetFile.AbsPath(), os.DirFS(sourceFile.AbsPath()))
	}
	// todo db operation
	// fs.db.Copy(sf.(*dbf).file, tf.(*dbf).file)
	// TODO does it support copy file to dir?
	return CopyFile(sourceFile.AbsPath(), targetFile.AbsPath())
}

// If move target MUST exists and must be a directory.
// It's not rename.
func (fs *fsDB) Move(source string, target string) error {
	sourceBucket, err := fs.bucket(source)
	if err != nil {
		return err
	}
	sourceFile, err := sourceBucket.Stat(source)
	if err != nil {
		return err
	}
	targetBucket, err := fs.bucket(target)
	if err != nil {
		return err
	}
	targetFile, err := targetBucket.Stat(target)
	if err != nil {
		return err
	}

	if !targetFile.IsDir() {
		return &os.PathError{
			Op:   "move",
			Path: target,
			Err:  syscall.ENOTDIR,
		}
	}
	// We al
	err = os.Rename(sourceFile.AbsPath(), filepath.Join(targetFile.AbsPath(), sourceFile.Name()))
	if err != nil {
		return err
	}

	files, _, err := fs.db.ListFile(targetBucket.bucket.ID, "", sourceBucket.cleanName(source), 0, 0)
	if err != nil {
		return err
	}

	for _, file := range files {
		// f.Path = "/source.txt"
		// /
		//
		file.Path = strings.Replace(file.Path, path.Dir(sourceBucket.cleanName(source)), sourceBucket.cleanName(target)+Sep, 1)
		file.Directory = path.Dir(file.Path)
		file.BucketID = targetBucket.bucket.ID
		err = fs.db.UpdateFile(file)
		if err != nil {
			return err
		}
	}

	return nil
}

func (fs *fsDB) WalkFile(root string, walkFn filepath.WalkFunc) error {
	if root == "" {
		root = "/"
	}

	if root != "/" {
		b, err := fs.bucket(root)
		if err != nil {
			return err
		}

		return b.walkInternal(root, walkFn)
	}

	buckets, err := fs.db.ListBucket()
	if err != nil {
		return err
	}

	for _, bucket := range buckets {
		b := &dbb{fs.db, bucket}
		err := b.walkInternal("/", walkFn)
		if err != nil {
			return err
		}
	}

	return nil
}

func (fs *fsDB) MkdirAll(name string, perm fs.FileMode) error {
	paths := strings.Split(strings.TrimPrefix(name, "/"), Sep)
	if len(paths) <= 1 {
		return &os.PathError{
			Op:   "mkdir",
			Path: name,
			Err:  syscall.EROFS,
		}
	}

	b, err := fs.bucket(name)
	if err != nil {
		return err
	}

	return b.MkdirAll(name, perm)
}

func (fs *fsDB) RemoveAll(file string) error {
	b, err := fs.bucket(file)
	if err != nil {
		return err
	}

	return b.RemoveAll(file, false)
}

// func (fs *fsDB) RemoveAllByID(id int) error {
//
//}

func (fs *fsDB) Open(name string) (File, error) {
	bucket, err := fs.bucket(name)
	if err != nil {
		return nil, err
	}

	return bucket.Open(name)
}

func (fs *fsDB) Stat(name string) (FileInfo, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		return &vinfo{
			name:    "/",
			size:    VirtualDirSize,
			mode:    ModeReadonly,
			modTime: time.Unix(0, 0),
			isDir:   true,
		}, nil
	}
	bucket, err := fs.bucket(name)
	if err != nil {
		return nil, err
	}
	paths := strings.Split(strings.TrimPrefix(name, "/"), Sep)
	if len(paths) == 0 {
		return &dbs{
			file:     nil,
			stat:     nil,
			location: "",
		}, nil
	}

	// TODO do we have / root for bucket?
	return bucket.Stat(name)
}

func (fs *fsDB) Walk(root string, walkFn WalkFunc) error {
	if root == "" {
		root = "/"
	}

	if root == "/" {
		buckets, err := fs.db.ListBucket()
		if err != nil {
			return err
		}

		for _, b := range buckets {
			if err := fs.walkBucket(b, "", walkFn); err != nil {
				return err
			}
		}
	}

	return nil
}

// func (fs *fsDB) StatByID(id int) (FileInfo, error) {
//	//TODO implement me
//	panic("implement me")
//}

// TODO it's should have a md5 meta
// We don't handle the create of bucket here, it should create by the api.
func (fs *fsDB) Create(name string) (File, error) {
	d, err := fs.bucket(name)
	if err != nil {
		return nil, err
	}

	return d.Create(name)
}

// so do we keep the bucket cache?
func (fs *fsDB) bucket(name string) (*dbb, error) {
	paths := strings.Split(strings.TrimPrefix(name, "/"), Sep)
	if len(paths) == 0 {
		return nil, ErrInvalidPath
	}
	b, err := fs.db.GetBucketByName(paths[0])
	if err != nil {
		// TODO wrap error
		return nil, err
	}
	d := &dbb{fs.db, b}

	return d, nil
}

func (fs *fsDB) walkBucket(b *db.Bucket, root string, fn WalkFunc) error {
	d := &dbb{fs.db, b}

	return d.Walk(root, fn)
}

// Index will index all buckets.
func (fs *fsDB) Index() error {
	buckets, err := fs.db.ListBucket()
	if err != nil {
		return err
	}

	for _, b := range buckets {
		if err := fs.indexBucket(b); err != nil {
			return err
		}
	}

	return nil
}

func (fs *fsDB) indexBucket(b *db.Bucket) error {
	buckets := &dbb{fs.db, b}

	return buckets.Index()
}
