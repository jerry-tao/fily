package music

import (
	"bytes"
	"context"

	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func synthTags(t *testing.T, ext, artist, album string, options ...string) []byte {
	t.Helper()
	name := filepath.Join(t.TempDir(), "song."+ext)
	args := []string{"-v", "error", "-f", "lavfi", "-i", "sine=duration=0.22", "-metadata", "artist=" + artist, "-metadata", "album=" + album, "-metadata", "album_artist=Band", "-metadata", "comment=keep this", "-metadata", "track=3/12", "-metadata", "X-Fily=custom", "-metadata", "lyrics=unmodified"}
	args = append(args, options...)
	out, e := exec.Command("ffmpeg", append(args, name)...).CombinedOutput()
	require.NoError(t, e, string(out))
	data, e := os.ReadFile(name)
	require.NoError(t, e)
	return data
}
func strTag(s string) *string { return &s }
func editSetup(t *testing.T, name string, content []byte) (*Service, string, string) {
	t.Helper()
	s, b, add := setupMusic(t)
	id := add(name, content)
	require.NoError(t, s.SetSource(b.ID, true))
	startIndexer(t, s)
	waitIndexed(t, s)
	return s, fmt.Sprint(id), filepath.Join(b.Location, name)
}
func previewOne(t *testing.T, s *Service, id string, album bool) EditPreview {
	t.Helper()
	p := s.PreviewMetadata(context.Background(), 1, []string{id}, album)
	require.Len(t, p, 1)
	require.Empty(t, p[0].Error)
	return p[0]
}
func applyEdit(s *Service, p EditPreview, c tagChanges) EditResult {
	return s.ApplyMetadata(context.Background(), 1, []EditItem{{p.TrackID, p.Base, c}})[0]
}
func TestEditOnlyChangedTags(t *testing.T) {
	needsTools(t)
	for _, tc := range []struct {
		ext     string
		options []string
	}{{"flac", nil}, {"mp3", nil}, {"mp3", []string{"-id3v2_version", "3"}}, {"m4a", nil}, {"m4a", []string{"-movflags", "+faststart", "-c:a", "alac"}}, {"wv", nil}, {"ape", nil}} {
		t.Run(tc.ext+strings.Join(tc.options, ""), func(t *testing.T) {
			var data []byte
			if tc.ext == "ape" {
				data = silentAPE()
			} else {
				data = synthTags(t, tc.ext, "Artist", "Album", tc.options...)
			}
			s, id, name := editSetup(t, "song."+tc.ext, data)
			pcm := checksumPCM(t, name)
			p := previewOne(t, s, id, false)
			require.Empty(t, p.Values["title"])
			c := tagChanges{"artist": strTag("周杰伦")}
			r := applyEdit(s, p, c)
			require.Empty(t, r.Error)
			require.Len(t, r.Tracks, 1)
			require.Equal(t, "周杰伦", r.Tracks[0].Artist)
			require.Equal(t, "song", r.Tracks[0].Title)
			require.Equal(t, pcm, checksumPCM(t, name))
			meta, e := probe(context.Background(), name)
			require.NoError(t, e)
			require.Equal(t, "周杰伦", meta.Tags["artist"])
			require.NotContains(t, meta.Tags, "title")
			if tc.ext != "ape" {
				require.Equal(t, "Album", meta.Tags["album"])
				require.Equal(t, "keep this", meta.Tags["comment"])
			}
			after, e := os.ReadFile(name)
			require.NoError(t, e)
			if bytes.Contains(data, []byte("custom")) {
				require.Contains(t, string(after), "custom")
			}
			stat, e := os.Stat(name)
			require.NoError(t, e)
			require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
			require.Empty(t, applyEdit(s, p, c).Error)
			stat2, e := os.Stat(name)
			require.NoError(t, e)
			require.True(t, os.SameFile(stat, stat2))
			p = previewOne(t, s, id, false)
			r = applyEdit(s, p, tagChanges{"artist": nil, "albumArtist": strTag("专辑歌手"), "title": strTag("新歌")})
			require.Empty(t, r.Error)
			lib, e := s.Library(context.Background())
			require.NoError(t, e)
			require.Equal(t, "专辑歌手", lib.Tracks[0].AlbumArtist)
			require.Equal(t, "新歌", lib.Tracks[0].Title)
			require.Empty(t, lib.Tracks[0].Artist)
			require.Equal(t, id, lib.Tracks[0].ID)
		})
	}
}
func TestMetadataExternalMergeAndConflict(t *testing.T) {
	needsTools(t)
	s, id, name := editSetup(t, "song.flac", synthTags(t, "flac", "Original", "Before"))
	p := previewOne(t, s, id, false)
	require.NoError(t, os.WriteFile(name, synthTags(t, "flac", "Original", "After"), 0600))
	r := applyEdit(s, p, tagChanges{"artist": strTag("Fily")})
	require.Empty(t, r.Error)
	require.Equal(t, "After", r.Tracks[0].Album)
	require.Equal(t, "Fily", r.Tracks[0].Artist)
	p = previewOne(t, s, id, false)
	external := synthTags(t, "flac", "Disk", "After")
	require.NoError(t, os.WriteFile(name, external, 0600))
	r = applyEdit(s, p, tagChanges{"artist": strTag("New"), "album": strTag("Do not apply")})
	require.Equal(t, []string{"artist"}, r.Conflicts)
	require.Equal(t, "Disk", r.Current.Values["artist"])
	got, e := os.ReadFile(name)
	require.NoError(t, e)
	require.Equal(t, external, got)
	require.Empty(t, applyEdit(s, *r.Current, tagChanges{"artist": strTag("New")}).Error)
	st, e := os.Stat(name)
	require.NoError(t, e)
	got, e = os.ReadFile(name)
	require.NoError(t, e)
	require.Contains(t, string(got), "New")
	require.NoError(t, os.WriteFile(name, bytes.ReplaceAll(got, []byte("New"), []byte("Ext")), 0600))
	require.NoError(t, os.Chtimes(name, time.Now(), st.ModTime()))
	num, _ := trackFileID(id)
	a, e := s.file(num)
	require.NoError(t, e)
	s.BucketChanged(a.bucket.ID, []string{a.row.Path}, fs.PathChanges{"song.flac": false})
	waitIndexed(t, s)
	lib, e := s.Library(context.Background())
	require.NoError(t, e)
	require.Equal(t, "Ext", lib.Tracks[0].Artist)
}
func TestMetadataCUE(t *testing.T) {
	needsTools(t)
	s, b, add := setupMusic(t)
	data := silentAPE()
	id := add("A.ape", data)
	raw := "\uFEFFREM preserve\r\nPERFORMER \"Band\"\r\nFILE \"A.ape\" WAVE\r\n  TRACK 01 AUDIO\r\n    TITLE \"One\"\r\n    INDEX 01 00:00:00\r\n  TRACK 03 AUDIO\r\n    TITLE \"Two\"\r\n    INDEX 01 00:00:06\r\n"
	add("A.cue", []byte(raw))
	require.NoError(t, s.SetSource(b.ID, true))
	startIndexer(t, s)
	waitIndexed(t, s)
	p := previewOne(t, s, fmt.Sprintf("%d.3", id), false)
	require.Equal(t, "Band", p.Fallback["artist"])
	require.NotEmpty(t, applyEdit(s, p, tagChanges{"album": strTag("Wrong scope")}).Error)
	r := applyEdit(s, p, tagChanges{"artist": strTag("个人"), "title": strTag("新曲")})
	require.Empty(t, r.Error)
	require.Equal(t, "Band", r.Tracks[0].Artist)
	require.Equal(t, "个人", r.Tracks[1].Artist)
	got, e := os.ReadFile(filepath.Join(b.Location, "A.cue"))
	require.NoError(t, e)
	require.Equal(t, strings.Replace(raw, "TITLE \"Two\"", "PERFORMER \"个人\"\r\n    TITLE \"新曲\"", 1), string(got))
	orig, e := os.ReadFile(filepath.Join(b.Location, "A.ape"))
	require.NoError(t, e)
	require.Equal(t, data, orig)
	p = previewOne(t, s, fmt.Sprintf("%d.1", id), true)
	require.Equal(t, 2, p.Affected)
	r = applyEdit(s, p, tagChanges{"albumArtist": strTag("New"), "album": strTag("Live")})
	require.Empty(t, r.Error)
	require.Equal(t, "New", r.Tracks[0].Artist)
	require.Equal(t, "个人", r.Tracks[1].Artist)
	require.Equal(t, "Live", r.Tracks[1].Album)
}
func TestEditRefusesUnsafeRequests(t *testing.T) {
	needsTools(t)
	data := synthTags(t, "flac", "Original", "Before")
	s, id, name := editSetup(t, "song.flac", data)
	p := previewOne(t, s, id, false)
	test := EditItem{id, p.Base, tagChanges{"artist": strTag("Changed")}}
	require.NotEmpty(t, s.ApplyMetadata(context.Background(), 2, []EditItem{test})[0].Error)
	require.NotEmpty(t, applyEdit(s, p, tagChanges{"notAField": nil}).Error)
	require.NoError(t, os.Chmod(name, 0400))
	require.NotEmpty(t, applyEdit(s, p, test.Changes).Error)
	got, e := os.ReadFile(name)
	require.NoError(t, e)
	require.Equal(t, data, got)
	require.NoError(t, os.Chmod(name, 0600))
	require.NoError(t, os.Link(name, name+".link"))
	require.NotEmpty(t, applyEdit(s, p, test.Changes).Error)
}

func TestEditArtworkAndUnknownFrames(t *testing.T) {
	needsTools(t)
	for _, ext := range []string{"mp3", "flac", "m4a"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "art."+ext)
			cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.25", "-f", "lavfi", "-i", "color=blue:size=64x64:duration=0.02", "-map", "0:a", "-map", "1:v", "-c:v", "mjpeg", "-disposition:v", "attached_pic", "-metadata", "artist=Before", "-metadata", "X-Custom=HiddenValue", name)
			out, e := cmd.CombinedOutput()
			require.NoError(t, e, string(out))
			art, e := exec.Command("ffmpeg", "-v", "error", "-i", name, "-map", "0:v", "-c", "copy", "-f", "image2pipe", "pipe:1").Output()
			require.NoError(t, e)
			data, e := os.ReadFile(name)
			require.NoError(t, e)
			require.NotEmpty(t, art)
			require.True(t, bytes.Contains(data, art))
			s, id, src := editSetup(t, "cover."+ext, data)
			p := previewOne(t, s, id, false)
			r := applyEdit(s, p, tagChanges{"artist": strTag("After")})
			require.Empty(t, r.Error)
			got, e := os.ReadFile(src)
			require.NoError(t, e)
			require.True(t, bytes.Contains(got, art))
			if bytes.Contains(data, []byte("HiddenValue")) {
				require.True(t, bytes.Contains(got, []byte("HiddenValue")))
			}
		})
	}
}

