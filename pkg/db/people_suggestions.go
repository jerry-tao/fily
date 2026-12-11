package db

import (
	"database/sql"
	"sort"
)

type MergeCandidate struct {
	ID      int           `json:"id"`
	Name    string        `json:"name"`
	Samples []MergeSample `json:"samples"`
}
type MergeSample struct {
	ID      int `json:"id"`
	PhotoID int `json:"photoId"`
}
type MergeSuggestion struct {
	Target   MergeCandidate `json:"target"`
	Source   MergeCandidate `json:"source"`
	strength float32
}

func personPair(a, b int) [2]int { return [2]int{min(a, b), max(a, b)} }

type mergeEvidence struct {
	left, right galleryFace
	score       float32
}

func (m mergeEvidence) independent(other mergeEvidence) bool {
	a, b := m.left.photoKey, m.right.photoKey
	return a != other.left.photoKey && a != other.right.photoKey && b != other.left.photoKey && b != other.right.photoKey
}

// A strong pair needs independent corroboration. A moderate pair at the
// automatic matching threshold needs two corroborating pairs (six photos).
func corroborated(matches []mergeEvidence) []mergeEvidence {
	for i, best := range matches {
		if best.score < 0.50 {
			break
		}
		for j := i + 1; j < len(matches); j++ {
			second := matches[j]
			if !best.independent(second) {
				continue
			}
			if best.score >= 0.55 {
				return []mergeEvidence{best, second}
			}
			for _, third := range matches[j+1:] {
				if best.independent(third) && second.independent(third) {
					return []mergeEvidence{best, second, third}
				}
			}
		}
	}
	return nil
}

func compareGroups(left, right []galleryFace) (MergeSuggestion, bool) {
	var matches []mergeEvidence
	for _, a := range left {
		for _, b := range right {
			if a.photoKey == b.photoKey {
				continue
			}
			score := cosine(a.vector, b.vector)
			if score >= 0.45 {
				matches = append(matches, mergeEvidence{a, b, score})
			}
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	pairs := corroborated(matches)
	if len(pairs) == 0 {
		return MergeSuggestion{}, false
	}
	first := pairs[0]
	target := MergeCandidate{ID: first.left.person, Name: first.left.name}
	source := MergeCandidate{ID: first.right.person, Name: first.right.name}
	for _, pair := range pairs {
		target.Samples = append(target.Samples, MergeSample{pair.left.id, pair.left.photoID})
		source.Samples = append(source.Samples, MergeSample{pair.right.id, pair.right.photoID})
	}
	if target.Name == "" && source.Name != "" {
		target, source = source, target
	}
	return MergeSuggestion{target, source, first.score + pairs[1].score}, true
}

type mergeGallery struct {
	groups  map[int][]galleryFace
	blocked map[[2]int]bool
}

func readMergeGallery(tx *sql.Tx, ids []int, pair [2]int) (mergeGallery, error) {
	g := mergeGallery{groups: map[int][]galleryFace{}, blocked: map[[2]int]bool{}}
	samples, err := gallery(tx, ids, pair)
	if err != nil {
		return g, err
	}
	for _, s := range samples {
		if !s.ignored {
			g.groups[s.person] = append(g.groups[s.person], s)
		}
	}
	// Groups on two different faces in one visible photo, or separated manually,
	// should not be proposed as the same person.
	rows, err := tx.Query(`SELECT a,b FROM face_merge_dismissals
		UNION ALL SELECT DISTINCT r.face_id,e.person_id FROM face_exclusions e JOIN face_recognition r ON r.id=e.sample_id WHERE r.face_id IS NOT NULL
		UNION ALL SELECT DISTINCT r.face_id,s.face_id FROM face_recognition r
		JOIN face_recognition s ON s.photo_id=r.photo_id AND s.face_id>r.face_id
		WHERE r.photo_id IN (`+visiblePhotos+`)`, sourceIDs(ids))
	if err != nil {
		return g, err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b int
		if err := rows.Scan(&a, &b); err != nil {
			return g, err
		}
		g.blocked[personPair(a, b)] = true
	}
	return g, rows.Err()
}

func (g mergeGallery) suggestions() []MergeSuggestion {
	var ids []int
	for id, samples := range g.groups {
		// Bound the cross-group comparison while retaining representative views.
		if len(samples) < 2 {
			continue
		}
		g.groups[id] = diverseViews(samples, 24)
		if len(g.groups[id]) >= 2 {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	result := []MergeSuggestion{}
	for i, a := range ids {
		for _, b := range ids[i+1:] {
			if g.blocked[[2]int{a, b}] {
				continue
			}
			if s, ok := compareGroups(g.groups[a], g.groups[b]); ok {
				result = append(result, s)
			}
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].strength > result[j].strength })
	return result
}

func (s *PeopleStore) MergeSuggestions(ids []int) ([]MergeSuggestion, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	g, err := readMergeGallery(tx, ids, [2]int{})
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return g.suggestions(), nil
}
