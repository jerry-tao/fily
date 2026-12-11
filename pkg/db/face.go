package db

import (
	sq "github.com/Masterminds/squirrel"
)

func (s *sqliteDB) CreateFace(face *Face) error {
	sql, args, err := sq.
		Insert("faces").
		Columns(face.Columns()...).
		Values(face.Values()...).
		ToSql()
	if err != nil {
		return err
	}
	result, err := s.db.Exec(sql, args...)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	face.ID = int(id)

	return err
}

// Recognition is a face<->photo relation
func (s *sqliteDB) CreateRecognition(recognition *Recognition) error {
	sql, args, err := sq.
		Insert("face_recognition").
		Columns(recognition.Columns()...).
		Values(recognition.Values()...).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

// CreateFaceDetect Mark the photo as face detected
func (s *sqliteDB) CreateFaceDetect(id int) error {
	sql, args, err := sq.
		Insert("face_detected").
		Columns("photo_id").
		Values(id).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

// DeleteFace delete face and all recognition
func (s *sqliteDB) DeleteFace(id int) error {
	sql, args, err := sq.Delete("face_recognition").Where(sq.Eq{"face_id": id}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)
	if err != nil {
		return err
	}

	sql, args, err = sq.
		Delete("faces").
		Where(sq.Eq{"id": id}).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

// ListFaces list all faces with more than n recognitions
func (s *sqliteDB) ListFaces(n int) ([]*Face, error) {
	recognized := sq.Select("face_id").From("face_recognition").Join("photos AS p ON p.id=face_recognition.photo_id").
		Where(sq.Expr("photo_id IN (?)", s.photoRows("photos.id"))).
		GroupBy("face_id").Having("COUNT(DISTINCT "+distinctPhoto+") >= ?", n)
	sql, args, err := sq.Select("id", "name", "tag").Column(s.visibleCover()).From("faces").
		Where(sq.Expr("id IN (?)", recognized)).Where("(tag IS NULL OR tag = '')").ToSql()
	if err != nil {
		return nil, err
	}
	faces := make([]*Face, 0)
	err = s.db.Select(&faces, sql, args...)

	return faces, err
}

// UpdateFace update face info
func (s *sqliteDB) UpdateFace(face *Face) error {
	sql, args, err := sq.Update("faces").
		SetMap(face.Map()).
		Where(sq.Eq{"id": face.ID}).
		ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

// DeleteRecognize removes one detection, including its cached features.
func (s *sqliteDB) DeleteRecognize(id int) error {
	_, err := s.db.Exec("DELETE FROM face_recognition WHERE id=?", id)
	return err
}

// Keep existing memberships while the replacement scan is pending.
func (s *sqliteDB) ReRecognize(photoID int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM face_scans WHERE photo_id=?", photoID); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM face_detected WHERE photo_id=?", photoID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteDB) ListRecognize(id int) ([]*Recognition, error) {
	sql, args, err := sq.Select("*").
		From("face_recognition").
		Where(sq.Expr("photo_id IN (?)", s.photoRows("photos.id"))).
		Where(sq.Eq{"face_id": id}).
		ToSql()
	if err != nil {
		return nil, err
	}
	recognitions := make([]*Recognition, 0)
	err = s.db.Select(&recognitions, sql, args...)

	return recognitions, err
}

// CNN face detect 5k*8k爆显存了
// TODO not support video yet, but could be
func (s *sqliteDB) ListUndetectedPhotos(offset, limit uint64) ([]*Photo, int64, error) {
	base := s.photoRows().Where("photos.id NOT IN (SELECT photo_id FROM face_detected)").
		Where(sq.Eq{"photos.video": false})
	sqlBuilder := base.Columns("photos.id").OrderBy("photos.id")
	if limit != 0 {
		sqlBuilder = sqlBuilder.Limit(limit)
	}

	if offset != 0 {
		sqlBuilder = sqlBuilder.Offset(offset)
	}

	sql, args, err := sqlBuilder.ToSql()
	if err != nil {
		return nil, 0, err
	}
	photos := make([]*Photo, 0)
	err = s.db.Select(&photos, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	countSQL, countArgs, err := base.Columns("COUNT(*)").ToSql()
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
