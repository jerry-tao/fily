package db

import (
	"errors"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/log"
)

// PhotoImageExtensions and PhotoVideoExtensions define the supported photo library extensions.
var (
	PhotoImageExtensions = append([]string{".jpg", ".jpeg", ".png", ".heic", ".webp", ".gif", ".tiff"}, dng.Extensions...)
	PhotoVideoExtensions = []string{".mp4", ".mov", ".lrv"}
)

type Options func(sq.SelectBuilder) sq.SelectBuilder

func Limit(limit uint64) Options {
	return func(sb sq.SelectBuilder) sq.SelectBuilder {
		if limit != 0 {
			return sb.Limit(limit)
		}

		return sb
	}
}

func Offset(offset uint64) Options {
	return func(sb sq.SelectBuilder) sq.SelectBuilder {
		if offset != 0 {
			return sb.Offset(offset)
		}

		return sb
	}
}

func Eq(column string, value interface{}, except interface{}) Options {
	return func(sb sq.SelectBuilder) sq.SelectBuilder {
		if value != except {
			return sb.Where(sq.Eq{column: value})
		}

		return sb
	}
}

func Range(column string, start, end interface{}) Options {
	return func(builder sq.SelectBuilder) sq.SelectBuilder {
		if start != nil && end != nil {
			return builder.Where(sq.And{
				sq.GtOrEq{column: start},
				sq.LtOrEq{column: end},
			})
		}

		return builder
	}
}

func If(condition bool, f func() Options) Options {
	if condition {
		return f()
	}

	return func(sb sq.SelectBuilder) sq.SelectBuilder {
		return sb
	}
}

func (s *sqliteDB) CreatePhoto(photo *Photo) error {
	var assignments []string
	for _, column := range photo.Columns() {
		assignments = append(assignments, column+"=excluded."+column)
	}
	assignments = append(assignments, "needs_metadata_scan=0")
	sql, args, err := sq.
		Insert("photos").
		Columns(photo.Columns()...).
		Values(photo.Values()...).
		Suffix("ON CONFLICT(file_id) DO UPDATE SET " + strings.Join(assignments, ",") + " RETURNING id").
		ToSql()
	if err != nil {
		return err
	}
	return s.db.QueryRow(sql, args...).Scan(&photo.ID)
}

// PhotosInBuckets returns a reader for one snapshot of the configured sources.
func (s *sqliteDB) PhotosInBuckets(ids []int) PhotoReader {
	return &sqliteDB{db: s.db, photoBuckets: append([]int{}, ids...)}
}

func (s *sqliteDB) photoRows(columns ...string) sq.SelectBuilder {
	rows := sq.Select(columns...).From("photos").
		Join("files ON files.id = photos.file_id").
		Join("buckets ON buckets.id = files.bucket_id")
	if s.photoBuckets != nil {
		rows = rows.Where(sq.Eq{"files.bucket_id": s.photoBuckets})
	}
	return rows
}

const photoColumns = `photos.*, files.name AS file_name, files.path AS file_path, coalesce(files.size, 0) AS file_size,
 buckets.id AS bucket_id, buckets.name AS bucket_name,
 CASE WHEN photos.exposure_time_numerator > 0 AND photos.exposure_time_denominator > 0
 THEN printf('%d/%d', photos.exposure_time_numerator, photos.exposure_time_denominator) ELSE '' END AS exposure_display`

func (s *sqliteDB) ListPhotos(
	bucketID int,
	albumID int,
	city string,
	timeRange []int64,
	photoType PhotoType,
	live *bool,
	offset, limit uint64,
) ([]*Photo, int64, error) {
	base := s.photoRows()
	for _, opt := range buildPhotoOptions(bucketID, albumID, city, timeRange, photoType, live) {
		base = opt(base)
	}
	return s.photoPage(base, offset, limit)
}

func (s *sqliteDB) ListGroupPhotos(group, key string, offset, limit uint64) ([]*Photo, int64, error) {
	column, err := photoGroupKey(group)
	if err != nil {
		return nil, 0, err
	}
	return s.photoPage(s.photoRows().Where(sq.Eq{column: key}), offset, limit)
}

