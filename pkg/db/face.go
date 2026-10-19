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
	sql, args, err := sq.Select("*").
		From("faces").
		Where("id IN (SELECT face_id FROM face_recognition GROUP BY face_id HAVING COUNT(*) > ?) AND (tag is NULL OR tag = '')", n).
		ToSql()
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

// TODO photo id is not expected, should be recognition id
func (s *sqliteDB) DeleteRecognize(photoID int) error {
	sql, args, err := sq.Delete("face_recognition").Where(sq.Eq{"photo_id": photoID}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

func (s *sqliteDB) ReRecognize(id int) error {
	err := s.DeleteRecognize(id)
	if err != nil {
		return err
	}
	sql, args, err := sq.Delete("face_detected").Where(sq.Eq{"photo_id": id}).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(sql, args...)

	return err
}

func (s *sqliteDB) ListRecognize(id int) ([]*Recognition, error) {
	sql, args, err := sq.Select("*").
		From("face_recognition").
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
	sqlBuilder := sq.Select("id").
		From("photos").
		Where("id NOT IN (SELECT photo_id FROM face_detected)").
		Where(sq.Eq{"video": false}).
		OrderBy("id")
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
	countSQL, countArgs, err := sq.Select("COUNT(1)").
		From("photos").
		Where("id NOT IN (SELECT photo_id FROM face_detected)").
		Where(sq.Eq{"video": false}).
		ToSql()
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
