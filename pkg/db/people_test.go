package db

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/face"
	"github.com/stretchr/testify/require"
)

func testJob(t *testing.T, d Database, bucket int, path, content string) ScanJob {
	t.Helper()
	f := File{BucketID: bucket, Directory: "/", Path: path, Name: path, Checksum: []byte(content)}
	require.NoError(t, d.CreateFile(&f))
	p := Photo{FileID: &f.ID, Checksum: f.Checksum}
	require.NoError(t, d.CreatePhoto(&p))
	return ScanJob{ID: p.ID, Checksum: p.Checksum}
}

func TestPhotoFacesIncludesUnassignedAndScopesToVisiblePhoto(t *testing.T) {
	d, err := Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	bucket := Bucket{Name: "photos", Location: t.TempDir()}
	require.NoError(t, d.CreateBucket(&bucket))
	job := testJob(t, d, bucket.ID, "/group.jpg", "original")
	s := d.People()
	_, err = s.db.Exec("INSERT INTO faces(id,name) VALUES(7,'WIFI'),(8,'')")
	require.NoError(t, err)
	_, err = s.db.Exec(`INSERT INTO face_recognition(photo_id,id,face_id,left,top,right,bottom) VALUES
		(?1,11,7,15,10,30,35), (?1,12,8,45,10,60,35), (?1,13,NULL,75,10,90,35), (?1,14,8,NULL,NULL,NULL,NULL)`, job.ID)
	require.NoError(t, err)
	ids := []int{bucket.ID}
	got, err := s.PhotoFaces(ids, job.ID)
	require.NoError(t, err)
	require.Equal(t, []PhotoFace{
		{ID: 11, Name: "WIFI", Left: 15, Top: 10, Right: 30, Bottom: 35},
		{ID: 12, Left: 45, Top: 10, Right: 60, Bottom: 35},
		{ID: 13, Left: 75, Top: 10, Right: 90, Bottom: 35},
	}, got)
	got, err = s.PhotoFaces(nil, job.ID)
	require.NoError(t, err)
	require.Equal(t, []PhotoFace{}, got)
	_, err = s.db.Exec("UPDATE files SET checksum=? WHERE bucket_id=?", []byte("replacement"), bucket.ID)
	require.NoError(t, err)
	got, err = s.PhotoFaces(ids, job.ID)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestMergedFaceGroupsRouteNewPhotos(t *testing.T) {
	root := t.TempDir()
	d, err := Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	bucket := Bucket{Name: "photos", Location: t.TempDir()}
	require.NoError(t, d.CreateBucket(&bucket))
	ids := []int{bucket.ID}
	s := d.People()
	detect := func(box face.Detection, path string) (int, sql.NullInt64) {
		t.Helper()
		job := testJob(t, d, bucket.ID, path, path)
		submit(t, s, ids, job, box)
		_, err := s.GroupPending(ids)
		require.NoError(t, err)
		var sample int
		var person sql.NullInt64
		require.NoError(t, s.db.QueryRow("SELECT id,face_id FROM face_recognition WHERE photo_id=?", job.ID).Scan(&sample, &person))
		return sample, person
	}
	owner := func(sample int) (person, group, reference int) {
		t.Helper()
		require.NoError(t, s.db.QueryRow(`SELECT r.face_id,coalesce(g.group_id,r.face_id),coalesce(g.merge_reference,0)
			FROM face_recognition r LEFT JOIN face_sample_groups g ON g.sample_id=r.id WHERE r.id=?`, sample).Scan(&person, &group, &reference))
		return
	}
	// Three original groups, with sufficient samples to fill each old gallery.
	person := make([]int, 3)
	for group := range person {
		for i := 0; i < 3; i++ {
			_, p := detect(testBox(group, 0), fmt.Sprintf("%d-%d", group, i))
			person[group] = int(p.Int64)
		}
	}
	// This fourth view joins group 1, but its detection score ranks below its top three.
	profile := testBox(3, 0)
	profile.Vector[1] = 0.7
	profile.Score = .91
	_, before := detect(profile, "profile")
	require.EqualValues(t, person[1], before.Int64)
	merge := func(from, to int) {
		t.Helper()
		require.NoError(t, s.Edit(ids, PersonAction{Action: "merge", ID: from, Target: to}))
	}
	merge(person[1], person[0])
	merge(person[2], person[0])
	require.NoError(t, d.Close())
	d, err = Initialize(root)
	require.NoError(t, err)
	s = d.People()

	newSample, hit := detect(testBox(3, 0), "new-profile")
	require.EqualValues(t, person[0], hit.Int64)
	p, g, pinned := owner(newSample)
	require.Equal(t, []int{person[0], person[1], 0}, []int{p, g, pinned})
	mixed := testBox(1, 0)
	mixed.Vector[2] = 1
	_, hit = detect(mixed, "matches-two-merged-groups")
	require.EqualValues(t, person[0], hit.Int64)
	list, err := s.List(ids, 1)
	require.NoError(t, err)
	require.Len(t, list, 1)

	_, other := detect(testBox(4, 0), "other-person")
	require.NoError(t, s.Edit(ids, PersonAction{Action: "name", ID: int(other.Int64), Name: "Other"}))
	uncertain := testBox(2, 0)
	uncertain.Vector[4] = 1
	sample, hit := detect(uncertain, "matches-two-people")
	require.False(t, hit.Valid)
	var review bool
	require.NoError(t, s.db.Get(&review, "SELECT review FROM face_features WHERE id=?", sample))
	require.True(t, review)

	// A later merge through an intermediate owner keeps the original subgroup.
	merge(person[0], int(other.Int64))
	p, g, pinned = owner(newSample)
	require.Equal(t, []int{int(other.Int64), person[1], 1}, []int{p, g, pinned})
	require.NoError(t, s.Edit(ids, PersonAction{Action: "remove", ID: newSample, Target: p}))
	newPerson, newGroup, pinned := owner(newSample)
	require.NotEqual(t, p, newPerson)
	require.Equal(t, newPerson, newGroup)
	require.Zero(t, pinned)
}
func testBox(kind, x int) face.Detection {
	v := make([]float32, 128)
	v[kind] = 1
	return face.Detection{Left: x, Top: 10, Right: x + 100, Bottom: 110, Score: .98, Vector: v, Thumbnail: []byte("sample")}
}
func submit(t *testing.T, s *PeopleStore, ids []int, j ScanJob, boxes ...face.Detection) {
	t.Helper()
	require.NoError(t, s.Finish(ids, j, face.Result{ID: j.ID, Version: face.Version, Faces: boxes}))
}
func TestPeopleRecognitionLifecycle(t *testing.T) {
	d, err := Initialize(t.TempDir())
	require.NoError(t, err)
	defer d.Close()
	s := d.People()
	b := Bucket{Name: "photos", Location: t.TempDir()}
	require.NoError(t, d.CreateBucket(&b))
	ids := []int{b.ID}
	a := testJob(t, d, b.ID, "a", "hash1")
	b2 := testJob(t, d, b.ID, "b", "hash2")
	duplicate := testJob(t, d, b.ID, "copy", "hash1")
	x, y := testBox(0, 10), testBox(1, 230)
	submit(t, s, ids, a, x, y)
	submit(t, s, ids, a, x, y)
	submit(t, s, ids, duplicate, x)
	_, err = s.GroupPending(ids)
	require.NoError(t, err)
	people, err := s.List(ids, 2)
	require.NoError(t, err)
	require.Empty(t, people)
	submit(t, s, ids, b2, x)
	_, err = s.GroupPending(ids)
	require.NoError(t, err)
	people, err = s.List(ids, 2)
	require.NoError(t, err)
	require.Len(t, people, 1)
	person := people[0]
	require.Equal(t, 2, person.Count)
	// The album counts distinct photo contents and paginates full photos, not face samples.
	require.Contains(t, []int{a.ID, b2.ID, duplicate.ID}, person.CoverPhotoID)
	first, total, err := s.Photos(ids, person.ID, 0, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, first, 1)
	second, _, err := s.Photos(ids, person.ID, 1, 1)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.NotEqual(t, first[0].Checksum, second[0].Checksum)
	require.NotEmpty(t, first[0].FileName)
	outside, count, err := s.Photos(nil, person.ID, 0, 48)
	require.NoError(t, err)
	require.Empty(t, outside)
	require.Zero(t, count)
	members, err := s.Members(ids, person.ID, 0)
	require.NoError(t, err)
	require.Len(t, members, 3)
	require.NoError(t, s.Edit(ids, PersonAction{Action: "name", ID: person.ID, Name: "小林"}))
	require.NoError(t, s.Edit(ids, PersonAction{Action: "remove", ID: members[0].ID, Target: person.ID}))
	require.NoError(t, s.Rescan(ids, a.ID))
	submit(t, s, ids, a, x, y)
	_, err = s.GroupPending(ids)
	require.NoError(t, err)
	membersAfter, err := s.Members(ids, person.ID, 0)
	require.NoError(t, err)
	require.Len(t, membersAfter, 2)
	people, err = s.List(ids, 10)
	require.NoError(t, err)
	require.Len(t, people, 1)
	require.Equal(t, "小林", people[0].Name)
	hidden, err := s.List(nil, 1)
	require.NoError(t, err)
	require.Empty(t, hidden)
	require.ErrorIs(t, s.Edit(nil, PersonAction{Action: "ignore", ID: person.ID}), sql.ErrNoRows)
	var corrected, others int
	require.NoError(t, s.db.Get(&corrected, "SELECT face_id FROM face_recognition WHERE id=?", members[0].ID))
	require.NotEqual(t, person.ID, corrected)
	require.NoError(t, s.db.Get(&others, "SELECT count(*) FROM face_recognition WHERE photo_id=?", a.ID))
	require.Equal(t, 2, others)
	require.ErrorIs(t, s.Edit(ids, PersonAction{Action: "merge", ID: corrected, Target: person.ID}), ErrInvalidValue)
	require.NoError(t, s.Edit(ids, PersonAction{Action: "ignore", ID: person.ID}))
	people, err = s.List(ids, 10)
	require.NoError(t, err)
	require.True(t, people[0].Ignored)
	require.NoError(t, s.Edit(ids, PersonAction{Action: "restore", ID: person.ID}))
	require.NoError(t, d.DeletePhoto(b2.ID))
	stats, err := s.Stats(ids)
	require.NoError(t, err)
	require.Equal(t, 2, stats.Done)
}
func TestPeopleAtomicRetryAndStaleResults(t *testing.T) {
	d, err := Initialize(t.TempDir())
	require.NoError(t, err)
	defer d.Close()
	s := d.People()
	b := Bucket{Name: "photos", Location: t.TempDir()}
	require.NoError(t, d.CreateBucket(&b))
	ids := []int{b.ID}
	j := testJob(t, d, b.ID, "portrait", "version-1")
	reply := face.Result{ID: j.ID, Version: face.Version, Faces: []face.Detection{testBox(0, 10), {Score: .9}}}
	require.Error(t, s.Finish(ids, j, reply))
	stats, err := s.Stats(ids)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Pending)
	var n int
	require.NoError(t, s.db.Get(&n, "SELECT count(*) FROM face_recognition"))
	require.Zero(t, n)
	require.NoError(t, s.Finish(ids, j, face.Result{ID: j.ID, Version: face.Version, Error: "read failed"}))
	stats, err = s.Stats(ids)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Failed)
	require.NoError(t, s.Retry(ids))
	submit(t, s, ids, j)
	stats, err = s.Stats(ids)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Done)
	require.NoError(t, s.Finish(ids, j, face.Result{ID: j.ID, Version: face.Version, Error: "late error"}))
	f, err := d.GetFile(b.ID, "portrait")
	require.NoError(t, err)
	f.Checksum = []byte("version-2")
	require.NoError(t, d.UpdateFile(f))
	p := Photo{FileID: &f.ID, Checksum: f.Checksum}
	require.NoError(t, d.CreatePhoto(&p))
	require.Equal(t, j.ID, p.ID)
	submit(t, s, ids, j, testBox(1, 1))
	stats, err = s.Stats(ids)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Pending)
	require.NoError(t, s.db.Get(&n, "SELECT count(*) FROM face_recognition"))
	require.Zero(t, n)
}