// Count media directly in each indexed directory, including empty folders and sources.
type PhotoFolder struct {
	BucketID   int    `db:"bucket_id" json:"bucketId"`
	BucketName string `db:"bucket_name" json:"bucketName"`
	Path       string `db:"folder_path" json:"path"`
	Count      int    `db:"count" json:"count"`
}

const photoDirectory = "coalesce(nullif(rtrim(files.directory, '/'), ''), '/')"

func (s *sqliteDB) ListPhotoFolders() ([]PhotoFolder, error) {
	rows := sq.Select("buckets.id AS bucket_id", "buckets.name AS bucket_name",
		"CASE WHEN files.is_dir THEN files.path ELSE "+photoDirectory+" END AS folder_path", "count(photos.id) AS count").
		From("buckets").
		LeftJoin("files ON files.bucket_id = buckets.id").
		LeftJoin("photos ON photos.file_id = files.id").
		GroupBy("buckets.id", "folder_path").
		OrderBy("buckets.name COLLATE NOCASE", "buckets.id", "folder_path")
	if s.photoBuckets != nil {
		rows = rows.Where(sq.Eq{"buckets.id": s.photoBuckets})
	}
	query, args, err := rows.ToSql()
	if err != nil {
		return nil, err
	}
	folders := make([]PhotoFolder, 0)
	err = s.db.Select(&folders, query, args...)
	return folders, err
}

func (s *sqliteDB) ListFolderPhotos(bucketID int, directory string, offset, limit uint64) ([]*Photo, int64, error) {
	rows := s.photoRows().Where(sq.Eq{"files.bucket_id": bucketID, photoDirectory: directory})
	return s.photoPage(rows, offset, limit)
}

func (s *sqliteDB) photoPage(base sq.SelectBuilder, offset, limit uint64) ([]*Photo, int64, error) {
	queryBuilder := base.Columns(photoColumns).OrderBy("photos.time DESC", "photos.id DESC")
	countBuilder := base.Columns("COUNT(*)")
	if limit > 0 {
		queryBuilder = queryBuilder.Limit(limit).Offset(offset)
	} else if offset > 0 {
		queryBuilder = queryBuilder.Suffix("LIMIT -1 OFFSET ?", offset)
	}
	querySQL, queryArgs, err := queryBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}
	countSQL, countArgs, err := countBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}

	photos := make([]*Photo, 0)
	err = s.db.Select(&photos, querySQL, queryArgs...)
	if err != nil {
		return nil, 0, err
	}

	var count int64
	err = s.db.Get(&count, countSQL, countArgs...)
	if err != nil {
		return nil, 0, err
	}

	return photos, count, nil
}

func buildPhotoOptions(bucketID int, albumID int, city string, timeRange []int64, photoType PhotoType, live *bool) []Options {
	return []Options{
		Eq("files.bucket_id", bucketID, 0),
		Eq("photos.city", city, ""),
		If(len(timeRange) == 2, func() Options {
			return Range("photos.time", time.Unix(timeRange[0], 0), time.Unix(timeRange[1], 0))
		}),
		If(photoType != PhotoTypeAll, func() Options {
			return Eq("photos.video", photoType == PhotoTypeVideo, false)
		}),
		If(live != nil, func() Options {
			return Eq("photos.live", *live, false)
		}),
		// No test
		If(albumID != 0, func() Options {
			subQuery := sq.Select("photo_id").From("album_photo").Where(sq.Eq{"album_id": albumID})
			subQuerySQL, subQueryArgs, err := subQuery.ToSql()
			// TODO no return error
			if err != nil {
				log.Errorf("subQuery.ToSql() error: %v", err)

				return func(sb sq.SelectBuilder) sq.SelectBuilder {
					return sb
				}
			}

			return func(sb sq.SelectBuilder) sq.SelectBuilder {
				return sb.Where("photos.id IN ("+subQuerySQL+")", subQueryArgs...)
			}
		}),
	}
}

func (s *sqliteDB) OutdatedPhotos(offset, limit uint64) ([]ID, int64, error) {
	queryBuilder := sq.Select("photos.id").
		From("photos").
		Where("file_id is null").
		OrderBy("photos.id")
	countBuilder := sq.Select("COUNT(1)").
		From("photos").
		Where("file_id is null")
	if limit > 0 {
		queryBuilder = queryBuilder.Limit(limit)
	}
	if offset > 0 {
		queryBuilder = queryBuilder.Offset(offset)
	}

	querySQL, queryArgs, err := queryBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}
	countSQL, countArgs, err := countBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}

	// 执行查询
	photos := make([]ID, 0)
	err = s.db.Select(&photos, querySQL, queryArgs...)
	if err != nil {
		return nil, 0, err
	}

	// 获取总记录数
	var count int64
	err = s.db.Get(&count, countSQL, countArgs...)
	if err != nil {
		return nil, 0, err
	}

	return photos, count, nil
}

