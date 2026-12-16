package fs

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"golang.org/x/net/webdav"
)

// Resolve the existing parent on disk. Bucket roots may themselves be mounts
// or symlinks. Private staging paths and bucket identity files are never targets.
func resolveDAVPath(bucket *dbb, name string, allowRoot bool) (string, error) {
	rel := strings.TrimPrefix(bucket.cleanName(name), "/")
	root, err := filepath.EvalSymlinks(bucket.bucket.Location)
	if err != nil {
		return "", err
	}
	if rel == "" && allowRoot {
		return root, nil
	}
	local, err := filepath.Localize(rel)
	if err != nil || !filepath.IsLocal(local) || local == "." {
		return "", os.ErrInvalid
	}
	parent, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Dir(local)))
	if err != nil {
		return "", err
	}
	full := filepath.Join(parent, filepath.Base(local))
	inside, err := filepath.Rel(root, full)
	if err != nil || !filepath.IsLocal(inside) || inside == "." ||
		strings.EqualFold(strings.Split(filepath.ToSlash(inside), "/")[0], ".tmp") || IsBucketMarker(root, full) {
		return "", os.ErrPermission
	}
	return full, nil
}

func treeContains(parent, child string) bool {
	info, err := os.Stat(parent)
	if err != nil {
		return false
	}
	for dir := child; ; dir = filepath.Dir(dir) {
		if other, err := os.Stat(dir); err == nil && os.SameFile(info, other) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

type davTarget struct {
	bucket *dbb
	index  db.FileTreePath
	disk   string
}

func (fs *fsDB) transferTarget(name string, allowRoot bool) (davTarget, error) {
	b, err := fs.bucket(name)
	if err != nil {
		return davTarget{}, err
	}
	disk, err := resolveDAVPath(b, name, allowRoot)
	return davTarget{b, db.FileTreePath{BucketID: b.bucket.ID, Path: b.cleanName(name)}, disk}, err
}

// SQLite releases its writer lock when Commit fails. Other file publications
// must wait for the compensating disk rename before they can replace a path.
var publishMu sync.Mutex
var treeRevision atomic.Uint64

// Keep the old tree on the same volume until both the disk rename and SQLite
// commit succeed. If recovery itself fails, retain the backup for recovery.
func (dst davTarget) publish(incoming string, movedFrom *db.FileTreePath, files []*db.File, overwrite, replaceTree bool, event *audit.Event, onCommit func(existed bool)) error {
	return dst.bucket.install(incoming, dst.disk, overwrite, replaceTree, event, func(publish func() error) error {
		if err := dst.bucket.db.PublishFileTree(dst.index, movedFrom, files, publish); err != nil {
			return err
		}
		if audit.Enabled() {
			if current, err := dst.bucket.db.GetFile(dst.index.BucketID, dst.index.Path); err == nil {
				event.After = indexedState(current)
			}
		}
		return nil
	}, onCommit)
}

func (b *dbb) install(incoming, target string, overwrite, replaceTree bool, event *audit.Event, store func(func() error) error, onCommit func(existed bool)) error {
	if err := b.makeSureTmpDirExist(); err != nil {
		return err
	}
	recovery, err := os.MkdirTemp(b.TmpDir(), "dav-replace-")
	if err != nil {
		return err
	}
	backup := filepath.Join(recovery, "previous")
	var existed, displaced, installed bool
	publishMu.Lock()
	defer publishMu.Unlock()
	defer treeRevision.Add(1)
	err = store(func() error {
		if err := CheckBucketMarker(b.bucket.Location, b.bucket.MarkerID); err != nil {
			return err
		}
		if info, err := os.Lstat(target); err == nil {
			existed = true
			if event != nil && audit.Enabled() {
				event.Before = audit.Snapshot(info)
				if overwrite && event.Action == "upload" {
					event.Action = "modify"
				}
			}
			if !replaceTree && info.IsDir() {
				return os.ErrInvalid
			}
			if !overwrite {
				return os.ErrExist
			}
			if err := os.Rename(target, backup); err != nil {
				return err
			}
			displaced = true
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(incoming, target); err != nil {
			return err
		}
		installed = true
		return nil
	})
	if err == nil {
		if event != nil {
			// Record only committed writes, before a concurrent replacement or
			// deletion can publish another version of this path.
			event.Record(nil)
		}
		if onCommit != nil {
			onCommit(existed)
		}
	}
	if err != nil {
		if installed {
			if undo := os.Rename(target, incoming); undo != nil {
				return errors.Join(err, undo)
			}
		}
		if displaced {
			if undo := os.Rename(backup, target); undo != nil {
				return errors.Join(err, undo)
			}
		}
	}
	_ = os.RemoveAll(recovery)
	return err
}

func (fs *fsDB) renameTree(source, target string, overwrite, replaceTree bool) (err error) {
	event := audit.File(fs.actor, "move", target)
	event.From = source
	defer func() {
		if err != nil {
			event.Record(err)
		}
	}()
	src, err := fs.transferTarget(source, false)
	if err != nil {
		return err
	}
	dst, err := fs.transferTarget(target, false)
	if err != nil {
		return err
	}
	if treeContains(src.disk, dst.disk) || treeContains(dst.disk, src.disk) {
		return os.ErrInvalid
	}
	event.BucketID = dst.index.BucketID
	return dst.publish(src.disk, &src.index, nil, overwrite, replaceTree, &event, func(bool) {
		if current, err := dst.bucket.db.GetFile(dst.index.BucketID, dst.index.Path); err == nil {
			moved := fileEventFromIndexed(db.FileEventMoved, fs.actor.Source, dst.bucket.bucket, current)
			moved.FromBucketID = src.bucket.bucket.ID
			moved.FromBucket = src.bucket.bucket.Name
			moved.FromPath = normalizeEventPath(src.index.Path)
			recordFileEvents(dst.bucket.db, moved)
		}
	})
}

// DAVTransfer keeps x/net/webdav's protocol and lock checks, while isolating
// its eager RemoveAll and all recursive COPY writes from the live destination.
type DAVTransfer struct {
	webdav.FileSystem
	fs          *fsDB
	dst         davTarget
	source      string
	destination string
	stage       string
	overwrite   bool
}

type bucketDAV struct {
	*webDAVFileSystem
	buckets *fsDB
}

func (w *bucketDAV) BeginTransfer(method, source, destination string) (*DAVTransfer, error) {
	fs := w.buckets
	src, err := fs.transferTarget(source, method == "COPY")
	if err != nil {
		return nil, err
	}
	dst, err := fs.transferTarget(destination, false)
	if err != nil {
		return nil, err
	}
	if treeContains(src.disk, dst.disk) || treeContains(dst.disk, src.disk) {
		return nil, os.ErrInvalid
	}
	t := &DAVTransfer{FileSystem: w, fs: fs, dst: dst, source: source, destination: path.Clean(destination)}
	if method == "COPY" {
		if err := dst.bucket.makeSureTmpDirExist(); err != nil {
			return nil, err
		}
		t.stage, err = os.MkdirTemp(dst.bucket.TmpDir(), "dav-copy-")
	}
	return t, err
}

func (t *DAVTransfer) Close() {
	if t.stage != "" {
		_ = os.RemoveAll(t.stage)
	}
}

func (t *DAVTransfer) stagedPath(name string) (string, error) {
	name = path.Clean(name)
	if name == t.destination {
		return filepath.Join(t.stage, "content"), nil
	}
	child, ok := strings.CutPrefix(name, t.destination+"/")
	local, err := filepath.Localize(child)
	if !ok || err != nil || !filepath.IsLocal(local) {
		return "", os.ErrInvalid
	}
	return filepath.Join(t.stage, "content", local), nil
}

func (t *DAVTransfer) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	// x/net checks the live root once for Overwrite. Children belong to
	// the new tree and cannot inherit anything from the old destination.
	if path.Clean(name) == t.destination {
		return os.Lstat(t.dst.disk)
	}
	stage, err := t.stagedPath(name)
	if err != nil {
		return nil, err
	}
	return os.Stat(stage)
}

func (t *DAVTransfer) RemoveAll(_ context.Context, name string) error {
	if path.Clean(name) != t.destination {
		return os.ErrInvalid
	}
	t.overwrite = true
	return nil
}

func (t *DAVTransfer) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	if flag == os.O_RDONLY {
		source, err := t.fs.transferTarget(name, true)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(source.disk)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, os.ErrPermission
		}
		f, err := t.FileSystem.OpenFile(ctx, name, flag, perm)
		if file, ok := f.(*dbf); ok {
			file.strictReaddir = true
		}
		return f, err
	}
	stage, err := t.stagedPath(name)
	if err != nil {
		return nil, err
	}
	return os.OpenFile(stage, flag, perm)
}