func TestUnhashedPhotoVersionAndHashBackfill(t *testing.T) {
	d, err := Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.Close()) })
	b := Bucket{Name: "media", Location: t.TempDir()}
	require.NoError(t, d.CreateBucket(&b))
	f := File{BucketID: b.ID, Name: "a.jpg", Path: "/a.jpg", Directory: "/", Size: 8, ModTime: time.Now().UTC()}
	require.NoError(t, d.CreateFile(&f))
	p := Photo{FileID: &f.ID, SourceSize: &f.Size, SourceModTime: &f.ModTime}
	require.NoError(t, d.CreatePhoto(&p))
	ids := []int{b.ID}
	s := d.People()
	first, err := s.Next(ids)
	require.NoError(t, err)
	f.ModTime = f.ModTime.Add(time.Second)
	require.NoError(t, d.UpdateFile(&f))
	_, err = s.Next(ids)
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.NoError(t, d.CreatePhoto(&p))
	// A worker finishing the previous metadata version must not mark this one done.
	require.NoError(t, s.Finish(ids, first, face.Result{ID: p.ID, Version: face.Version}))
	job, err := s.Next(ids)
	require.NoError(t, err)
	sum := []byte("12345678")
	job.ContentHash = sum
	submit(t, s, ids, job, testBox(0, 0))
	var sample int
	require.NoError(t, s.db.QueryRow("SELECT id FROM face_recognition WHERE photo_id=?", p.ID).Scan(&sample))
	require.NoError(t, d.SaveFileChecksum(&f, sum))
	p.Checksum = sum
	require.NoError(t, d.CreatePhoto(&p))
	var checksum []byte
	require.NoError(t, s.db.QueryRow("SELECT checksum FROM face_scans WHERE photo_id=?", p.ID).Scan(&checksum))
	require.Equal(t, sum, checksum)
	var present bool
	require.NoError(t, s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM face_recognition WHERE id=?)", sample).Scan(&present))
	require.True(t, present)
}
