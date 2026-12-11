package db

import (
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/jmoiron/sqlx"
)

type ImageCandidate struct {
	File
	Signature []byte `db:"signature"`
}

type SimilarImage struct {
	ID       int    `json:"id"`
	BucketID int    `json:"bucketId"`
	Bucket   string `json:"bucket"`
	Path     string `json:"path"`
}

func (s *DuplicateStore) ImageCandidates(extensions []string) ([]ImageCandidate, error) {
	query, args, err := sqlx.In(`SELECT f.*,i.signature FROM files f
		LEFT JOIN image_fingerprints i ON i.file_id=f.id
		WHERE f.is_dir=0 AND (f.mod & ?)=0 AND lower(f.ext) IN (?) ORDER BY f.id`, int64(fs.ModeType), extensions)
	if err != nil {
		return nil, err
	}
	var files []ImageCandidate
	err = s.db.Select(&files, query, args...)
	return files, err
}

func (s *DuplicateStore) SaveImageFingerprint(f *File, signature []byte) (bool, error) {
	result, err := s.db.Exec("INSERT OR REPLACE INTO image_fingerprints SELECT id,? FROM files WHERE "+fileVersion,
		append([]any{signature}, versionArgs(f)...)...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *DuplicateStore) PublishSimilarImages(groups [][]SimilarImage, checked, skipped int) error {
	message := fmt.Sprintf("已比较 %d 张图片，未发现相似图片。", checked)
	if len(groups) > 0 {
		message = fmt.Sprintf("已比较 %d 张图片，发现 %d 组画面相似的图片。", checked, len(groups))
	}
	if skipped > 0 {
		message += fmt.Sprintf(" %d 张图片无法读取或已变化，将在下次检测时重试。", skipped)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRow("INSERT INTO notifications(title,content) VALUES (?,?) RETURNING id", "相似图片检测完成", message).Scan(&id); err != nil {
		return err
	}
	if len(groups) > 0 {
		raw, err := json.Marshal(groups)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO similar_image_reports(notification_id,groups_json) VALUES (?,?)", id, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DuplicateStore) SimilarImages(id int64) ([][]SimilarImage, error) {
	var raw string
	if err := s.db.QueryRow("SELECT groups_json FROM similar_image_reports WHERE notification_id=?", id).Scan(&raw); err != nil {
		return nil, err
	}
	var groups [][]SimilarImage
	err := json.Unmarshal([]byte(raw), &groups)
	return groups, err
}
