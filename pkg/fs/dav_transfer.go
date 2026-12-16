package fs

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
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
var renameFile = os.Rename

// Keep the old tree on the same volume until both the disk rename and SQLite
// commit succeed. If recovery itself fails, retain the backup for recovery.
func (dst davTarget) publish(incoming string, movedFrom *db.FileTreePath, files []*db.File, overwrite, replaceTree bool, event *audit.Event, onCommit func(existed bool)) error {
	return dst.publishEntry(incoming, nil, "", movedFrom, files, overwrite, replaceTree, false, event, onCommit)
}

func (dst davTarget) publishEntry(incoming string, srcBucket *dbb, srcOriginal string, movedFrom *db.FileTreePath, files []*db.File, overwrite, replaceTree, sameEntry bool, event *audit.Event, onCommit func(existed bool)) error {
	return dst.bucket.installEntry(incoming, dst.disk, srcBucket, srcOriginal, overwrite, replaceTree, sameEntry, event, func(publish func() error) error {
		if err := dst.bucket.db.PublishFileTree(dst.index, movedFrom, files, publish); err != nil {
			return err
		}
		if audit.Enabled() && event != nil {
			if current, err := dst.bucket.db.GetFile(dst.index.BucketID, dst.index.Path); err == nil {
				event.After = indexedState(current)
			}
		}
		return nil
	}, onCommit)
}

func (b *dbb) install(incoming, target string, overwrite, replaceTree bool, event *audit.Event, store func(func() error) error, onCommit func(existed bool)) error {
	return b.installEntry(incoming, target, nil, "", overwrite, replaceTree, false, event, store, onCommit)
}

