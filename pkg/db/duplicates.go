package db

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
)

// File IDs are assigned on first indexing and preserved by moves and overwrites.
type DuplicateFile struct {
	ID       int    `json:"id"`
	BucketID int    `json:"bucketId"`
	Bucket   string `json:"bucket"`
	Path     string `json:"path"`
	Marker   string `json:"marker"`
	Result   string `json:"result,omitempty"`
}

type DuplicateGroup struct {
	Checksum []byte          `json:"checksum"`
	Size     int64           `json:"size"`
	Files    []DuplicateFile `json:"files"`
}

type DuplicateReport struct {
	State  string           `json:"state"`
	Groups []DuplicateGroup `json:"groups"`
}

type DuplicateStore struct{ db sqlxDB }

func (s *sqliteDB) Duplicates() *DuplicateStore { return &DuplicateStore{s.db} }

type DuplicateCandidate struct {
	File
	Sample []byte `db:"sample"`
}

// All members of a candidate size are needed, including members already fully hashed.
func (s *DuplicateStore) Candidates() ([]DuplicateCandidate, error) {
	var files []DuplicateCandidate
	err := s.db.Select(&files, `WITH sizes AS (
 SELECT size FROM files WHERE is_dir=0 AND (mod & ?)=0 GROUP BY size
 HAVING count(*)>1 AND min(coalesce(length(checksum),0)=8)=0
 )
 SELECT f.*,s.sample FROM sizes JOIN files f USING(size) LEFT JOIN file_samples s ON s.file_id=f.id
 WHERE f.is_dir=0 AND (f.mod & ?)=0 ORDER BY f.size,f.id`, int64(fs.ModeType), int64(fs.ModeType))
	return files, err
}

func (s *DuplicateStore) SaveSample(file *File, sample []byte) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO file_samples(file_id,sample) SELECT id,? FROM files WHERE "+fileVersion, append([]any{sample}, versionArgs(file)...)...)
	return err
}

func (s *DuplicateStore) PublishReport(skipped int) error {
	rows, err := s.db.Query(`WITH eligible AS (
		SELECT id,bucket_id,path,checksum,size FROM files
		WHERE is_dir=0 AND length(checksum)=8 AND (mod & ?) = 0
	), repeated AS (
		SELECT checksum,size FROM eligible GROUP BY checksum,size HAVING count(*)>1
	)
	SELECT f.checksum,f.size,f.id,b.id,b.name,b.marker_id,f.path FROM repeated r
	JOIN eligible f USING(checksum,size) JOIN buckets b ON b.id=f.bucket_id
	ORDER BY f.checksum,f.size,f.id`, int64(fs.ModeType))
	if err != nil {
		return err
	}
	defer rows.Close()
	var groups []DuplicateGroup
	copies := 0
	for rows.Next() {
		var file DuplicateFile
		var checksum []byte
		var size int64
		if err := rows.Scan(&checksum, &size, &file.ID, &file.BucketID, &file.Bucket, &file.Marker, &file.Path); err != nil {
			return err
		}
		if len(groups) == 0 || !bytes.Equal(groups[len(groups)-1].Checksum, checksum) || groups[len(groups)-1].Size != size {
			groups = append(groups, DuplicateGroup{Checksum: checksum, Size: size})
		} else {
			copies++
		}
		g := &groups[len(groups)-1]
		g.Files = append(g.Files, file)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	message := "已检查文件索引，没有发现重复文件。"
	if copies > 0 {
		message = fmt.Sprintf("发现 %d 组重复文件，共 %d 个后加入的副本。每组保留最早入库的一份。", len(groups), copies)
	}
	if skipped > 0 {
		message += fmt.Sprintf(" 有 %d 个候选文件无法核实，将在下次检测时重试。", skipped)
	}
	var id int64
	if err := tx.QueryRow("INSERT INTO notifications(title,content) VALUES (?,?) RETURNING id", "重复文件检测完成", message).Scan(&id); err != nil {
		return err
	}
	if copies > 0 {
		raw, err := json.Marshal(groups)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO duplicate_reports VALUES (?,?,?)", id, "pending", string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DuplicateStore) Report(id int64) (DuplicateReport, error) {
	var r DuplicateReport
	var raw string
	err := s.db.QueryRow("SELECT state,groups_json FROM duplicate_reports WHERE notification_id=?", id).Scan(&r.State, &raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &r.Groups)
	}
	return r, err
}

func (s *DuplicateStore) Save(id int64, r DuplicateReport) error {
	raw, err := json.Marshal(r.Groups)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("UPDATE duplicate_reports SET state=?,groups_json=? WHERE notification_id=?", r.State, string(raw), id)
	return err
}

// RemoveCopy checks both report members in the same writer transaction as the
// index deletion. The caller can restore the staged file if the commit fails.
func (s *DuplicateStore) RemoveCopy(keep, copy DuplicateFile, keepRoot, copyRoot string, g DuplicateGroup, stage func() error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const member = `SELECT f.id FROM files f JOIN buckets b ON b.id=f.bucket_id
		WHERE f.id=? AND f.path=? AND b.id=? AND b.location=? AND b.marker_id=?
		AND f.is_dir=0 AND f.size=? AND f.checksum=?`
	result, err := tx.Exec("DELETE FROM files WHERE id IN ("+member+") AND EXISTS ("+member+") AND ? < ?",
		copy.ID, copy.Path, copy.BucketID, copyRoot, copy.Marker, g.Size, g.Checksum,
		keep.ID, keep.Path, keep.BucketID, keepRoot, keep.Marker, g.Size, g.Checksum, keep.ID, copy.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	if err := stage(); err != nil {
		return err
	}
	return tx.Commit()
}