func (s *sqliteDB) GetPhoto(id int) (*Photo, error) {
	sql, args, err := s.photoRows(photoColumns, "buckets.location AS bucket_location", "buckets.marker_id AS bucket_marker").
		Where(sq.Eq{"photos.id": id}).
		ToSql()
	if err != nil {
		return nil, err
	}
	photo := new(Photo)
	err = s.db.Get(photo, sql, args...)
	if err != nil {
		return nil, err
	}

	return photo, nil
}

var ErrInvalidGroup = errors.New("invalid group")

func photoGroupKey(group string) (string, error) {
	switch group {
	case "city":
		return "photos.city", nil
	case "date":
		return "date(photos.time)", nil
	default:
		return "", ErrInvalidGroup
	}
}

func (s *sqliteDB) GetPhotoGroup(group string) ([]TypeItem, error) {
	key, err := photoGroupKey(group)
	if err != nil {
		return nil, err
	}

	// Select the count and a surviving cover from the same read snapshot.
	groups := s.photoRows(key+" AS key", "COUNT(*) AS count", "MIN(photos.id) AS cover_id").
		GroupBy("key")
	query, args, err := sq.Select("groups.key", "groups.count", photoColumns).
		FromSelect(groups, "groups").
		Join("photos ON photos.id = groups.cover_id").
		Join("files ON files.id = photos.file_id").
		Join("buckets ON buckets.id = files.bucket_id").
		OrderBy("groups.key DESC").ToSql()
	if err != nil {
		return nil, err
	}

	var rows []struct {
		Key   string
		Count int
		Photo
	}
	if err := s.db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	items := make([]TypeItem, len(rows))
	for i := range rows {
		items[i] = TypeItem{Key: rows[i].Key, Count: rows[i].Count, Cover: &rows[i].Photo}
	}
	return items, nil
}

func (s *sqliteDB) DeletePhoto(id int) error {
	var rollbackErr error
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}

	sql, args, err := sq.Delete("photos").Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return err
	}
	_, err = tx.Exec(sql, args...)
	if err != nil {
		rollbackErr = tx.Rollback()
		if rollbackErr != nil {
			log.Errorf("rollbackErr: %v", rollbackErr)
		}

		return err
	}

	return tx.Commit()
}

func (s *sqliteDB) GetPhotoByFileID(id int) (*Photo, error) {
	sql, args, err := s.photoRows(photoColumns).
		Where(sq.Eq{"photos.file_id": id}).
		ToSql()
	if err != nil {
		return nil, err
	}
	photo := new(Photo)
	err = s.db.Get(photo, sql, args...)
	if err != nil {
		return nil, err
	}

	return photo, nil
}

