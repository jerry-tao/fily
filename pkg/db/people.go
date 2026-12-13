package db

import (
	"database/sql"
	"encoding/json"

	"fmt"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/face"
)

type PeopleStore struct{ db sqlxDB }

func (s *sqliteDB) People() *PeopleStore { return &PeopleStore{s.db} }

type ScanJob struct {
	ID              int
	BucketID        int
	BucketName      string
	MarkerID        string
	Checksum        []byte
	Directory, Path string
	ContentHash     []byte
	SourceSize      *int64
	SourceModTime   *time.Time
}
type ScanStats struct {
	Pending   int    `json:"pending"`
	Done      int    `json:"done"`
	Failed    int    `json:"failed"`
	LastError string `json:"lastError"`
}
type Person struct {
	Samples      []int  `json:"samples"`
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Ignored      bool   `json:"ignored"`
	Count        int    `json:"count"`
	Cover        int    `json:"cover"`
	CoverPhotoID int    `json:"coverPhotoId"`
	Review       int    `json:"review"`
}
type Member struct {
	ID      int  `json:"id"`
	PhotoID int  `json:"photoId"`
	Review  bool `json:"review"`
	Avatar  bool `json:"avatar"`
}
type PersonAction struct {
	Action string `json:"action"`
	ID     int    `json:"id"`
	Target int    `json:"target"`
	Name   string `json:"name"`
}

// An unhashed photo belongs to the current index version only if its recorded
// metadata matches. Two missing checksums alone do not establish freshness.
const currentPhoto = `((length(p.checksum)>0 AND p.checksum=f.checksum) OR
 (coalesce(length(p.checksum),0)=0 AND coalesce(length(f.checksum),0)=0 AND p.source_size=f.size AND p.source_mod_time=f.mod_time))`

const visiblePhotos = `SELECT p.id FROM photos p JOIN files f ON f.id=p.file_id
 WHERE f.bucket_id IN (SELECT value FROM json_each(?)) AND p.video=0 AND ` + currentPhoto

func sourceIDs(ids []int) string { data, _ := json.Marshal(ids); return string(data) }

const scanFrom = ` FROM photos p JOIN files f ON f.id=p.file_id JOIN buckets b ON b.id=f.bucket_id
 LEFT JOIN face_scans s ON s.photo_id=p.id AND s.checksum IS p.checksum AND s.model=?
 WHERE f.bucket_id IN (SELECT value FROM json_each(?)) AND p.video=0 AND ` + currentPhoto

func (s *PeopleStore) Next(ids []int) (ScanJob, error) {
	var job ScanJob
	err := s.db.QueryRow(`SELECT p.id,p.checksum,b.id,b.name,b.marker_id,b.location,f.path,p.source_size,p.source_mod_time`+scanFrom+` AND (s.photo_id IS NULL OR (s.error<>'' AND s.attempts<3 AND s.updated+30*s.attempts<=unixepoch())) ORDER BY p.id LIMIT 1`, face.Version, sourceIDs(ids)).Scan(&job.ID, &job.Checksum, &job.BucketID, &job.BucketName, &job.MarkerID, &job.Directory, &job.Path, &job.SourceSize, &job.SourceModTime)
	return job, err
}
func (s *PeopleStore) Stats(ids []int) (ScanStats, error) {
	var stats ScanStats
	err := s.db.QueryRow(`SELECT count(*) FILTER(WHERE s.photo_id IS NULL), count(*) FILTER(WHERE s.error=''),count(*) FILTER(WHERE s.error<>'')`+scanFrom, face.Version, sourceIDs(ids)).Scan(&stats.Pending, &stats.Done, &stats.Failed)
	if err == nil && stats.Failed > 0 {
		err = s.db.QueryRow(`SELECT coalesce((SELECT s.error`+scanFrom+` AND s.error<>'' ORDER BY s.updated DESC,p.id DESC LIMIT 1),'')`, face.Version, sourceIDs(ids)).Scan(&stats.LastError)
	}
	return stats, err
}
func (s *PeopleStore) Retry(ids []int) error {
	_, err := s.db.Exec("DELETE FROM face_scans WHERE error<>'' AND photo_id IN ("+visiblePhotos+")", sourceIDs(ids))
	return err
}

