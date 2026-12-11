package db

import (
	"database/sql"
	"math"

	"github.com/jerry-tao/fily/pkg/face"
)

// Turn is optional so old libraries can use feature diversity until a photo is rescanned.
type galleryFace struct {
	exemplar
	id, photoID             int
	photoKey, name          string
	turn                    sql.NullFloat64
	locked, pinned, ignored bool
}

func gallery(tx *sql.Tx, ids []int, pair [2]int) ([]galleryFace, error) {
	q := `SELECT r.face_id,coalesce(g.group_id,r.face_id),v.vector,r.id,p.id,` + distinctPhoto + `,
		coalesce(person.name,''),v.turn,v.locked,coalesce(g.merge_reference,0),coalesce(person.tag,'')='ignored'
		FROM face_recognition r JOIN face_features v ON v.id=r.id JOIN faces person ON person.id=r.face_id
		JOIN photos p ON p.id=r.photo_id LEFT JOIN face_sample_groups g ON g.sample_id=r.id
		WHERE p.id IN (` + visiblePhotos + `) AND v.model=? AND v.eligible=1 AND v.review=0 AND length(v.vector)=512`
	args := []any{sourceIDs(ids), face.Version}
	if pair[0] != 0 {
		q += " AND r.face_id IN (?,?)"
		args = append(args, pair[0], pair[1])
	}
	rows, err := tx.Query(q+" ORDER BY v.locked DESC,v.score DESC,r.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []galleryFace
	for rows.Next() {
		var s galleryFace
		if err := rows.Scan(&s.person, &s.group, &s.vector, &s.id, &s.photoID, &s.photoKey, &s.name, &s.turn, &s.locked, &s.pinned, &s.ignored); err != nil {
			return nil, err
		}
		samples = append(samples, s)
	}
	return samples, rows.Err()
}

// Start with the best quality face, then cover views farthest from those
// already selected. Never spend two automatic slots on copies of the same photo.
func diverseViews(samples []galleryFace, limit int) []galleryFace {
	if len(samples) == 0 {
		return nil
	}
	selected := make([]galleryFace, 0, min(limit, len(samples)))
	used := make(map[string]bool)
	nearest := make([]float64, len(samples))
	for i := range nearest {
		nearest[i] = math.Inf(1)
	}
	next := 0
	for next >= 0 && len(selected) < limit {
		pick := samples[next]
		selected = append(selected, pick)
		used[pick.photoKey] = true
		next = -1
		for i, s := range samples {
			if used[s.photoKey] {
				continue
			}
			distance := float64(1 - cosine(s.vector, pick.vector))
			if s.turn.Valid && pick.turn.Valid {
				distance += math.Min(1, math.Abs(s.turn.Float64-pick.turn.Float64))
			}
			nearest[i] = min(nearest[i], distance)
			if next < 0 || (s.locked && !samples[next].locked) || (s.locked == samples[next].locked && nearest[i] > nearest[next]) {
				next = i
			}
		}
	}
	return selected
}

func loadExemplars(tx *sql.Tx, ids []int) ([]exemplar, error) {
	samples, err := gallery(tx, ids, [2]int{})
	if err != nil {
		return nil, err
	}
	var known []exemplar
	automatic := map[[2]int][]galleryFace{}
	for _, s := range samples {
		if s.pinned {
			known = append(known, s.exemplar)
			continue
		}
		key := [2]int{s.person, s.group}
		automatic[key] = append(automatic[key], s)
	}
	for _, group := range automatic {
		for _, s := range diverseViews(group, 3) {
			known = append(known, s.exemplar)
		}
	}
	return known, nil
}