func (t *DAVTransfer) Mkdir(_ context.Context, name string, perm os.FileMode) error {
	stage, err := t.stagedPath(name)
	if err != nil {
		return err
	}
	return os.Mkdir(stage, perm)
}

func (t *DAVTransfer) Rename(_ context.Context, source, destination string) error {
	return t.fs.renameTree(source, destination, t.overwrite, true)
}

func (t *DAVTransfer) CommitCopy(ctx context.Context) (err error) {
	event := audit.File(t.fs.actor, "copy", t.destination)
	event.BucketID, event.From = t.dst.index.BucketID, t.source
	defer func() {
		if err != nil {
			event.Record(err)
		}
	}()
	content := filepath.Join(t.stage, "content")
	var files []*db.File
	err = filepath.Walk(content, func(name string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(content, name)
		if err != nil {
			return err
		}
		indexPath := path.Join(t.dst.index.Path, filepath.ToSlash(rel))
		f := &db.File{BucketID: t.dst.index.BucketID, Path: indexPath, Name: path.Base(indexPath),
			Directory: path.Dir(indexPath), Ext: strings.ToLower(path.Ext(indexPath)), IsDir: info.IsDir(),
			Mod: info.Mode(), Size: info.Size(), ModTime: info.ModTime()}
		if t.dst.bucket.hashAll && !info.IsDir() {
			f.Checksum, err = Hash("xxh3", name)
			if err != nil {
				return err
			}
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.dst.publish(content, nil, files, t.overwrite, true, &event, func(existed bool) {
		events := make([]db.FileEvent, 0, len(files))
		for _, f := range files {
			evType := db.FileEventCreated
			if existed && f.Path == t.dst.index.Path && !f.IsDir {
				evType = db.FileEventModified
			}
			events = append(events, fileEventFromIndexed(evType, t.fs.actor.Source, t.dst.bucket.bucket, f))
		}
		recordFileEvents(t.dst.bucket.db, events...)
	})
}