const visiblePeopleRows = ` FROM face_recognition r JOIN photos p ON p.id=r.photo_id JOIN faces person ON person.id=r.face_id
 LEFT JOIN face_features v ON v.id=r.id WHERE p.id IN (` + visiblePhotos + `)`
const distinctPhoto = `CASE WHEN length(p.checksum)>0 THEN hex(p.checksum) ELSE coalesce((SELECT hex(content_hash) FROM face_scans WHERE photo_id=p.id AND length(content_hash)>0),'id:'||p.id) END`

func (s *PeopleStore) List(ids []int, threshold int) ([]Person, error) {
	people := []Person{}
	rows, err := s.db.Query(`WITH observations AS (
 SELECT person.id AS person_id,coalesce(person.name,'') AS name,coalesce(person.tag,'')='ignored' AS ignored,
 `+distinctPhoto+` AS photo_key,p.id AS photo_id,r.id AS sample,coalesce(length(v.avatar),0)>0 AS has_avatar,
 coalesce(v.score,0) AS quality,coalesce(v.review,0) AS review `+visiblePeopleRows+`),
 photos_ranked AS (SELECT *,row_number() OVER(PARTITION BY person_id,photo_key ORDER BY has_avatar DESC,quality DESC,sample) AS copy_rank,
 sum(review) OVER(PARTITION BY person_id) AS reviews FROM observations),
 samples AS (SELECT *,row_number() OVER(PARTITION BY person_id ORDER BY has_avatar DESC,quality DESC,sample) AS rank
 FROM photos_ranked WHERE copy_rank=1)
 SELECT person_id,name,ignored,count(*),coalesce(max(sample) FILTER(WHERE rank=1 AND has_avatar),0),max(photo_id) FILTER(WHERE rank=1),max(reviews),
 json_group_array(sample ORDER BY rank) FILTER(WHERE rank<=3 AND has_avatar)
 FROM samples GROUP BY person_id HAVING count(*)>=? OR name<>'' OR ignored ORDER BY count(*) DESC,person_id`, sourceIDs(ids), threshold)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Person
		var sampleIDs string
		if err := rows.Scan(&p.ID, &p.Name, &p.Ignored, &p.Count, &p.Cover, &p.CoverPhotoID, &p.Review, &sampleIDs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(sampleIDs), &p.Samples); err != nil {
			return nil, err
		}
		people = append(people, p)
	}
	return people, rows.Err()
}
func (s *PeopleStore) PendingPeople(ids []int, threshold int) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT count(*) FROM (SELECT person.id`+visiblePeopleRows+` AND coalesce(person.name,'')='' AND coalesce(person.tag,'')<>'ignored'
 GROUP BY person.id HAVING count(DISTINCT `+distinctPhoto+`)>=?)`, sourceIDs(ids), threshold).Scan(&count)
	return count, err
}

// Photos returns one visible file per distinct photo, even for duplicate copies
// or multiple observations assigned to the same person in a single image.
func (s *PeopleStore) Photos(ids []int, person int, offset, limit uint64) ([]*Photo, int64, error) {
	reader := sqliteDB{db: s.db}
	base := reader.photoRows().Where(`photos.id IN (
		SELECT min(p.id) FROM photos p JOIN face_recognition r ON r.photo_id=p.id
		WHERE r.face_id=? AND p.id IN (`+visiblePhotos+`) GROUP BY `+distinctPhoto+`)`, person, sourceIDs(ids))
	return reader.photoPage(base, offset, limit)
}

type PhotoFace struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Left   int    `json:"left"`
	Top    int    `json:"top"`
	Right  int    `json:"right"`
	Bottom int    `json:"bottom"`
}

func (s *PeopleStore) PhotoFaces(ids []int, photoID int) ([]PhotoFace, error) {
	faces := []PhotoFace{}
	err := s.db.Select(&faces, `SELECT r.id, coalesce(person.name,'') AS name, r.left, r.top, r.right, r.bottom
		FROM face_recognition r LEFT JOIN faces person ON person.id = r.face_id
		WHERE r.photo_id = ? AND r.photo_id IN (`+visiblePhotos+`)
		  AND r.left >= 0 AND r.top >= 0 AND r.right > r.left AND r.bottom > r.top
		ORDER BY r.id`, photoID, sourceIDs(ids))
	return faces, err
}

func (s *PeopleStore) Members(ids []int, person, offset int) ([]Member, error) {
	result := []Member{}
	query := `SELECT r.id,r.photo_id,coalesce(v.review,0),coalesce(length(v.avatar),0)>0
 FROM face_recognition r LEFT JOIN face_features v ON v.id=r.id WHERE r.photo_id IN (` + visiblePhotos + `)`
	var args = []any{sourceIDs(ids)}
	if person == 0 {
		query += " AND r.face_id IS NULL AND coalesce(v.needs_group,0)=0"
	} else {
		query += " AND r.face_id=?"
		args = append(args, person)
	}
	rows, err := s.db.Query(query+" ORDER BY r.photo_id,r.id LIMIT 48 OFFSET ?", append(args, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.PhotoID, &m.Review, &m.Avatar); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}
func (s *PeopleStore) Avatar(ids []int, id int) ([]byte, error) {
	var b []byte
	err := s.db.QueryRow(`SELECT v.avatar FROM face_features v JOIN face_recognition r ON v.id=r.id WHERE v.id=? AND r.photo_id IN (`+visiblePhotos+`)`, id, sourceIDs(ids)).Scan(&b)
	return b, err
}
func visiblePerson(tx *sql.Tx, ids []int, id int) error {
	var found int
	return tx.QueryRow(`SELECT 1 FROM face_recognition r WHERE r.face_id=? AND r.photo_id IN (`+visiblePhotos+`) LIMIT 1`, id, sourceIDs(ids)).Scan(&found)
}

func (s *PeopleStore) Edit(ids []int, a PersonAction) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if a.Action == "assign" {
		var exists int
		if err = tx.QueryRow(`SELECT 1 FROM face_recognition WHERE id=? AND face_id IS NULL AND photo_id IN (`+visiblePhotos+`)`, a.ID, sourceIDs(ids)).Scan(&exists); err != nil {
			return err
		}
		target := int64(a.Target)
		if target == 0 {
			name := strings.TrimSpace(a.Name)
			if name == "" {
				return ErrInvalidValue
			}
			result, err := tx.Exec("INSERT INTO faces(name) VALUES(?)", name)
			if err != nil {
				return err
			}
			target, err = result.LastInsertId()
			if err != nil {
				return err
			}
		} else if err = visiblePerson(tx, ids, int(target)); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE face_recognition SET face_id=? WHERE id=?", target, a.ID); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM face_sample_groups WHERE sample_id=?", a.ID); err != nil {
			return err
		}
		if _, err = tx.Exec(`INSERT INTO face_features(id,model,score,locked) VALUES(?,'legacy',0,1)
   ON CONFLICT(id) DO UPDATE SET review=0,locked=1,needs_group=0`, a.ID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if a.Action == "remove" || a.Action == "confirm" {
		var person int
		err = tx.QueryRow(`SELECT face_id FROM face_recognition WHERE id=? AND face_id IS NOT NULL AND photo_id IN (`+visiblePhotos+`)`, a.ID, sourceIDs(ids)).Scan(&person)
		if err != nil {
			return err
		}
		if a.Action == "remove" {
			if a.Target > 0 && a.Target != person {
				return ErrInvalidValue
			}
			if _, err = tx.Exec("INSERT OR IGNORE INTO face_exclusions VALUES(?,?)", a.ID, person); err != nil {
				return err
			}
			// Start a separate candidate, preserving the user's correction across rescans.
			result, err := tx.Exec("INSERT INTO faces(name) VALUES('')")
			if err != nil {
				return err
			}
			newID, err := result.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE face_recognition SET face_id=? WHERE id=?", newID, a.ID); err != nil {
				return err
			}
			if _, err = tx.Exec("DELETE FROM face_sample_groups WHERE sample_id=?", a.ID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO face_features(id,model,score,locked) VALUES(?,'legacy',0,1) ON CONFLICT(id) DO UPDATE SET locked=1,review=0`, a.ID)
	} else {
		if err = visiblePerson(tx, ids, a.ID); err != nil {
			return err
		}
		switch a.Action {
		case "name":
			name := strings.TrimSpace(a.Name)
			if name == "" {
				return ErrInvalidValue
			}
			_, err = tx.Exec("UPDATE faces SET name=?,tag='' WHERE id=?", name, a.ID)
		case "ignore", "restore":
			tag := ""
			if a.Action == "ignore" {
				tag = "ignored"
			}
			_, err = tx.Exec("UPDATE faces SET tag=? WHERE id=?", tag, a.ID)
		case "merge", "confirm-merge", "dismiss-merge":
			if a.ID == a.Target || a.Target <= 0 {
				return ErrInvalidValue
			}
			if err = visiblePerson(tx, ids, a.Target); err != nil {
				return err
			}
			if a.Action == "dismiss-merge" {
				pair := personPair(a.ID, a.Target)
				if _, err = tx.Exec("INSERT OR IGNORE INTO face_merge_dismissals(a,b) VALUES(?,?)", pair[0], pair[1]); err != nil {
					return err
				}
				return tx.Commit()
			}
			if a.Action == "confirm-merge" {
				g, err := readMergeGallery(tx, ids, personPair(a.ID, a.Target))
				if err != nil {
					return err
				}
				current := g.suggestions()
				if len(current) != 1 || current[0].Target.ID != a.Target {
					return fmt.Errorf("%w: 合并建议已变化，请刷新后再确认", ErrInvalidValue)
				}
			}
			var conflict bool
			if err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM face_exclusions e JOIN face_recognition r ON r.id=e.sample_id WHERE (r.face_id=? AND e.person_id=?) OR (r.face_id=? AND e.person_id=?))`, a.ID, a.Target, a.Target, a.ID).Scan(&conflict); err != nil {
				return err
			}
			if conflict {
				return fmt.Errorf("%w: 这两组之间有人工排除记录", ErrInvalidValue)
			}
			// Preserve both galleries before changing ownership. A later merge keeps
			// the original group even for samples added through an earlier alias.
			if _, err = tx.Exec(`INSERT INTO face_sample_groups(sample_id,group_id,merge_reference)
				SELECT id,face_id,1 FROM face_recognition WHERE face_id IN (?,?)
				ON CONFLICT(sample_id) DO UPDATE SET merge_reference=1`, a.ID, a.Target); err != nil {
				return err
			}
			if _, err = tx.Exec(`INSERT OR IGNORE INTO face_exclusions SELECT sample_id,? FROM face_exclusions WHERE person_id=?`, a.Target, a.ID); err != nil {
				return err
			}
			// Move exclusions from a retired identity to its new owner.
			if _, err = tx.Exec(`INSERT OR IGNORE INTO face_merge_dismissals(a,b)
				SELECT min(other,?),max(other,?) FROM (
					SELECT CASE WHEN a=? THEN b ELSE a END AS other FROM face_merge_dismissals WHERE a=? OR b=?
				) WHERE other<>?`, a.Target, a.Target, a.ID, a.ID, a.ID, a.Target); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE face_recognition SET face_id=? WHERE face_id=?", a.Target, a.ID); err != nil {
				return err
			}
			_, err = tx.Exec("DELETE FROM faces WHERE id=?", a.ID)
		default:
			return fmt.Errorf("%w: 不支持的人物操作", ErrInvalidValue)
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