func (s *sqliteDB) ListPhotoFile(bucketID int, offset, limit uint64) ([]*File, int64, error) {
	// A paired MOV or LRV companion should have no independent photo row. Only queue it
	// when a prior standalone row needs to be removed.
	const pairedClip = `lower(files.ext) = '.mov' AND EXISTS (
                SELECT 1 FROM files still WHERE still.bucket_id=files.bucket_id AND still.is_dir=0
                AND still.path IN (substr(files.path,1,length(files.path)-4)||'.heic',
                                   substr(files.path,1,length(files.path)-4)||'.HEIC'))`
	const pairedLRV = `lower(files.ext) = '.lrv' AND EXISTS (
                SELECT 1 FROM files main WHERE main.bucket_id=files.bucket_id AND main.is_dir=0
                AND main.path IN (
                    substr(files.path,1,length(files.path)-4)||'.mp4',
                    substr(files.path,1,length(files.path)-4)||'.MP4',
                    substr(files.path,1,length(files.path)-4)||'.mov',
                    substr(files.path,1,length(files.path)-4)||'.MOV',
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'GX'||substr(files.name,3,length(files.name)-6)||'.mp4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'GX'||substr(files.name,3,length(files.name)-6)||'.MP4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'gx'||substr(files.name,3,length(files.name)-6)||'.mp4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'gx'||substr(files.name,3,length(files.name)-6)||'.MP4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'GH'||substr(files.name,3,length(files.name)-6)||'.mp4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'GH'||substr(files.name,3,length(files.name)-6)||'.MP4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'gh'||substr(files.name,3,length(files.name)-6)||'.mp4'
                    ELSE '' END,
                    CASE WHEN lower(substr(files.name,1,2)) = 'gl' THEN
                        substr(files.path,1,length(files.path)-length(files.name))||'gh'||substr(files.name,3,length(files.name)-6)||'.MP4'
                    ELSE '' END
                ))`
	supportedExts := append(slices.Clone(PhotoImageExtensions), PhotoVideoExtensions...)
	base := sq.Select().
		From("files").
		LeftJoin("photos ON photos.file_id = files.id").
		Where(sq.Eq{"files.bucket_id": bucketID, "files.is_dir": false}).
		Where(sq.Eq{"lower(files.ext)": supportedExts}).
		Where("lower(files.name) NOT LIKE '%.live.jpg' AND lower(files.name) NOT LIKE '%.thumbnail.jpg' AND lower(files.name) NOT LIKE '%.quarter.jpg'").
		Where("(photos.id IS NOT NULL OR NOT ((" + pairedClip + ") OR (" + pairedLRV + ")))").
		Where(sq.Or{
			sq.Expr("photos.id IS NULL"),
			sq.Expr(`coalesce(length(files.checksum),0)=0 AND (photos.source_size IS NOT files.size OR photos.source_mod_time IS NOT files.mod_time)`),
			sq.Expr("files.checksum IS NOT photos.checksum"),
			sq.Eq{"photos.needs_metadata_scan": true},
			// The companion can change while the photo itself is untouched.
			sq.Expr(`lower(files.ext) = '.heic' AND photos.live IS NOT EXISTS (
                SELECT 1 FROM files clip WHERE clip.bucket_id=files.bucket_id AND clip.is_dir=0
                AND clip.path IN (substr(files.path,1,length(files.path)-5)||'.mov',
                                  substr(files.path,1,length(files.path)-5)||'.MOV'))`),
			sq.Expr(pairedClip),
			sq.Expr(pairedLRV),
		})
	queryBuilder := base.Columns("files.*").OrderBy("files.id")
	countBuilder := base.Columns("COUNT(1)")

	if limit != 0 {
		queryBuilder = queryBuilder.Limit(limit)
	}

	if offset != 0 {
		queryBuilder = queryBuilder.Offset(offset)
	}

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

func (s *sqliteDB) CreateAlbum(album *Album) error {
	sql, args, err := sq.
		Insert("albums").
		Columns(album.Columns()...).
		Values(album.Values()...).
		ToSql()
	if err != nil {
		return err
	}
	result, err := s.db.Exec(sql, args...)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	album.ID = int(id)

	return err
}

func (s *sqliteDB) visibleCover() sq.Sqlizer {
	if s.photoBuckets == nil {
		return sq.Expr("cover_id")
	}
	return sq.Expr("CASE WHEN cover_id IN (?) THEN cover_id ELSE 0 END AS cover_id", s.photoRows("photos.id"))
}

func (s *sqliteDB) ListAlbum() ([]*Album, error) {
	sql, args, err := sq.Select("id", "name", "description").
		Column(s.visibleCover()).From("albums").
		OrderBy("id").
		ToSql()
	if err != nil {
		return nil, err
	}
	albums := make([]*Album, 0)
	err = s.db.Select(&albums, sql, args...)
	if err != nil {
		return nil, err
	}

	return albums, nil
}

func (s *sqliteDB) AddToAlbum(albumID int, photoID int) error {
	sql, args, err := sq.
		Insert("album_photo").
		Columns("album_id", "photo_id").
		Values(albumID, photoID).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

func (s *sqliteDB) UpdateAlbum(album *Album) error {
	sql, args, err := sq.Update("albums").
		SetMap(album.Map()).
		Where(sq.Eq{"id": album.ID}).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

func (s *sqliteDB) DeleteAlbum(id int) error {
	sql, args, err := sq.Delete("albums").Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}
