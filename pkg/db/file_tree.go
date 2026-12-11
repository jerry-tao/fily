package db

import (
	"os"
	"path"
	"strings"

	sq "github.com/Masterminds/squirrel"
)

// FileTreePath is a slash-separated, bucket-relative index path.
type FileTreePath struct {
	BucketID int
	Path     string
}

// PublishFileTree replaces the destination index and publishes the filesystem
// rename under the same writer transaction. Moving rows preserves file IDs.
func (s *sqliteDB) PublishFileTree(target FileTreePath, movedFrom *FileTreePath, copied []*File, publish func() error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM files WHERE bucket_id = ? AND (path = ? OR instr(path, ?) = 1)`,
		target.BucketID, target.Path, target.Path+"/"); err != nil {
		return err
	}
	if movedFrom != nil {
		from := movedFrom.Path
		result, err := tx.Exec(`UPDATE files SET bucket_id = ?,
			path = ? || substr(path, length(?) + 1),
			directory = CASE WHEN path = ? THEN ? ELSE ? || substr(directory, length(?) + 1) END,
			name = CASE WHEN path = ? THEN ? ELSE name END,
			ext = CASE WHEN path = ? THEN ? ELSE ext END
			WHERE bucket_id = ? AND (path = ? OR instr(path, ?) = 1)`,
			target.BucketID, target.Path, from, from, path.Dir(target.Path), target.Path, from,
			from, path.Base(target.Path), from, strings.ToLower(path.Ext(target.Path)), movedFrom.BucketID, from, from+"/")
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return os.ErrNotExist
		}
	}
	for _, file := range copied {
		query, args, err := sq.Insert("files").Columns(file.Columns()...).Values(file.Values()...).ToSql()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(query, args...); err != nil {
			return err
		}
	}
	if err := publish(); err != nil {
		return err
	}
	return tx.Commit()
}

// IndexedSubtree uses the (bucket_id, path) index even for names containing LIKE wildcards.
// In binary path order the descendants fall between the slash and its successor '0'.
func (s *sqliteDB) IndexedSubtree(bucketID int, path string) ([]*File, error) {
	var files []*File
	const columns = `SELECT files.*, EXISTS(SELECT 1 FROM image_fingerprints WHERE file_id=files.id)
		AS has_image_fingerprint FROM files WHERE bucket_id = ?`
	err := s.db.Select(&files, columns+`
		AND path = ? UNION ALL `+columns+` AND path >= ? AND path < ?`, bucketID, path, bucketID, path+"/", path+"0")
	return files, err
}
