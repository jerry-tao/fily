package db

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepresentativeViews(t *testing.T) {
	vector, err := unitVector(testBox(0, 0).Vector)
	require.NoError(t, err)
	var samples []galleryFace
	for i, turn := range []float64{0, 0, -.45, .45, -.85} {
		samples = append(samples, galleryFace{exemplar: exemplar{vector: vector}, photoKey: fmt.Sprint(i), turn: sql.NullFloat64{Float64: turn, Valid: true}})
	}
	// The most extreme angle comes from a copy of the frontal seed's photo.
	samples[4].photoKey = samples[0].photoKey
	require.Equal(t, []galleryFace{samples[0], samples[2], samples[3]}, diverseViews(samples, 3))
	for i := range samples {
		samples[i].turn.Valid = false
	}
	samples[3].vector, err = unitVector(testBox(1, 0).Vector)
	require.NoError(t, err)
	require.Equal(t, []galleryFace{samples[0], samples[3]}, diverseViews(samples, 2))
}

func TestReviewMergeSuggestions(t *testing.T) {
	for _, decision := range []string{"confirm-merge", "dismiss-merge"} {
		t.Run(decision, func(t *testing.T) {
			d, err := Initialize(t.TempDir())
			require.NoError(t, err)
			defer d.Close()
			b := Bucket{Name: "album", Location: t.TempDir()}
			require.NoError(t, d.CreateBucket(&b))
			s := d.People()
			ids := []int{b.ID}
			newPerson := func(name string) int {
				row, err := s.db.Exec("INSERT INTO faces(name) VALUES(?)", name)
				require.NoError(t, err)
				id, err := row.LastInsertId()
				require.NoError(t, err)
				return int(id)
			}
			addMember := func(person int, path, content string) int {
				job := testJob(t, d, b.ID, path, content)
				submit(t, s, ids, job, testBox(0, 0))
				_, err := s.db.Exec("UPDATE face_recognition SET face_id=? WHERE photo_id=?", person, job.ID)
				require.NoError(t, err)
				return job.ID
			}
			reviews := func(ids []int) []MergeSuggestion {
				items, err := s.MergeSuggestions(ids)
				require.NoError(t, err)
				return items
			}
			a, bID := newPerson(""), newPerson("林")
			addMember(a, "a1", "a1")
			addMember(a, "a2", "a2")
			b1 := addMember(bID, "b1", "b1")
			addMember(bID, "copy-of-b1", "b1")
			require.Empty(t, reviews(ids), "duplicates cannot corroborate a single match")
			addMember(bID, "b2", "b2")
			require.Empty(t, reviews(nil))
			items := reviews(ids)
			require.Len(t, items, 1)
			require.Equal(t, bID, items[0].Target.ID, "retain the existing name")
			require.Equal(t, a, items[0].Source.ID)
			_, err = s.db.Exec("INSERT INTO face_recognition(photo_id,face_id) VALUES(?,?)", b1, a)
			require.NoError(t, err)
			require.Empty(t, reviews(ids), "co-occurring people are distinct")
			_, err = s.db.Exec("DELETE FROM face_recognition WHERE photo_id=? AND face_id=?", b1, a)
			require.NoError(t, err)
			require.NoError(t, s.Edit(ids, PersonAction{Action: decision, ID: a, Target: bID}))
			require.Empty(t, reviews(ids))
			if decision == "dismiss-merge" {
				require.ErrorIs(t, s.Edit(ids, PersonAction{Action: "confirm-merge", ID: a, Target: bID}), ErrInvalidValue)
				c := newPerson("")
				addMember(c, "c1", "c1")
				addMember(c, "c2", "c2")
				require.NoError(t, s.Edit(ids, PersonAction{Action: "merge", ID: a, Target: c}))
				require.Empty(t, reviews(ids), "dismissals follow the merged person")
			} else {
				members, err := s.Members(ids, bID, 0)
				require.NoError(t, err)
				require.Len(t, members, 5)
				var references int
				require.NoError(t, s.db.Get(&references, "SELECT count(*) FROM face_sample_groups WHERE merge_reference=1"))
				require.Equal(t, 5, references)
			}
		})
	}
}

func TestModerateMergeNeedsThreeIndependentPairs(t *testing.T) {
	match := func(a, b string, score float32) mergeEvidence {
		return mergeEvidence{left: galleryFace{photoKey: a}, right: galleryFace{photoKey: b}, score: score}
	}
	matches := []mergeEvidence{match("1", "4", .51), match("2", "5", .49)}
	require.Empty(t, corroborated(matches))
	require.Empty(t, corroborated(append(matches, match("4", "6", .47))))
	require.Len(t, corroborated(append(matches, match("3", "6", .47))), 3)
}
