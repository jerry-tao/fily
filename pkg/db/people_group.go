package db

import (
	"database/sql"

	"github.com/jerry-tao/fily/pkg/face"
)

type pendingFace struct {
	id     int
	vector []byte
}

const groupBatch = 128

// With DBSCAN min_samples=2 (including self), every pair of neighbours is a
// core pair. Its clusters are the connected components of the radius graph.
// Isolated samples get their own provisional ID so future photos can join them.
// Only a bounded batch of new faces is compared; established IDs are never renumbered.
func components(faces []pendingFace) [][]int {
	seen := make([]bool, len(faces))
	var groups [][]int
	for i := range faces {
		if seen[i] {
			continue
		}
		group := []int{i}
		seen[i] = true
		for head := 0; head < len(group); head++ {
			for j := range faces {
				if !seen[j] && cosine(faces[group[head]].vector, faces[j].vector) >= 0.58 {
					seen[j] = true
					group = append(group, j)
				}
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func pendingFaces(tx *sql.Tx, ids []int) ([]pendingFace, error) {
	rows, err := tx.Query(`SELECT v.id,v.vector FROM face_features v JOIN face_recognition r ON r.id=v.id
 WHERE v.needs_group=1 AND v.model=? AND r.face_id IS NULL AND r.photo_id IN (`+visiblePhotos+`) ORDER BY v.id LIMIT ?`, face.Version, sourceIDs(ids), groupBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []pendingFace
	for rows.Next() {
		var f pendingFace
		if err := rows.Scan(&f.id, &f.vector); err != nil {
			return nil, err
		}
		if len(f.vector) != 512 {
			return nil, ErrInvalidValue
		}
		samples = append(samples, f)
	}
	return samples, rows.Err()
}

// GroupPending can resume even if Fily stopped immediately after committing detections.
func (s *PeopleStore) GroupPending(ids []int) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	pending, err := pendingFaces(tx, ids)
	if err != nil || len(pending) == 0 {
		return 0, err
	}
	known, err := loadExemplars(tx, ids)
	if err != nil {
		return 0, err
	}
	assign := func(sample, person, group int) error {
		if _, err := tx.Exec("UPDATE face_recognition SET face_id=? WHERE id=?", person, sample); err != nil {
			return err
		}
		if group != person {
			if _, err := tx.Exec("INSERT INTO face_sample_groups(sample_id,group_id) VALUES(?,?)", sample, group); err != nil {
				return err
			}
		}
		_, err := tx.Exec("UPDATE face_features SET needs_group=0,review=0 WHERE id=?", sample)
		return err
	}
	var newcomers []pendingFace
	for _, f := range pending {
		match, ambiguous := bestMatch(f.vector, known)
		switch {
		case ambiguous:
			_, err = tx.Exec("UPDATE face_features SET needs_group=0,review=1 WHERE id=?", f.id)
		case match.person > 0:
			err = assign(f.id, match.person, match.group)
		default:
			newcomers = append(newcomers, f)
		}
		if err != nil {
			return 0, err
		}
	}
	for _, group := range components(newcomers) {
		row, err := tx.Exec("INSERT INTO faces(name) VALUES('')")
		if err != nil {
			return 0, err
		}
		id, err := row.LastInsertId()
		if err != nil {
			return 0, err
		}
		for _, index := range group {
			if err := assign(newcomers[index].id, int(id), int(id)); err != nil {
				return 0, err
			}
		}
	}
	return len(pending), tx.Commit()
}
