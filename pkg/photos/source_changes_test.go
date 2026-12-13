package photos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/internal/testmedia"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestPhotoSourceChanges(t *testing.T) {
	for _, scenario := range []string{"swapped", "added", "removed", "movfirst", "partial-added", "partial-removed", "partial-movfirst"} {
		t.Run(scenario, func(t *testing.T) {
			scenario, partial := strings.CutPrefix(scenario, "partial-")
			dbs, e := db.Initialize(t.TempDir())
			require.NoError(t, e)
			defer dbs.Close()
			b := &db.Bucket{Name: "test", Location: t.TempDir()}
			b.MarkerID, e = fs.BindBucketMarker(b.Location, "")
			require.NoError(t, e)
			require.NoError(t, dbs.CreateBucket(b))
			s := &Service{db: dbs, buckets: []int{b.ID}}
			put := func(name string, data []byte) *db.File {
				file := filepath.Join(b.Location, name)
				require.NoError(t, os.WriteFile(file, data, 0600))
				info, err := os.Stat(file)
				require.NoError(t, err)
				f := &db.File{BucketID: b.ID, Path: "/" + name, Directory: "/", Name: name, Ext: filepath.Ext(name), Size: info.Size(), ModTime: info.ModTime()}
				require.NoError(t, dbs.CreateFile(f))
				return f
			}
			if scenario == "swapped" {
				f := put("snap.jpg", []byte("old"))
				p := &db.Photo{FileID: &f.ID, Width: 30, Height: 30}
				require.NoError(t, dbs.CreatePhoto(p))
				require.NoError(t, os.Remove(filepath.Join(b.Location, fs.BucketMarkerName)))
				_, e = fs.BindBucketMarker(b.Location, "")
				require.NoError(t, e)
				require.NoError(t, os.WriteFile(filepath.Join(b.Location, f.Name), []byte("different volume"), 0600))
				require.Error(t, fs.CheckBucketMarker(b.Location, b.MarkerID))
				_, err := s.LiveView(p.ID, false)
				require.ErrorIs(t, err, fs.ErrBucketOffline)
				_, err = s.Preview(p.ID, "thumbnail")
				require.ErrorIs(t, err, fs.ErrBucketOffline)
				require.ErrorIs(t, s.scanBucket(b.ID).err, fs.ErrBucketOffline)
				return
			}
			dir := testmedia.Photos(t)
			still, err := os.ReadFile(filepath.Join(dir, "live.heic"))
			require.NoError(t, err)
			movie, err := os.ReadFile(filepath.Join(dir, "live.mov"))
			require.NoError(t, err)
			var mov *db.File
			if scenario == "movfirst" || scenario == "removed" {
				mov = put("snap.mov", movie)
			}
			if scenario != "movfirst" {
				put("snap.heic", still)
			}
			require.NoError(t, s.ScanAll())
			before, n, err := s.ListPhotos(0, 0, "", nil, db.PhotoTypeAll, 0, 0)
			require.NoError(t, err)
			require.EqualValues(t, 1, n)
			require.Equal(t, scenario == "removed", before[0].Live)
			switch scenario {
			case "movfirst":
				put("snap.heic", still)
			case "added":
				put("snap.mov", movie)
			case "removed":
				require.NoError(t, dbs.DeleteFile(mov.ID))
				require.NoError(t, os.Remove(filepath.Join(b.Location, mov.Name)))
			}
			if partial {
				name := "/snap.mov"
				if scenario == "movfirst" {
					name = "/snap.heic"
				}
				s.ScanPaths(b, []string{name})
			} else {
				require.NoError(t, s.ScanAll())
			}
			rows, total, e := s.ListPhotos(0, 0, "", nil, db.PhotoTypeAll, 0, 0)
			require.NoError(t, e)
			require.EqualValues(t, 1, total)
			require.Equal(t, scenario != "removed", rows[0].Live)
			_, pending, err := dbs.ListPhotoFile(b.ID, 0, 0)
			require.NoError(t, err)
			require.Zero(t, pending)
		})
	}
}