func (b *dbb) installEntry(incoming, target string, srcBucket *dbb, srcOriginal string, overwrite, replaceTree, sameEntry bool, event *audit.Event, store func(func() error) error, onCommit func(existed bool)) error {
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
		if srcBucket != nil && srcBucket != b {
			if err := CheckBucketMarker(srcBucket.bucket.Location, srcBucket.bucket.MarkerID); err != nil {
				return err
			}
		}
		if srcOriginal != "" {
			if _, err := os.Lstat(srcOriginal); err != nil {
				return err
			}
		}
		if info, err := os.Lstat(target); err == nil {
			inPlaceCaseRename := false
			if sameEntry {
				if inInfo, inErr := os.Lstat(incoming); inErr == nil && os.SameFile(inInfo, info) {
					inPlaceCaseRename = true
				}
			}
			if !inPlaceCaseRename {
				existed = true
				if event != nil && audit.Enabled() {
					event.Before = audit.Snapshot(info)
					if overwrite && event.Action == "upload" {
						event.Action = "modify"
					}
				}
				if !overwrite {
					return os.ErrExist
				}
				if !replaceTree && info.IsDir() {
					return os.ErrInvalid
				}
				if err := renameFile(target, backup); err != nil {
					return err
				}
				displaced = true
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := renameFile(incoming, target); err != nil {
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
			if undo := renameFile(target, incoming); undo != nil {
				return errors.Join(err, undo)
			}
		}
		if displaced {
			if undo := renameFile(backup, target); undo != nil {
				return errors.Join(err, undo)
			}
		}
	}
	_ = os.RemoveAll(recovery)
	return err
}

// MovePhase describes the lifecycle phase of a cross-device move.
type MovePhase string

const (
	MovePhaseCopying    MovePhase = "copying"
	MovePhaseCommitting MovePhase = "committing"
)

// MoveProgress reports byte and file progress for an in-flight cross-device move.
type MoveProgress struct {
	Phase       MovePhase
	BytesCopied int64
	BytesTotal  int64
	FilesCopied int
	FilesTotal  int
}

// PendingMove is a validated cross-device move ready to copy into the target
// bucket's staging area, commit atomically, and clean up the source.
type PendingMove struct {
	Name       string
	IsDir      bool
	SourcePath string
	TargetDir  string
	TargetPath string
	BytesTotal int64
	FilesTotal int
	run        func(ctx context.Context, onProgress func(MoveProgress)) error
}

// NewPendingMove constructs a PendingMove with a custom runner (used by tests and custom FileSystem implementations).
func NewPendingMove(
	name string,
	isDir bool,
	sourcePath, targetDir, targetPath string,
	bytesTotal int64,
	filesTotal int,
	run func(ctx context.Context, onProgress func(MoveProgress)) error,
) *PendingMove {
	return &PendingMove{
		Name:       name,
		IsDir:      isDir,
		SourcePath: sourcePath,
		TargetDir:  targetDir,
		TargetPath: targetPath,
		BytesTotal: bytesTotal,
		FilesTotal: filesTotal,
		run:        run,
	}
}

// Run executes the staged cross-device move, reporting progress and cleaning up
// temporary files if ctx is cancelled or an error occurs before commit.
func (p *PendingMove) Run(ctx context.Context, onProgress func(MoveProgress)) error {
	return p.run(ctx, onProgress)
}

func (fs *fsDB) renameTree(source, target string, overwrite, replaceTree bool) error {
	pending, err := fs.startRenameTree(source, target, overwrite, replaceTree, "")
	if err != nil || pending == nil {
		return err
	}
	return pending.Run(context.Background(), nil)
}

func (fs *fsDB) startRenameTree(source, target string, overwrite, replaceTree bool, targetDir string) (pending *PendingMove, err error) {
	event := audit.File(fs.actor, "move", target)
	event.From = source
	defer func() {
		if err != nil {
			event.Record(err)
		}
	}()
	src, err := fs.transferTarget(source, false)
	if err != nil {
		return nil, err
	}
	dst, err := fs.transferTarget(target, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrTargetNotExist
		}
		return nil, err
	}
	if src.index == dst.index {
		return nil, ErrSamePath
	}
	srcInfo, err := os.Lstat(src.disk)
	if err != nil {
		return nil, err
	}
	dstInfo, dstErr := os.Lstat(dst.disk)
	if dstErr != nil && !os.IsNotExist(dstErr) {
		return nil, dstErr
	}
	sameEntry := dstErr == nil &&
		os.SameFile(srcInfo, dstInfo) &&
		src.index.BucketID == dst.index.BucketID &&
		path.Dir(src.index.Path) == path.Dir(dst.index.Path) &&
		strings.EqualFold(path.Base(src.index.Path), path.Base(dst.index.Path))
	if treeContains(src.disk, filepath.Dir(dst.disk)) || (!sameEntry && treeContains(dst.disk, src.disk)) {
		return nil, ErrMoveIntoSelf
	}
	event.BucketID = dst.index.BucketID
	onCommit := func(bool) {
		if current, err := dst.bucket.db.GetFile(dst.index.BucketID, dst.index.Path); err == nil {
			moved := fileEventFromIndexed(db.FileEventMoved, fs.actor.Source, dst.bucket.bucket, current)
			moved.FromBucketID = src.bucket.bucket.ID
			moved.FromBucket = src.bucket.bucket.Name
			moved.FromPath = normalizeEventPath(src.index.Path)
			recordFileEvents(dst.bucket.db, moved)
		}
	}
	err = dst.publishEntry(src.disk, src.bucket, "", &src.index, nil, overwrite, replaceTree, sameEntry, &event, onCommit)
	if !isCrossDeviceError(err) {
		return nil, err
	}
	err = nil

	var bytesTotal int64
	var filesTotal int
	if !srcInfo.IsDir() {
		bytesTotal = srcInfo.Size()
		filesTotal = 1
	}
	if targetDir == "" {
		targetDir = "/" + dst.bucket.bucket.Name
		if dir := path.Dir(dst.index.Path); dir != "/" {
			targetDir += dir
		}
	}
	return &PendingMove{
		Name:       path.Base(src.index.Path),
		IsDir:      srcInfo.IsDir(),
		SourcePath: "/" + src.bucket.bucket.Name + src.index.Path,
		TargetDir:  targetDir,
		TargetPath: "/" + dst.bucket.bucket.Name + dst.index.Path,
		BytesTotal: bytesTotal,
		FilesTotal: filesTotal,
		run: func(ctx context.Context, onProgress func(MoveProgress)) error {
			return fs.crossDeviceMove(ctx, src, dst, srcInfo, overwrite, replaceTree, &event, onCommit, onProgress)
		},
	}, nil
}

