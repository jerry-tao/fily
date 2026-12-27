package fs

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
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
	return d.stat.Mode()
}

func (d *dbs) ModTime() time.Time {
	return d.stat.ModTime()
}

func (d *dbs) IsDir() bool {
	return d.file.IsDir
}

func (d *dbs) Sys() any {
	return d.stat.Sys()
}

func (d *dbs) AbsPath() string {
	return filepath.Join(d.location, d.file.Path)
}

type dbb struct {
	changes     *IndexChanges
	incremental bool
	skipEvents  bool
	hashAll     bool
	db          db.Database
	bucket      *db.Bucket
}

type dbf struct {
	event         *audit.Event
	source        string
	db            db.Database
	f             *os.File
	file          *db.File
	writeErr      error
	discarded     bool
	strictReaddir bool
	location      string
	callback      func(*dbf) error
}

func (d *dbf) Readdir(count int) ([]fs.FileInfo, error) {
	files, _, err := db.ListDirEntriesLookup(d.db, d.file.BucketID, d.file.Path, "", 0, 0)
	if err != nil {
		return nil, err
	}
	root, rootErr := OpenBucketRoot(d.location)
	if rootErr == nil {
		defer root.Close()
	}
	infos := make([]fs.FileInfo, 0, len(files))
	for _, file := range files {
		var stat os.FileInfo
		if rootErr != nil {
			err = rootErr
		} else {
			local, cleanErr := cleanBucketRelPath(file.Path)
			if cleanErr != nil {
				err = cleanErr
			} else {
				stat, err = root.Stat(local)
			}
		}
		// A recursive copy must fail if an indexed child cannot be read.
		if err != nil && d.strictReaddir {
			return nil, err
		}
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
	n, err := d.f.Write(p)
	if err != nil {
		d.writeErr = err
	}
	return n, err
}

func (d *dbf) ReadFrom(r io.Reader) (int64, error) {
	n, err := d.f.ReadFrom(r)
	if err != nil {
		d.writeErr = err
	}
	return n, err
}

func (d *dbf) Stat() (fs.FileInfo, error) {
	return d.f.Stat()
}

func (d *dbf) Read(bytes []byte) (int, error) {
	return d.f.Read(bytes)
}

func (d *dbf) Discard() error {
	if d.discarded {
		return nil
	}
	d.discarded = true
	d.event = nil
	if d.callback == nil {
		return d.f.Close()
	}
	err := d.f.Close()
	_ = os.Remove(d.f.Name())
	return err
}

// DiscardFile aborts a staged file without committing it to its final destination.
func DiscardFile(f File) error {
	if f == nil {
		return nil
	}
	if d, ok := f.(interface{ Discard() error }); ok {
		return d.Discard()
	}
	return f.Close()
}

func (d *dbf) Close() (err error) {
	if d.discarded {
		return nil
	}
	if d.callback == nil {
		return d.f.Close()
	}
	if d.event != nil {
		defer func() {
			if err != nil {
				d.event.Record(err)
			}
			d.event = nil
		}()
	}
	defer os.Remove(d.f.Name())
	if err := d.f.Close(); err != nil {
		return err
	}
	if d.writeErr != nil {
		return d.writeErr
	}
	return d.callback(d)
}

func (d *dbf) Size() int64 {
	return d.file.Size
}

// TODO does all create tmp first?
func (d *dbb) Create(name string) (File, error) {
	f, err := d.stageFile(name, 0o666)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (d *dbb) stageFile(name string, perm os.FileMode) (*dbf, error) {
	err := d.makeSureTmpDirExist()
	if err != nil {
		return nil, err
	}
	const (
		tmpFileKeyLen = 12
	)
	tmpKey := util.GenRandomKey(tmpFileKeyLen)
	tmpFile, err := os.OpenFile(filepath.Join(d.TmpDir(), tmpKey), os.O_CREATE|os.O_EXCL|os.O_RDWR, perm)
	if err != nil {
		return nil, err
	}

	name = d.cleanName(name)
	return &dbf{
		f: tmpFile,
		file: &db.File{
			BucketID:  d.bucket.ID,
			Name:      path.Base(name),
			Path:      name,
			Directory: path.Dir(name),
			Ext:       strings.ToLower(path.Ext(name)),
		},
		location: name,
		callback: d.onFileClosed,
	}, nil
}

func (d *dbb) TmpDir() string {
	return filepath.Join(d.bucket.Location, ".tmp")
}

// makeSureTmpDirExist makes sure the tmp dir exist
// it should be created when the bucket is created
func (d *dbb) makeSureTmpDirExist() error {
	// if it's exist, we won't change it hidden anymore.
	if info, err := os.Lstat(d.TmpDir()); err == nil {
		if !info.IsDir() {
			return os.ErrInvalid
		}
		return nil
	}
	// Create only the staging directory. A missing bucket may be on an
	// unmounted disk and must not become an empty source for the next sync.
	if err := os.Mkdir(d.TmpDir(), os.ModePerm); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	// if windows {
	if runtime.GOOS == "windows" {
		cmd := executable.HideWindow(exec.Command("attrib", "+h", d.TmpDir()))
		if err := cmd.Run(); err != nil {
			log.Error("create hidden fold fail", err)
		}
	}

	return nil
}

func (d *dbb) onFileClosed(file *dbf) error {
	if err := CheckBucketMarker(d.bucket.Location, d.bucket.MarkerID); err != nil {
		return err
	}
	target := filepath.Join(d.bucket.Location, file.location)
	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return err
	}
	return d.storeFile(file, target, true)
}

func (d *dbb) storeFile(file *dbf, target string, overwrite bool) error {
	staged := file.f.Name()
	info, err := os.Stat(staged)
	if err != nil {
		return err
	}
	if d.hashAll && len(file.file.Checksum) != 8 {
		file.file.Checksum, err = Hash("xxh3", staged)
		if err != nil {
			return err
		}
	}
	file.file.Size = info.Size()
	file.file.ModTime = info.ModTime()
	file.file.Mod = info.Mode()
	return d.install(staged, target, overwrite, false, file.event, func(publish func() error) error {
		if err := d.db.StoreUploadedFile(file.file, publish); err != nil {
			return err
		}
		if file.event != nil {
			file.event.After = indexedState(file.file)
		}
		return nil
	}, func(existed bool) {
		evType := db.FileEventCreated
		if existed {
			evType = db.FileEventModified
		}
		recordFileEvents(d.db, fileEventFromIndexed(evType, file.source, d.bucket, file.file))
	})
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
	stat, err := StatInBucket(d.bucket.Location, file.Path)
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
	return d.mkdirAll(name, perm, db.FileEventSourceSystem)
}

func (d *dbb) mkdirAll(name string, perm fs.FileMode, source string) error {
	publishMu.Lock()
	defer publishMu.Unlock()
	defer treeRevision.Add(1)
	name = d.cleanName(name)
	err := MkdirAllInBucket(d.bucket.Location, name, perm)
	if err != nil {
		return err
	}
	paths := strings.Split(strings.TrimPrefix(name, Sep), Sep)

	var dirPath string
	var created []db.FileEvent
	for i := range paths {
		dirPath = dirPath + Sep + paths[i]
		stat, err := StatInBucket(d.bucket.Location, dirPath)
		if err != nil {
			// TODO it should not be nil at all
			return err
		}
		// if it's already exist, we ignore it.
		f, err := d.db.GetFile(d.bucket.ID, dirPath)
		if err == nil && f.IsDir {
			continue
		}
		entry := &db.File{
			BucketID:  d.bucket.ID,
			Name:      paths[i],
			ModTime:   stat.ModTime(),
			Directory: filepath.Dir(dirPath),
			Path:      dirPath,
			Mod:       stat.Mode(),
			IsDir:     true,
		}
		err = d.db.CreateFile(entry)
		if err != nil {
			return err
		}
		created = append(created, fileEventFromIndexed(db.FileEventCreated, source, d.bucket, entry))
	}
	recordFileEvents(d.db, created...)

	return nil
}

func (d *dbb) removeAll(file string, event audit.Event) (err error) {
	publishMu.Lock()
	defer publishMu.Unlock()
	defer treeRevision.Add(1)
	event.BucketID = d.bucket.ID
	event.Path = path.Clean("/" + d.cleanName(file))
	defer func() { event.Record(err) }()
	if _, err := resolveDAVPath(d, file, false); err != nil {
		return err
	}
	info, err := d.Stat(file)
	if err != nil {
		return err
	}
	current := info.(*dbs)
	var children []*db.File
	if info.IsDir() {
		// The index is gone after deletion. Snapshot descendants before deleting
		// so both audit records and file events cover removed children.
		children, err = d.db.IndexedSubtree(d.bucket.ID, event.Path)
		if err != nil {
			log.Error("snapshot deleted subtree: ", err)
		}
	}
	if audit.Enabled() {
		event.Before = indexedState(current.file)
		if current.stat.Size() != current.file.Size || !current.stat.ModTime().Equal(current.file.ModTime) {
			// An external edit may still be waiting for the next scan.
			event.Before = audit.Snapshot(current.stat)
			event.Before.FileID = current.file.ID
		}
	}
	if err := CheckBucketMarker(d.bucket.Location, d.bucket.MarkerID); err != nil {
		return err
	}
	if err := RemoveAllInBucket(d.bucket.Location, event.Path); err != nil {
		return err
	}
	if err := d.db.DeleteFileTree(d.bucket.ID, event.Path); err != nil {
		event.Status = "index_failed"
		return err
	}
	deleted := make([]db.FileEvent, 0, 1+len(children))
	rootEvent := fileEventFromIndexed(db.FileEventDeleted, event.Actor.Source, d.bucket, current.file)
	if current.stat != nil && (current.stat.Size() != current.file.Size || !current.stat.ModTime().Equal(current.file.ModTime)) {
		rootEvent.Size = current.stat.Size()
		t := current.stat.ModTime().UTC()
		rootEvent.ModTime = &t
	}
	deleted = append(deleted, rootEvent)
	for _, file := range children {
		if file.Path != event.Path {
			deleted = append(deleted, fileEventFromIndexed(db.FileEventDeleted, event.Actor.Source, d.bucket, file))
			if audit.Enabled() {
				child := event
				child.Path, child.Before = file.Path, indexedState(file)
				child.Record(nil)
			}
		}
	}
	recordFileEvents(d.db, deleted...)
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

	return WalkBucketFiles(d.bucket.Location, root, &d.bucket.MarkerID, func(rel string, info os.FileInfo) error {
		if rel == "." {
			return fn("", info, nil)
		}
		return fn(string(filepath.Separator)+rel, info, nil)
	})
}

type WalkFunc func(path string, info *db.File, err error) error

func (d *dbb) walkDB(root string, fn WalkFunc) error {
	files, _, err := db.ListDirEntriesLookup(d.db, d.bucket.ID, "", root, 0, 0)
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

// IndexFailures counts entries that could not be written during a completed walk.
type IndexFailures int

func (n IndexFailures) Error() string {
	return fmt.Sprintf("%d 个文件或目录未能更新索引", n)
}

// Preserve the count error for callers that only need to detect a partial scan.
type IndexIssues []db.NotificationDetail

func (issues IndexIssues) Error() string { return issues.Unwrap().Error() }
func (issues IndexIssues) Unwrap() error { return IndexFailures(len(issues)) }

func (d *dbb) Index() (err error) {
	scan := beginScan(d.bucket, "full")
	defer func() { scan.finish(err) }()
	if err := CheckBucketMarker(d.bucket.Location, d.bucket.MarkerID); err != nil {
		return err
	}
	if err := d.makeSureTmpDirExist(); err != nil {
		return err
	}
	revision := treeRevision.Load()
	indexes, err := d.collectFiles()
	if err != nil {
		return err
	}

	files, err := d.db.IndexedFiles(d.bucket.ID)
	if err != nil {
		log.Println(err)
		return err
	}
	// Avoid flooding the event log with pre-existing files during a bucket's first index.
	d.skipEvents = !slices.ContainsFunc(files, func(f *db.File) bool { return f.Path == "/" })
	_, retry, err := d.reconcile(indexes, files, revision, scan)
	if len(retry) > 0 {
		return errors.Join(err, DeferredPaths(retry))
	}
	return err
}

// Reconcile a complete snapshot of the selected paths. Only changed regular
// files need a second observation; all of them share one quiet interval.
func (d *dbb) reconcile(indexes map[string]os.FileInfo, files []*db.File, revision uint64, scan *scanAudit) (indexed, retry []string, err error) {
	var events []db.FileEvent
	defer func() { recordFileEvents(d.db, events...) }()
	dbfiles := make(map[string]*db.File, len(files))
	for _, file := range files {
		if _, ok := indexes[file.Path]; !ok {
			if err := d.removeMissingIndexEntry(file, revision, scan, &events); err != nil {
				scan.entry(file.Path, file, nil, err)
				return nil, nil, err
			}
		} else {
			dbfiles[file.Path] = file
		}
	}
	paths := slices.Sorted(maps.Keys(indexes))
	var failures IndexIssues
	var waitUntil time.Time
	for _, file := range paths {
		info := indexes[file]
		if info.Mode().IsRegular() && !d.indexCurrent(info, dbfiles[file]) {
			waitUntil = time.Now().Add(FileQuietPeriod)
			break
		}
	}
	// Publish directories immediately so the first scan can be browsed.
	for _, dirs := range []bool{true, false} {
		if !dirs && !waitUntil.IsZero() {
			time.Sleep(time.Until(waitUntil))
		}
		for _, file := range paths {
			info := indexes[file]
			if info.IsDir() != dirs {
				continue
			}
			if err := d.indexEntry(file, info, dbfiles[file], scan, &events); err != nil {
				scan.entry(file, dbfiles[file], nil, err)
				if errors.Is(err, ErrFileChanging) {
					retry = append(retry, file)
				} else {
					failures = append(failures, d.bucket.IndexIssue(file, err.Error()))
					log.Errorf("index %s: %v", file, err)
				}
			} else if d.incremental && !dirs {
				indexed = append(indexed, file)
			}
		}
	}
	if len(failures) > 0 {
		return indexed, retry, failures
	}
	return indexed, retry, nil
}

func (d *dbb) reconcileEventSource() string {
	if d.incremental {
		return db.FileEventSourceWatch
	}
	return db.FileEventSourceScan
}

// A transfer may have published or moved this row since the directory walk.
func (d *dbb) removeMissingIndexEntry(file *db.File, revision uint64, scan *scanAudit, events *[]db.FileEvent) error {
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := CheckBucketMarker(d.bucket.Location, d.bucket.MarkerID); err != nil {
		return err
	}
	if treeRevision.Load() != revision {
		if _, err := LstatInBucket(d.bucket.Location, file.Path); !os.IsNotExist(err) {
			return err
		}
		current, err := d.db.GetFile(d.bucket.ID, file.Path)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil || current.ID != file.ID {
			return err
		}
	}
	if err := d.db.DeleteFile(file.ID); err != nil {
		return err
	}
	scan.entry(file.Path, file, nil, nil)
	d.changes.record(file.Path, file, nil)
	if !d.skipEvents && file.Path != "/" {
		*events = append(*events, fileEventFromIndexed(db.FileEventDeleted, d.reconcileEventSource(), d.bucket, file))
	}
	return nil
}

func (d *dbb) Open(name string) (File, error) {
	name = d.cleanName(name)
	// TODO What's the point of query db anyway?
	dbFile, err := d.db.GetFile(d.bucket.ID, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	file, err := OpenInBucket(d.bucket.Location, dbFile.Path)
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

func (d *dbb) verifyCachedHash(info os.FileInfo, existing *db.File) bool {
	// An editor or sync tool can preserve both size and timestamp. A real
	// notification invalidates a cached digest even when these fields match.
	return d.incremental && info.Mode().IsRegular() && existing != nil && len(existing.Checksum) > 0
}

func (d *dbb) indexCurrent(info os.FileInfo, existing *db.File) bool {
	// A watcher event can be the only indication of an in-place edit. Publish
	// the observed version to invalidate its visual signature even in lazy hash mode.
	if d.incremental && existing != nil && existing.HasImageFingerprint {
		return false
	}
	return existing != nil && !d.verifyCachedHash(info, existing) && existing.IsDir == info.IsDir() &&
		existing.Mod.Type() == info.Mode().Type() && existing.ModTime.Equal(info.ModTime()) &&
		(info.IsDir() || (existing.Size == info.Size() && (!d.hashAll || len(existing.Checksum) == 8)))
}

func (d *dbb) indexEntry(file string, info os.FileInfo, existing *db.File, scan *scanAudit, events *[]db.FileEvent) error {
	if d.indexCurrent(info, existing) {
		scan.entry(file, existing, existing, nil)
		return nil
	}

	entry := &db.File{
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
	filename := filepath.Join(d.bucket.Location, file)
	if info.Mode().IsRegular() {
		f, err := OpenFileVersion(filename, info)
		if err != nil {
			return err
		}
		defer f.Close()
		if d.hashAll || d.verifyCachedHash(info, existing) {
			entry.Checksum, err = XXHash(f)
			if err != nil {
				return err
			}
		}
	} else if !entry.IsDir {
		// Confine non-regular entries (such as symlinks) strictly to the bucket
		// root via os.Root so escaping symlinks are rejected in both hash and
		// lazy-hash modes.
		if d.hashAll {
			checksum, err := HashInBucket(d.bucket.Location, file)
			if err != nil {
				return err
			}
			entry.Checksum = checksum
		} else if _, err := StatInBucket(d.bucket.Location, file); err != nil {
			return err
		}
	}

	// Hash outside the publication lock. A move during the scan must not
	// recreate an index entry at the old location.
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := CheckBucketMarker(d.bucket.Location, d.bucket.MarkerID); err != nil {
		return err
	}
	current, err := os.Lstat(filename)
	if file == "/" {
		current, err = os.Stat(d.bucket.Location)
	}
	if err != nil {
		return err
	}
	if !os.SameFile(current, info) {
		return ErrFileChanging
	}
	if !entry.IsDir && (current.Size() != entry.Size || !current.ModTime().Equal(entry.ModTime)) {
		return ErrFileChanging
	}
	if existing == nil {
		err = d.db.CreateFile(entry)
	} else {
		entry.ID = existing.ID
		err = d.db.UpdateFile(entry)
	}
	if err == nil {
		scan.entry(file, existing, entry, nil)
		d.changes.record(file, existing, entry)
		if !d.skipEvents && file != "/" {
			if existing == nil {
				*events = append(*events, fileEventFromIndexed(db.FileEventCreated, d.reconcileEventSource(), d.bucket, entry))
			} else if !sameIndexedVersion(existing, entry) {
				*events = append(*events, fileEventFromIndexed(db.FileEventModified, d.reconcileEventSource(), d.bucket, entry))
			}
		}
	}
	return err
}
