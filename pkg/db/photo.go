package db

import (
	"errors"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jerry-tao/fily/pkg/log"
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
			sb.Offset(offset)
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
	sql, args, err := sq.
		Insert("photos").
		Columns(photo.Columns()...).
		Values(photo.Values()...).
		ToSql()
	if err != nil {
		return err
	}
	result, err := s.db.Exec(sql, args...)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	photo.ID = int(id)

	return err
}

func (s *sqliteDB) ListPhotos(
	bucketID int,
	albumID int,
	city string,
	timeRange []int64,
	photoType PhotoType,
	live *bool,
	offset, limit uint64,
) ([]*Photo, int64, error) {
	// 构建查询
	queryBuilder := sq.Select("photos.*, files.name as file_name, files.path as file_path").
		From("photos").
		InnerJoin("files ON photos.file_id = files.id")
	countBuilder := sq.Select("COUNT(1)").From("photos").InnerJoin("files ON photos.file_id = files.id")
	opts := buildPhotoOptions(bucketID, albumID, city, timeRange, photoType, live, offset, limit)

	for _, opt := range opts {
		queryBuilder = opt(queryBuilder)
		countBuilder = opt(countBuilder)
	}
	// TODO make it param
	queryBuilder.OrderBy("photos.time DESC")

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

func buildPhotoOptions(bucketID int, albumID int, city string, timeRange []int64, photoType PhotoType, live *bool, offset, limit uint64) []Options {
	return []Options{
		Limit(limit),
		Offset(offset),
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

// Can't be nil
// If the file already be deleted, the photo will be deleted when check the buckets,
// so we just return norows here..
func (s *sqliteDB) GetPhoto(id int) (*Photo, error) {
	sql, args, err := sq.Select("photos.*",
		"files.name as file_name",
		"files.path as file_path",
		//"buckets.id as bucket_id",
		"buckets.location as bucket_location").
		From("photos").
		InnerJoin("files ON photos.file_id = files.id").
		InnerJoin("buckets ON files.bucket_id = buckets.id").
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

func (s *sqliteDB) GetPhotoGroup(group string) ([]TypeItem, error) {
	var exp string

	switch group {
	case "city":
		exp = "city as key"
	case "date":
		exp = "date(time) as key"
	default:
		return nil, ErrInvalidGroup
	}

	sql, args, err := sq.Select(exp, "COUNT(1) AS count").
		From("photos").
		GroupBy("key").
		OrderBy("key DESC").
		ToSql()
	if err != nil {
		return nil, err
	}

	items := make([]TypeItem, 0)
	err = s.db.Select(&items, sql, args...)
	if err != nil {
		return nil, err
	}
	// TODO support set cover
	for i := range items {
		var photo Photo
		queryBuilder := sq.Select("photos.*, files.name as file_name, files.path as file_path").
			From("photos").
			LeftJoin("files ON photos.file_id = files.id")

		switch group {
		case "city":
			queryBuilder = queryBuilder.Where(sq.Eq{"city": items[i].Key})
		case "date":
			queryBuilder = queryBuilder.Where(sq.Eq{"date(time)": items[i].Key})
		}
		sql, args, err := queryBuilder.ToSql()
		if err != nil {
			return nil, err
		}
		err = s.db.Get(&photo, sql, args...)
		if err != nil {
			return nil, err
		}

		items[i].Cover = &photo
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
	sql, args, err := sq.Select("photos.*, files.name as file_name, files.path as file_path").
		From("photos").
		LeftJoin("files ON photos.file_id = files.id").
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
	queryBuilder := sq.Select("files.*").
		From("files").
		LeftJoin("photos ON photos.file_id = files.id").
		Where(sq.Eq{"files.bucket_id": bucketID}).
		Where(sq.Eq{"files.is_dir": false}).
		Where("photos.id IS NULL OR files.checksum != photos.checksum")
	countBuilder := sq.Select("COUNT(1)").
		From("files").
		LeftJoin("photos ON photos.file_id = files.id").
		Where(sq.Eq{"files.bucket_id": bucketID}).
		Where(sq.Eq{"files.is_dir": false}).
		Where("photos.id IS NULL OR files.checksum != photos.checksum")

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

func (s *sqliteDB) ListAlbum() ([]*Album, error) {
	sql, args, err := sq.Select("*").
		From("albums").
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
