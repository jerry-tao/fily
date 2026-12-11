package db

import (
	"io/fs"
	"strings"
	"time"
)

// FileChecksum describes one regular file in the bucket's index.
type FileChecksum struct {
	ID       int
	Size     int64
	ModTime  time.Time
	Checksum string // lowercase hexadecimal XXH3-64
}

type FileChecksumStore interface {
	SaveFileChecksum(file *File, checksum []byte) error
	FileChecksums(bucketID int) (map[string]FileChecksum, error)
}

// FileChecksums reads only the fields needed for backup, keyed by slash-separated
// bucket-relative path. Legacy rows without a usable XXH3 digest are cache misses.
func (s *sqliteDB) FileChecksums(bucketID int) (map[string]FileChecksum, error) {
	rows, err := s.db.Query(`SELECT id,path,size,mod_time,lower(hex(checksum)) FROM files
		WHERE bucket_id=? AND is_dir=0 AND (mod & ?)=0`, bucketID, int64(fs.ModeType))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := make(map[string]FileChecksum)
	for rows.Next() {
		var path string
		var f FileChecksum
		if err := rows.Scan(&f.ID, &path, &f.Size, &f.ModTime, &f.Checksum); err != nil {
			return nil, err
		}
		files[strings.TrimPrefix(path, "/")] = f
	}
	return files, rows.Err()
}

const fileVersion = `id=? AND bucket_id=? AND path=? AND size=? AND mod_time=? AND is_dir=0 AND (mod & ?)=0`

func versionArgs(file *File) []any {
	return []any{file.ID, file.BucketID, file.Path, file.Size, file.ModTime, int64(fs.ModeType)}
}

// Publish only to the indexed version that was read. Moves, removals, and
// subsequent content versions must never inherit an older digest.
func (s *sqliteDB) SaveFileChecksum(file *File, checksum []byte) error {
	if len(checksum) != 8 {
		return ErrInvalidValue
	}
	_, err := s.db.Exec("UPDATE files SET checksum=? WHERE "+fileVersion+" AND coalesce(length(checksum),0)<>8", append([]any{checksum}, versionArgs(file)...)...)
	return err
}
