package db

import (
	"database/sql"
	"encoding/binary"

	"math"

	"github.com/jerry-tao/fily/pkg/face"
)

type exemplar struct {
	person, group int
	vector        []byte
}
type faceMatch struct {
	person, group int
	score         float32
}
type oldSample struct {
	id            int
	person        sql.NullInt64
	box           face.Detection
	protect, used bool
}

func unitVector(values []float32) ([]byte, error) {
	if len(values) != 128 {
		return nil, ErrInvalidValue
	}
	var squared float64
	for _, v := range values {
		squared += float64(v) * float64(v)
	}
	if squared == 0 || math.IsNaN(squared) || math.IsInf(squared, 0) {
		return nil, ErrInvalidValue
	}
	divisor := float32(math.Sqrt(squared))
	data := make([]byte, 0, 512)
	for _, v := range values {
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(v/divisor))
	}
	return data, nil
}
func cosine(a, b []byte) float32 {
	var dot float32
	for i := 0; i < len(a); i += 4 {
		dot += math.Float32frombits(binary.LittleEndian.Uint32(a[i:])) * math.Float32frombits(binary.LittleEndian.Uint32(b[i:]))
	}
	return dot
}

func bestMatch(vector []byte, examples []exemplar) (faceMatch, bool) {
	scores := make(map[int]faceMatch)
	for _, e := range examples {
		score := cosine(vector, e.vector)
		prev := scores[e.person]
		if score > prev.score || (score == prev.score && e.group < prev.group) {
			scores[e.person] = faceMatch{e.person, e.group, score}
		}
	}
	var best faceMatch
	var runner float32
	for _, m := range scores {
		if m.score > best.score {
			runner, best = best.score, m
		} else if m.score > runner {
			runner = m.score
		}
	}
	// SFace cosine thresholds are deliberately conservative for unattended grouping.
	if best.score < 0.50 {
		return faceMatch{}, false
	}
	if best.score-runner < 0.06 {
		return faceMatch{}, true
	}
	return best, false
}
func overlap(a, b face.Detection) float64 {
	intersection := max(0, min(a.Right, b.Right)-max(a.Left, b.Left)) * max(0, min(a.Bottom, b.Bottom)-max(a.Top, b.Top))
	union := (a.Right-a.Left)*(a.Bottom-a.Top) + (b.Right-b.Left)*(b.Bottom-b.Top) - intersection
	if union <= 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}
