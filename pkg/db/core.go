package db

import (
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/jerry-tao/fily/pkg/log"
)

// CreateBucket will set ID when return
func (s *sqliteDB) CreateBucket(bucket *Bucket) error {
	return s.RegisterBucket(bucket, nil)
}

// RegisterBucket checks database constraints before publishing a source
// marker. A failed binding rolls back the registration.
func (s *sqliteDB) RegisterBucket(bucket *Bucket, bind func(string) error) error {
	var marker any = bucket.MarkerID
	if bucket.MarkerID == "" {
		marker = sq.Expr("lower(hex(randomblob(16)))")
	}
	sql, args, err := sq.
		Insert("buckets").Columns(append(bucket.Columns(), "marker_id")...).
		Values(append(bucket.Values(), marker)...).ToSql()
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int
	var markerID string
	if err = tx.QueryRow(sql+" RETURNING id, marker_id", args...).Scan(&id, &markerID); err != nil {
		return wrapError(err)
	}
	if bind != nil {
		if err := bind(markerID); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	bucket.ID, bucket.MarkerID = id, markerID
	return nil
}

// GetBucketConfig avoids summing file sizes when only the bucket itself is needed.
func (s *sqliteDB) GetBucketConfig(id int) (*Bucket, error) {
	bucket := new(Bucket)
	err := s.db.Get(bucket, "SELECT * FROM buckets WHERE id=?", id)
	return bucket, err
}

func (s *sqliteDB) GetBucket(id int) (*Bucket, error) {
	sql, args, err := sq.Select("buckets.*,COALESCE(SUM(files.size), 0) AS size").
		From("buckets").
		LeftJoin("files ON files.bucket_id = buckets.id").
		Where(sq.Eq{"buckets.id": id}).GroupBy("buckets.id").ToSql()
	if err != nil {
		return nil, err
	}
	bucket := new(Bucket)
	err = s.db.Get(bucket, sql, args...)

	return bucket, err
}

// GetBucketConfigByName avoids summing file sizes when only the bucket itself is needed.
func (s *sqliteDB) GetBucketConfigByName(name string) (*Bucket, error) {
	bucket := new(Bucket)
	err := s.db.Get(bucket, "SELECT * FROM buckets WHERE name=?", name)
	return bucket, err
}

// ListBucketConfigs returns all buckets without aggregating file sizes.
func (s *sqliteDB) ListBucketConfigs() ([]*Bucket, error) {
	buckets := make([]*Bucket, 0)
	err := s.db.Select(&buckets, "SELECT * FROM buckets")
	return buckets, err
}

// GetBucketConfigByNameLookup fetches a bucket without summing file sizes when supported.
func GetBucketConfigByNameLookup(d Database, name string) (*Bucket, error) {
	if fast, ok := d.(interface {
		GetBucketConfigByName(string) (*Bucket, error)
	}); ok {
		return fast.GetBucketConfigByName(name)
	}
	return d.GetBucketByName(name)
}

// ListBucketConfigsLookup lists buckets without summing file sizes when supported.
func ListBucketConfigsLookup(d Database) ([]*Bucket, error) {
	if fast, ok := d.(interface {
		ListBucketConfigs() ([]*Bucket, error)
	}); ok {
		return fast.ListBucketConfigs()
	}
	return d.ListBucket()
}

// ListDirEntriesLookup lists directory entries without computing recursive directory sizes when supported.
func ListDirEntriesLookup(d Database, bucketID int, dir, prefix string, offset, limit uint64) ([]*File, int64, error) {
	if fast, ok := d.(interface {
		ListDirEntries(int, string, string, uint64, uint64) ([]*File, int64, error)
	}); ok {
		return fast.ListDirEntries(bucketID, dir, prefix, offset, limit)
	}
	return d.ListFile(bucketID, dir, prefix, offset, limit)
}

func (s *sqliteDB) GetBucketByName(name string) (*Bucket, error) {
	sql, args, err := sq.Select("buckets.*,COALESCE(SUM(files.size), 0) AS size").
		From("buckets").
		LeftJoin("files ON files.bucket_id = buckets.id").
		Where(sq.Eq{"buckets.name": name}).GroupBy("buckets.id").ToSql()
	if err != nil {
		return nil, err
	}

	bucket := new(Bucket)
	err = s.db.Get(bucket, sql, args...)

	return bucket, err
}

func (s *sqliteDB) ListBucket() ([]*Bucket, error) {
	sql, args, err := sq.Select("buckets.*,COALESCE(SUM(files.size), 0) AS size").
		From("buckets").
		LeftJoin("files ON files.bucket_id = buckets.id").
		GroupBy("buckets.id").ToSql()
	if err != nil {
		return nil, err
	}
	// we create am empty slice to avoid return null to api
	buckets := make([]*Bucket, 0)
	err = s.db.Select(&buckets, sql, args...)

	return buckets, err
}

// TODO not allow to update location
func (s *sqliteDB) UpdateBucket(bucket *Bucket) error {
	sql, args, err := sq.Update("buckets").
		SetMap(bucket.Map()).
		Where(sq.Eq{"id": bucket.ID}).ToSql()
	if err != nil {
		return err
	}
	result, err := s.db.Exec(sql, args...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return err
}

func (s *sqliteDB) DeleteBucket(id int) error {
	// TODO should delete files in the same time and other join table
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var rollbackErr error
	deleteFilesSQL, args, err := sq.Delete("files").Where(sq.Eq{"bucket_id": id}).ToSql()
	if err != nil {
		rollbackErr = tx.Rollback()
		log.Error("rollbackErr", rollbackErr)

		return err
	}
	_, err = tx.Exec(deleteFilesSQL, args...)
	if err != nil {
		rollbackErr = tx.Rollback()
		log.Error("rollbackErr", rollbackErr)

		return err
	}
	sql, args, err := sq.Delete("buckets").Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		rollbackErr = tx.Rollback()
		log.Error("rollbackErr", rollbackErr)

		return err
	}
	_, err = tx.Exec(sql, args...)
	if err != nil {
		rollbackErr = tx.Rollback()
		log.Error("rollbackErr", rollbackErr)

		return err
	}

	return tx.Commit()
}

func (s *sqliteDB) CreateFile(file *File) error {
	sql, args, err := sq.Insert("files").
		Columns(file.Columns()...).
		Values(file.Values()...).ToSql()
	if err != nil {
		return err
	}
	result, err := s.db.Exec(sql, args...)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	file.ID = int(id)

	return err
}

// StoreUploadedFile keeps the same file ID on overwrite. Holding the write
// transaction through the rename orders concurrent uploads to the same path.
func (s *sqliteDB) StoreUploadedFile(file *File, publish func() error) error {
	query, args, err := sq.Insert("files").
		Columns(file.Columns()...).
		Values(file.Values()...).
		Suffix(`ON CONFLICT(bucket_id, path) DO UPDATE SET
			name = excluded.name, directory = excluded.directory, is_dir = excluded.is_dir,
			checksum = excluded.checksum, size = excluded.size, mod_time = excluded.mod_time,
			mod = excluded.mod, ext = excluded.ext`).ToSql()
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int
	if err = tx.QueryRow(query+" RETURNING id", args...).Scan(&id); err != nil {
		return err
	}
	if err = publish(); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	file.ID = id
	return nil
}

func (s *sqliteDB) GetFile(bucketID int, path string) (*File, error) {
	// todo why not just use id
	sql, args, err := sq.Select("*").
		From("files").
		Where(sq.Eq{"bucket_id": bucketID, "path": path}).ToSql()
	if err != nil {
		return nil, err
	}
	file := new(File)
	err = s.db.Get(file, sql, args...)
	if err != nil {
		return nil, err
	}

	return file, nil
}

func (s *sqliteDB) GetFileByID(id int) (*File, error) {
	// todo why not just use id
	sql, args, err := sq.Select("*").
		From("files").
		Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return nil, err
	}
	file := new(File)
	err = s.db.Get(file, sql, args...)
	if err != nil {
		return nil, err
	}

	return file, nil
}

