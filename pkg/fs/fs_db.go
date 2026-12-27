package fs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

const (
	VirtualDirSize             = 192
	ModeReadonly   os.FileMode = 0o555
)

var _ FileSystem = &fsDB{}

func NewFS(db db.Database) IndexedFileSystem {
	return NewFSWithHashPolicy(db, nil)
}

// NewFSWithHashPolicy snapshots the current policy at the start of each bucket operation.
func NewFSWithHashPolicy(db db.Database, hashAll func() bool) IndexedFileSystem {
	return NewFSWithPolicy(db, hashAll, nil)
}

// NewFSWithPolicy creates a filesystem enforcing both the hash policy and host access policy.
func NewFSWithPolicy(db db.Database, hashAll func() bool, policy *AccessPolicy) IndexedFileSystem {
	return &fsDB{db: db, hashAll: hashAll, policy: policy, actor: audit.Actor{Source: "filesystem"}}
}

type fsDB struct {
	actor   audit.Actor
	hashAll func() bool
	policy  *AccessPolicy
	db      db.Database
}

// WithActor keeps request identity off the shared filesystem.
func WithActor(files FileSystem, actor audit.Actor) FileSystem {
	if f, ok := files.(*fsDB); ok {
		scoped := *f
		scoped.actor = actor
		return &scoped
	}
	return files
}

var (
	ErrInvalidPath    = errors.New("invalid path")
	ErrSamePath       = fmt.Errorf("source and target are identical: %w", os.ErrInvalid)
	ErrMoveIntoSelf   = fmt.Errorf("cannot move a directory into itself: %w", os.ErrInvalid)
	ErrTargetNotExist = fmt.Errorf("target directory does not exist: %w", os.ErrNotExist)
)

func (fs *fsDB) Rename(source, target string) error {
	// Other filesystem callers can pass an existing directory as a container.
	if info, err := fs.Stat(target); err == nil && info.IsDir() {
		target = path.Join(target, path.Base(source))
	}
	return fs.renameTree(source, target, true, false)
}

func (fs *fsDB) RenameExact(source, target string) error {
	return fs.renameTree(source, target, false, false)
}

func (fs *fsDB) OpenFile(name string, flag int, perm os.FileMode) (File, error) {
	f, err := fs.openFile(name, flag, perm)
	if flag&(os.O_CREATE|os.O_TRUNC) != 0 {
		fs.trackUpload(name, f, err)
	}
	return f, err
}