func TestEditRepeatedValuesAndFileIdentity(t *testing.T) {
	needsTools(t)
	data := synthTags(t, "flac", "Original", "Album")
	s, id, name := editSetup(t, "song.flac", data)
	p := previewOne(t, s, id, false)
	change := EditItem{p.TrackID, p.Base, tagChanges{"artist": strTag("Next")}}
	for _, r := range s.ApplyMetadata(context.Background(), 1, []EditItem{change, change}) {
		require.NotEmpty(t, r.Error)
	}
	start, e := os.ReadFile(name)
	require.NoError(t, e)
	require.Equal(t, data, start)
	data[len(data)-2] ^= 1
	require.NoError(t, os.WriteFile(name, data, 0600))
	require.NotEmpty(t, applyEdit(s, p, change.Changes).Error)
	end, e := os.ReadFile(name)
	require.NoError(t, e)
	require.Equal(t, data, end)
	raw := []byte{0, 0, 0, 0, 2, 0, 0, 0, 8, 0, 0, 0}
	raw = append(raw, []byte("ARTIST=A")...)
	raw = append(raw, 8, 0, 0, 0)
	raw = append(raw, []byte("artist=B")...)
	_, err := vorbisComments(raw, change.Changes)
	require.ErrorIs(t, err, errMultiple)
	out, err := vorbisComments(raw, tagChanges{"album": strTag("New")})
	require.NoError(t, err)
	require.True(t, bytes.Contains(out, raw[8:]))
}