func (s *sqliteDB) UpdateFile(file *File) error {
	sql, args, err := sq.Update("files").
		SetMap(file.Map()).
		Where(sq.Eq{"id": file.ID}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

func (s *sqliteDB) IndexedFiles(bucketID int) ([]*File, error) {
	var files []*File
	err := s.db.Select(&files, "SELECT * FROM files WHERE bucket_id=?", bucketID)
	return files, err
}

// ListBucketObjects returns non-directory files in bucketID matching the
// S3 object key prefix (without a leading slash), ordered by binary UTF-8 path.
func (s *sqliteDB) ListBucketObjects(bucketID int, prefix string) ([]*File, error) {
	var files []*File
	if prefix == "" {
		err := s.db.Select(&files,
			`SELECT * FROM files WHERE bucket_id = ? AND is_dir = 0 ORDER BY path ASC`,
			bucketID,
		)
		return files, err
	}
	p := "/" + strings.TrimPrefix(prefix, "/")
	err := s.db.Select(&files,
		`SELECT * FROM files WHERE bucket_id = ? AND is_dir = 0 AND instr(path, ?) = 1 ORDER BY path ASC`,
		bucketID, p,
	)
	return files, err
}

// ListDirEntries lists directory entries without computing recursive directory sizes.
func (s *sqliteDB) ListDirEntries(bucketID int, dir, prefix string, offset, limit uint64) ([]*File, int64, error) {
	return s.listFiles(bucketID, dir, prefix, offset, limit, false)
}

// compare dir and prefix:
// if dir is not empty, then prefix is not used.
// dir only return files in the dir, prefix return files in the dir and sub dir.
func (s *sqliteDB) ListFile(bucketID int, dir, prefix string, offset, limit uint64) ([]*File, int64, error) {
	return s.listFiles(bucketID, dir, prefix, offset, limit, true)
}

func (s *sqliteDB) listFiles(bucketID int, dir, prefix string, offset, limit uint64, includeDirSize bool) ([]*File, int64, error) {
	countBuilder := sq.Select("COUNT(1)").From("files").Where(sq.Eq{"bucket_id": bucketID})
	sizeExpr := "files.size"
	if includeDirSize {
		sizeExpr = `CASE
            WHEN files.is_dir THEN COALESCE((
                SELECT SUM(f2.size)
                FROM files f2
                WHERE f2.bucket_id = files.bucket_id
                  AND f2.is_dir = 0
                  AND f2.path >= rtrim(files.path, '/') || '/'
                  AND f2.path < rtrim(files.path, '/') || '0'
            ), 0)
            ELSE files.size
        END AS size`
	}
	queryBuilder := sq.Select(`
        files.id,
        files.bucket_id,
        files.name,
        files.checksum,
        ` + sizeExpr + `,
        files.mod_time,
        files.path,
        files.directory,
        files.mod,
        files.is_dir,
        files.ext`).
		From("files").
		Where(sq.Eq{"files.bucket_id": bucketID})

	// 添加目录过滤条件,
	if dir != "" {
		queryBuilder = queryBuilder.Where(sq.Eq{"files.directory": dir}).Where(sq.NotEq{"files.path": dir})
		countBuilder = countBuilder.Where(sq.Eq{"directory": dir}).Where(sq.NotEq{"path": dir})
	} else if prefix != "" {
		queryBuilder = queryBuilder.Where(sq.Like{"files.path": prefix + "%"})
		countBuilder = countBuilder.Where(sq.Like{"path": prefix + "%"})
	}

	// 添加分页条件
	if limit != 0 {
		queryBuilder = queryBuilder.Limit(limit)
	}

	if offset != 0 {
		queryBuilder = queryBuilder.Offset(offset)
	}

	// 生成 SQL 语句和参数
	querySQL, queryArgs, err := queryBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}
	countSQL, countArgs, err := countBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}

	// 执行查询
	files := make([]*File, 0)
	err = s.db.Select(&files, querySQL, queryArgs...)
	if err != nil {
		return nil, 0, err
	}

	// 获取总记录数
	var count int64
	err = s.db.Get(&count, countSQL, countArgs...)
	if err != nil {
		return nil, 0, err
	}

	return files, count, nil
}

func (s *sqliteDB) DeleteFile(id int) error {
	sql, args, err := sq.Delete("files").Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

// DeleteFileTree matches the indexed path and its descendants literally.
func (s *sqliteDB) DeleteFileTree(bucketID int, path string) error {
	_, err := s.db.Exec(`DELETE FROM files WHERE bucket_id = ?
		AND (path = ? OR instr(path, ?) = 1)`, bucketID, path, strings.TrimSuffix(path, "/")+"/")
	return err
}

func (s *sqliteDB) SearchFile(key, ext string) ([]*File, error) {
	query := sq.Select("*").
		From("files").
		Where(sq.Like{"path": key + "%"})
	if ext != "" {
		query = query.Where(sq.Eq{"ext": ext})
	}
	sql, args, err := query.ToSql()
	if err != nil {
		return nil, err
	}
	files := make([]*File, 0)
	err = s.db.Select(&files, sql, args...)

	return files, err
}