func (fs *fsDB) openFile(name string, flag int, perm os.FileMode) (File, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		if flag&(os.O_CREATE|os.O_TRUNC) != 0 {
			return nil, os.ErrPermission
		}
		buckets, err := db.ListBucketConfigsLookup(fs.db)
		if err != nil {
			return nil, err
		}
		infos := make([]os.FileInfo, 0, len(buckets))
		for _, bucket := range buckets {
			if fs.policy != nil {
				if _, err := fs.policy.CheckPath(bucket.Location); err != nil {
					continue
				}
			}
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

	if flag&(os.O_CREATE|os.O_TRUNC) != 0 {
		exclusive := flag == os.O_RDWR|os.O_CREATE|os.O_EXCL
		if !exclusive && flag != os.O_RDWR|os.O_CREATE|os.O_TRUNC {
			return nil, os.ErrInvalid
		}
		target, err := resolveDAVPath(bucket, name, false)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(target)
		if err == nil {
			if exclusive {
				return nil, os.ErrExist
			}
			if !info.Mode().IsRegular() {
				return nil, os.ErrPermission
			}
			perm = info.Mode().Perm()
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		stage, err := bucket.stageFile(name, perm)
		if err != nil {
			return nil, err
		}
		stage.callback = func(file *dbf) error {
			target, err := resolveDAVPath(bucket, name, false)
			if err != nil {
				return err
			}
			return bucket.storeFile(file, target, !exclusive)
		}
		return stage, nil
	}
	return bucket.Open(name)
}

func (fs *fsDB) Mkdir(name string, perm os.FileMode) error {
	return fs.MkdirAll(name, perm)
}

func (fs *fsDB) IndexBucket(bucket string) error {
	_, err := fs.IndexBucketChanges(bucket)
	return err
}

func (fs *fsDB) IndexBucketChanges(bucket string) (IndexChanges, error) {
	b, err := db.GetBucketConfigByNameLookup(fs.db, bucket)
	if err != nil {
		audit.Event{Actor: audit.Actor{Source: "full"}, Action: "scan", Bucket: bucket}.Record(err)
		return IndexChanges{}, err
	}
	if fs.policy != nil {
		if _, err := fs.policy.CheckPath(b.Location); err != nil {
			audit.Event{Actor: audit.Actor{Source: "full"}, Action: "scan", Bucket: bucket}.Record(err)
			return IndexChanges{}, err
		}
	}
	var changes IndexChanges
	d := fs.bucketFS(b)
	d.changes = &changes
	err = d.Index()
	return changes, err
}

func (fs *fsDB) Copy(source string, target string) (err error) {
	event := audit.File(fs.actor, "copy", target)
	event.From = source
	var staged bool
	defer func() {
		if !staged {
			event.Record(err)
		}
	}()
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
	event.BucketID = targetBucket.bucket.ID
	targetFile, err := targetBucket.Stat(target)
	if sourceFile.IsDir() {
		if err != nil {
			return err
		}
		srcRoot, err := OpenBucketRoot(sourceFile.AbsPath())
		if err != nil {
			return err
		}
		defer srcRoot.Close()
		return os.CopyFS(targetFile.AbsPath(), srcRoot.FS())
	}

	// Publish the copy through the same staged write as an upload. A file
	// absent from the index might already exist on disk, so create exclusively.
	flags := os.O_CREATE | os.O_RDWR
	switch {
	case errors.Is(err, os.ErrNotExist):
		flags |= os.O_EXCL
	case err != nil:
		return err
	default:
		flags |= os.O_TRUNC
	}
	in, err := sourceBucket.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := fs.openFile(target, flags, sourceFile.Mode().Perm())
	if err != nil {
		return err
	}
	staged = true
	out.(*dbf).source = eventSource(fs.actor.Source)
	if audit.Enabled() {
		out.(*dbf).event = &event
	}
	if _, err := out.ReadFrom(in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// Move moves source (file or directory) into an existing target directory.
// It does not rename the moved entry or overwrite an existing destination.
func (fs *fsDB) Move(source string, target string) error {
	pending, err := fs.StartMove(source, target)
	if err != nil || pending == nil {
		return err
	}
	return pending.Run(context.Background(), nil)
}

// StartMove moves source immediately when on the same volume, or returns a
// PendingMove for cross-device copy-and-commit with progress and cancellation.
func (fs *fsDB) StartMove(source string, target string) (*PendingMove, error) {
	src, err := fs.transferTarget(source, false)
	if err != nil {
		event := audit.File(fs.actor, "move", target)
		event.From = source
		event.Record(err)
		return nil, err
	}
	dstDir, err := fs.transferTarget(target, true)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, sql.ErrNoRows) {
			err = ErrTargetNotExist
		}
		event := audit.File(fs.actor, "move", target)
		event.From = source
		event.Record(err)
		return nil, err
	}
	targetStat, err := os.Stat(dstDir.disk)
	if err != nil {
		if os.IsNotExist(err) {
			err = ErrTargetNotExist
		}
		event := audit.File(fs.actor, "move", target)
		event.BucketID = dstDir.bucket.bucket.ID
		event.From = source
		event.Record(err)
		return nil, err
	}
	if !targetStat.IsDir() {
		err = &os.PathError{
			Op:   "move",
			Path: target,
			Err:  syscall.ENOTDIR,
		}
		event := audit.File(fs.actor, "move", target)
		event.BucketID = dstDir.bucket.bucket.ID
		event.From = source
		event.Record(err)
		return nil, err
	}
	targetDirPath := "/" + dstDir.bucket.bucket.Name
	if dstDir.index.Path != "/" {
		targetDirPath += dstDir.index.Path
	}
	dstPath := "/" + dstDir.bucket.bucket.Name + path.Join(dstDir.index.Path, path.Base(src.index.Path))
	return fs.startRenameTree(source, dstPath, false, false, targetDirPath)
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

	buckets, err := db.ListBucketConfigsLookup(fs.db)
	if err != nil {
		return err
	}

	for _, bucket := range buckets {
		b := fs.bucketFS(bucket)
		err := b.walkInternal("/", walkFn)
		if err != nil {
			return err
		}
	}

	return nil
}

func (fs *fsDB) MkdirAll(name string, perm fs.FileMode) (err error) {
	event := audit.File(fs.actor, "mkdir", name)
	defer func() { event.Record(err) }()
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

	event.BucketID = b.bucket.ID
	return b.mkdirAll(name, perm, eventSource(fs.actor.Source))
}

func (fs *fsDB) MkdirExact(name string, perm os.FileMode) error {
	return fs.mkdirExact(context.Background(), name, perm)
}

func (fs *fsDB) mkdirExact(ctx context.Context, name string, perm os.FileMode) (err error) {
	event := audit.File(fs.actor, "mkdir", name)
	defer func() { event.Record(err) }()
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := fs.transferTarget(name, false)
	if err != nil {
		return err
	}
	parent, err := os.Stat(filepath.Dir(target.disk))
	if err != nil {
		return err
	}
	event.BucketID = target.index.BucketID
	if !parent.IsDir() {
		return os.ErrNotExist
	}
	if err := os.Mkdir(target.disk, perm); err != nil {
		return err
	}
	info, err := os.Stat(target.disk)
	if err == nil {
		dir := target.index.Path
		err = target.bucket.db.CreateFile(&db.File{
			BucketID: target.index.BucketID, Path: dir, Directory: path.Dir(dir),
			Name: path.Base(dir), IsDir: true, Mod: info.Mode(), ModTime: info.ModTime(),
		})
	}
	if err != nil {
		return errors.Join(err, os.Remove(target.disk))
	}
	treeRevision.Add(1)
	recordFileEvents(target.bucket.db, fileEventFromInfo(
		db.FileEventCreated,
		eventSource(fs.actor.Source),
		target.index.BucketID,
		target.bucket.bucket.Name,
		target.index.Path,
		info,
		nil,
	))
	return nil
}

func (fs *fsDB) RemoveAll(file string) error {
	event := audit.File(fs.actor, "delete", file)
	b, err := fs.bucket(file)
	if err != nil {
		event.Record(err)
		return err
	}

	return b.removeAll(file, event)
}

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
		buckets, err := db.ListBucketConfigsLookup(fs.db)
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

func (fs *fsDB) Create(name string) (File, error) {
	b, err := fs.bucket(name)
	var f File
	if err == nil {
		f, err = b.Create(name)
	}
	fs.trackUpload(name, f, err)
	return f, err
}

// Only Close knows whether the staged write reached both disk and index.
func (fs *fsDB) trackUpload(name string, f File, err error) {
	if err == nil {
		f.(*dbf).source = eventSource(fs.actor.Source)
	}
	if !audit.Enabled() {
		return
	}
	event := audit.File(fs.actor, "upload", name)
	if err != nil {
		event.Record(err)
		return
	}
	stage := f.(*dbf)
	event.BucketID = stage.file.BucketID
	stage.event = &event
}

type bucketConfigByNameReader interface {
	GetBucketConfigByName(name string) (*db.Bucket, error)
}

func (fs *fsDB) bucket(name string) (*dbb, error) {
	paths := strings.Split(strings.TrimPrefix(name, "/"), Sep)
	if len(paths) == 0 || paths[0] == "" {
		return nil, ErrInvalidPath
	}
	var b *db.Bucket
	var err error
	if fast, ok := fs.db.(bucketConfigByNameReader); ok {
		b, err = fast.GetBucketConfigByName(paths[0])
	} else {
		b, err = fs.db.GetBucketByName(paths[0])
	}
	if err != nil {
		// TODO wrap error
		return nil, err
	}
	if fs.policy != nil {
		if _, err := fs.policy.CheckPath(b.Location); err != nil {
			return nil, err
		}
	}
	d := fs.bucketFS(b)
	relative := strings.TrimPrefix(path.Clean("/"+d.cleanName(name)), "/")
	top, _, _ := strings.Cut(relative, "/")
	if strings.EqualFold(top, ".tmp") {
		return nil, os.ErrPermission
	}
	if IsBucketMarker(b.Location, filepath.Join(b.Location, d.cleanName(name))) {
		return nil, os.ErrPermission
	}
	if err := CheckBucketMarker(b.Location, b.MarkerID); err != nil {
		return nil, err
	}
	return d, nil
}

func (fs *fsDB) walkBucket(b *db.Bucket, root string, fn WalkFunc) error {
	if fs.policy != nil {
		if _, err := fs.policy.CheckPath(b.Location); err != nil {
			return err
		}
	}
	d := fs.bucketFS(b)

	return d.Walk(root, fn)
}

// Index will index all buckets.
func (fs *fsDB) Index() error {
	buckets, err := db.ListBucketConfigsLookup(fs.db)
	if err != nil {
		return err
	}

	var failures IndexFailures
	var deferred error
	for _, b := range buckets {
		if err := fs.indexBucket(b); err != nil {
			var partial IndexFailures
			var pending DeferredPaths
			if errors.As(err, &pending) {
				deferred = errors.Join(deferred, pending)
			}
			if errors.As(err, &partial) {
				failures += partial
			} else if len(pending) == 0 {
				return err
			}
		}
	}
	if failures > 0 {
		return errors.Join(deferred, failures)
	}
	return deferred
}

func (fs *fsDB) bucketFS(b *db.Bucket) *dbb {
	return &dbb{db: fs.db, bucket: b, hashAll: fs.hashAll != nil && fs.hashAll()}
}

func (fs *fsDB) indexBucket(b *db.Bucket) error {
	if fs.policy != nil {
		if _, err := fs.policy.CheckPath(b.Location); err != nil {
			return err
		}
	}
	return fs.bucketFS(b).Index()
}