func (fs *fsDB) crossDeviceMove(
	ctx context.Context,
	src, dst davTarget,
	srcInfo os.FileInfo,
	overwrite, replaceTree bool,
	event *audit.Event,
	onCommit func(bool),
	onProgress func(MoveProgress),
) (err error) {
	defer func() {
		if err != nil {
			event.Record(err)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	tracker := &copyProgressTracker{onProgress: onProgress}
	if srcInfo.IsDir() {
		bytesTotal, filesTotal, err := measureDiskTree(ctx, src.disk)
		if err != nil {
			return err
		}
		tracker.bytesTotal = bytesTotal
		tracker.filesTotal = filesTotal
	} else {
		tracker.bytesTotal = srcInfo.Size()
		tracker.filesTotal = 1
	}
	tracker.emit(MovePhaseCopying, true)

	if err := dst.bucket.makeSureTmpDirExist(); err != nil {
		return err
	}
	stageDir, err := os.MkdirTemp(dst.bucket.TmpDir(), "move-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	staged := filepath.Join(stageDir, "content")
	buf := make([]byte, 256*1024)
	if err := copyDiskTreeCtx(ctx, src.disk, staged, buf, tracker); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tracker.emit(MovePhaseCommitting, true)

	if err := dst.publishEntry(staged, src.bucket, src.disk, &src.index, nil, overwrite, replaceTree, false, event, onCommit); err != nil {
		return err
	}
	if rmErr := os.RemoveAll(src.disk); rmErr != nil {
		log.Error("remove cross-device move source: ", rmErr)
	}
	return nil
}

type copyProgressTracker struct {
	bytesCopied int64
	bytesTotal  int64
	filesCopied int
	filesTotal  int
	lastEmit    time.Time
	onProgress  func(MoveProgress)
}

func (t *copyProgressTracker) addBytes(n int64) {
	t.bytesCopied += n
	if t.bytesCopied > t.bytesTotal {
		t.bytesTotal = t.bytesCopied
	}
	t.emit(MovePhaseCopying, false)
}

func (t *copyProgressTracker) finishFile() {
	t.filesCopied++
	if t.filesCopied > t.filesTotal {
		t.filesTotal = t.filesCopied
	}
	t.emit(MovePhaseCopying, true)
}

func (t *copyProgressTracker) emit(phase MovePhase, force bool) {
	if t.onProgress == nil {
		return
	}
	now := time.Now()
	if !force && now.Sub(t.lastEmit) < 100*time.Millisecond {
		return
	}
	t.lastEmit = now
	t.onProgress(MoveProgress{
		Phase:       phase,
		BytesCopied: t.bytesCopied,
		BytesTotal:  t.bytesTotal,
		FilesCopied: t.filesCopied,
		FilesTotal:  t.filesTotal,
	})
}

func measureDiskTree(ctx context.Context, root string) (bytesTotal int64, filesTotal int, err error) {
	err = filepath.WalkDir(root, func(_ string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		filesTotal++
		if info.Mode().IsRegular() {
			bytesTotal += info.Size()
		}
		return nil
	})
	return bytesTotal, filesTotal, err
}

func copyDiskTreeCtx(ctx context.Context, src, dst string, buf []byte, tracker *copyProgressTracker) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(target, dst); err != nil {
			return err
		}
		tracker.finishFile()
		return nil
	case info.IsDir():
		if err := os.Mkdir(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyDiskTreeCtx(ctx, filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()), buf, tracker); err != nil {
				return err
			}
		}
		_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
		return nil
	case info.Mode().IsRegular():
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		for {
			if err := ctx.Err(); err != nil {
				_ = out.Close()
				return err
			}
			nr, rerr := in.Read(buf)
			if nr > 0 {
				nw, werr := out.Write(buf[:nr])
				if nw > 0 {
					tracker.addBytes(int64(nw))
				}
				if werr != nil {
					_ = out.Close()
					return werr
				}
				if nw != nr {
					_ = out.Close()
					return io.ErrShortWrite
				}
			}
			if errors.Is(rerr, io.EOF) {
				break
			}
			if rerr != nil {
				_ = out.Close()
				return rerr
			}
		}
		if err := out.Close(); err != nil {
			return err
		}
		_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
		tracker.finishFile()
		return nil
	default:
		return os.ErrPermission
	}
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