func priorSamples(tx *sql.Tx, id int) ([]oldSample, error) {
	rows, err := tx.Query(`SELECT r.id,r.face_id,coalesce(r.left,0),coalesce(r.top,0),coalesce(r.right,0),coalesce(r.bottom,0),
 (coalesce(v.locked,0) OR coalesce(g.merge_reference,0) OR coalesce(p.name,'')<>'' OR coalesce(p.tag,'')<>'' OR EXISTS(SELECT 1 FROM face_exclusions e WHERE e.sample_id=r.id))
 FROM face_recognition r LEFT JOIN face_features v ON v.id=r.id LEFT JOIN faces p ON p.id=r.face_id
 LEFT JOIN face_sample_groups g ON g.sample_id=r.id WHERE r.photo_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []oldSample
	for rows.Next() {
		var o oldSample
		if err := rows.Scan(&o.id, &o.person, &o.box.Left, &o.box.Top, &o.box.Right, &o.box.Bottom, &o.protect); err != nil {
			return nil, err
		}
		result = append(result, o)
	}
	return result, rows.Err()
}

// Reuse an observation only when the old and new boxes match one-to-one.
func corresponding(box face.Detection, all []face.Detection, old []oldSample) *oldSample {
	var match *oldSample
	for i := range old {
		if overlap(box, old[i].box) >= 0.55 {
			if match != nil || old[i].used {
				return nil
			}
			match = &old[i]
		}
	}
	if match == nil {
		return nil
	}
	count := 0
	for _, b := range all {
		if overlap(b, match.box) >= 0.55 {
			count++
		}
	}
	if count != 1 {
		return nil
	}
	return match
}

func persistDetection(tx *sql.Tx, job ScanJob, d face.Detection, prior *oldSample, needsReview bool) (int, error) {
	vector, err := unitVector(d.Vector)
	if err != nil {
		return 0, err
	}
	if d.Left < 0 || d.Top < 0 || d.Right <= d.Left || d.Bottom <= d.Top || d.Score < 0 || d.Score > 1 {
		return 0, ErrInvalidValue
	}
	eligible := d.Score >= 0.90 && min(d.Right-d.Left, d.Bottom-d.Top) >= 48
	var person sql.NullInt64
	var id int

	if prior != nil {
		prior.used = true
		id = prior.id
		person = prior.person
	}
	if id == 0 {
		res, err := tx.Exec("INSERT INTO face_recognition(face_id,photo_id,left,top,right,bottom) VALUES(?,?,?,?,?,?)", person, job.ID, d.Left, d.Top, d.Right, d.Bottom)
		if err != nil {
			return 0, err
		}
		n, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		id = int(n)
	} else {
		if _, err = tx.Exec("UPDATE face_recognition SET face_id=?,left=?,top=?,right=?,bottom=? WHERE id=?", person, d.Left, d.Top, d.Right, d.Bottom, id); err != nil {
			return 0, err
		}
	}
	_, err = tx.Exec(`INSERT INTO face_features(id,model,vector,score,avatar,eligible,needs_group,review,turn) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET model=excluded.model,vector=excluded.vector,score=excluded.score,avatar=excluded.avatar,
 eligible=excluded.eligible,needs_group=excluded.needs_group,review=excluded.review,turn=excluded.turn`, id, face.Version, vector, d.Score, d.Thumbnail, eligible, eligible && !person.Valid && !needsReview, needsReview, d.Turn)
	return id, err
}

// Finish commits every observation and the job receipt together. A failed, stale or duplicate reply
// cannot leave half a photograph grouped or overwrite a successful scan.
func (s *PeopleStore) Finish(ids []int, job ScanJob, result face.Result) error {
	if result.ID != job.ID || result.Version != face.Version {
		return ErrInvalidValue
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	contentHash := job.ContentHash
	if len(contentHash) == 0 {
		contentHash = job.Checksum
	}
	receipt, err := tx.Exec(`INSERT INTO face_scans(photo_id,checksum,content_hash,model,error)
 SELECT id,checksum,?,?,? FROM photos WHERE id=? AND checksum IS ? AND (length(checksum)>0 OR (source_size=? AND source_mod_time=?)) AND id IN (`+visiblePhotos+`)
 ON CONFLICT(photo_id) DO UPDATE SET checksum=excluded.checksum,content_hash=excluded.content_hash,model=excluded.model,error=excluded.error,updated=unixepoch(),attempts=CASE WHEN face_scans.model=excluded.model THEN face_scans.attempts+1 ELSE 1 END
 WHERE face_scans.model<>excluded.model OR face_scans.checksum IS NOT excluded.checksum OR face_scans.error<>''`, contentHash, face.Version, result.Error, job.ID, job.Checksum, job.SourceSize, job.SourceModTime, sourceIDs(ids))
	if err != nil {
		return err
	}
	changed, err := receipt.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return nil
	}
	if result.Error != "" {
		return tx.Commit()
	}
	old, err := priorSamples(tx, job.ID)
	if err != nil {
		return err
	}
	for _, d := range result.Faces {
		prior := corresponding(d, result.Faces, old)
		review := false
		if prior == nil {
			for _, o := range old {
				if o.protect && overlap(d, o.box) > 0.2 {
					review = true
					break
				}
			}
		}
		_, err = persistDetection(tx, job, d, prior, review)
		if err != nil {
			return err
		}
	}
	for _, o := range old {
		if !o.used {
			if o.protect {
				_, err = tx.Exec(`INSERT INTO face_features(id,model,score,review) VALUES(?,'legacy',0,1) ON CONFLICT(id) DO UPDATE SET review=1,needs_group=0`, o.id)
			} else {
				_, err = tx.Exec("DELETE FROM face_recognition WHERE id=?", o.id)
			}
			if err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("INSERT OR IGNORE INTO face_detected(photo_id) VALUES(?)", job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PeopleStore) Rescan(ids []int, photoID int) error {
	res, err := s.db.Exec("DELETE FROM face_scans WHERE photo_id=? AND photo_id IN ("+visiblePhotos+")", photoID, sourceIDs(ids))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
