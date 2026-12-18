package fs

import (
	"io/fs"
	"os"
	"path/filepath"
)

type Dir struct {
	Name string `json:"name"`
	More bool   `json:"more"`
	Path string `json:"path"`
}

// IndexedFileSystem also reports the changes published during a whole-bucket scan.
type IndexedFileSystem interface {
	FileSystem
	IndexBucketChanges(bucket string) (IndexChanges, error)
}

// StrictRenamer renames an entry to an exact target path without overwriting
// existing entries or descending into an existing target directory.
type StrictRenamer interface {
	RenameExact(source, target string) error
}

// StrictMkdir creates a single directory at an exact path without overwriting
// an existing entry or creating missing parent directories.
type StrictMkdir interface {
	MkdirExact(name string, perm os.FileMode) error
}

// AsyncMover performs an instant same-volume move when possible, or returns a
// PendingMove that runs a cancellable cross-device copy-and-commit with progress.
type AsyncMover interface {
	StartMove(source, target string) (*PendingMove, error)
}

// FileSystem is the interface that wraps the basic file system methods.
type FileSystem interface {
	Open(name string) (File, error) // open the name, if not exist, return error.
	OpenFile(name string, flag int, perm os.FileMode) (File, error)
	Create(name string) (File, error) // create the file, if exist, return error.
	// TODO convert no rows to not exist error.
	// Stat returns the FileInfo for the named file, but exclude following:
	Stat(name string) (FileInfo, error)
	// TODO Not allow to create dir in root
	Mkdir(name string, perm os.FileMode) error
	MkdirAll(name string, perm fs.FileMode) error
	// Walk only iterate the file in db.
	Walk(root string, walkFn WalkFunc) error
	RemoveAll(file string) error
	Rename(src, dst string) error
	Copy(source string, target string) error
	Move(source string, target string) error
	// WalkFile will walk the real file system rather than the file in db,
	// but still, we will skip .tmp folder, and the path will be /bucket/path.
	// the path will be slash separated.
	WalkFile(root string, walkFn filepath.WalkFunc) error

	// todo The xxxByID methods are used to get file info by id.
	// TODO should we add this method?
	Index() error
	IndexBucket(bucket string) error

	// RemoveAllByID(id int) error
}

// Sep is the path separator.
// We use / on all systems, include windows.
// We will call localize if we need to convert it to windows path.
// except bucket.location, this is system specific.
const Sep = "/"
