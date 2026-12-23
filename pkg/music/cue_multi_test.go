package music

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCueMultiFileValidation(t *testing.T) {
	const first = "FILE \"a.flac\" WAVE\n TRACK 01 AUDIO\n INDEX 01 00:00:00\n"
	const second = "FILE \"b.flac\" WAVE\n TRACK 02 AUDIO\n INDEX 01 00:00:00\n"
	sheets, err := parseCue(first + second)
	require.NoError(t, err)
	require.Len(t, sheets, 2)
	require.True(t, sheets[0].wholeFile())
	require.True(t, sheets[1].wholeFile())
	require.Equal(t, 2, sheets[1].Tracks[0].Number)
	for _, input := range []string{
		first + strings.Replace(second, "b.flac", "../b.flac", 1),
		first + strings.Replace(second, "b.flac", `dir\b.flac`, 1),
		first + strings.Replace(second, "b.flac", "a.flac", 1),
		first + strings.Replace(second, "02 AUDIO", "01 AUDIO", 1),
		first + second + "INDEX 01 00:01:00",
		first + second + "TRACK 03 AUDIO\nINDEX 01 00:00:00",
		first + second + "TRACK 03 AUDIO\nINDEX 00 00:01:00",
		first + "FILE \"empty.flac\" WAVE\n" + second,
	} {
		_, err := parseCue(input)
		require.Error(t, err, input)
	}
}

func cueTestFLAC(t *testing.T, tags ...string) []byte {
	t.Helper()
	name := filepath.Join(t.TempDir(), "track.flac")
	args := []string{"-v", "error", "-f", "lavfi", "-i", "sine=duration=0.22"}
	for _, tag := range tags {
		args = append(args, "-metadata", tag)
	}
	out, err := exec.Command("ffmpeg", append(args, name)...).CombinedOutput()
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(name)
	require.NoError(t, err)
	return data
}

func TestCueMultiFileEACSplitTracks(t *testing.T) {
	needsTools(t)
	s, b, add := setupMusic(t)
	a := add("01. 歌.flac", cueTestFLAC(t, "artist=A", "album=Album", "title=Tagged", "track=1"))
	z := add("02. Song.flac", cueTestFLAC(t))
	const cue = `TITLE "Disc"
PERFORMER "Singer"
REM REPLAYGAIN_ALBUM_GAIN -6.14 dB
FILE "01. 歌.flac" WAVE
  TRACK 01 AUDIO
    TITLE "From CUE"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "Second"
    PERFORMER "Guest"
    REM REPLAYGAIN_TRACK_GAIN -4.26 dB
    INDEX 00 00:00:12
FILE "02. Song.flac" WAVE
    INDEX 01 00:00:00
`
	add("album.cue", []byte(cue))
	require.NoError(t, s.SetSource(b.ID, true))
	ctx := context.Background()
	check := func(title string) {
		t.Helper()
		var report scanReport
		require.NoError(t, s.scanBucket(ctx, b.ID, nil, &report))
		require.Empty(t, report.warnings)
		lib, err := s.Library(ctx)
		require.NoError(t, err)
		require.Len(t, lib.Tracks, 2)
		byID := map[int]Track{}
		for _, track := range lib.Tracks {
			byID[track.FileID] = track
			require.Equal(t, fmt.Sprint(track.FileID), track.ID)
			require.Zero(t, track.Start)
			require.InDelta(t, 0.22, track.End, 0.001)
			play, err := s.Playback(ctx, track.FileID, track.ID)
			require.NoError(t, err)
			require.Equal(t, track, play.Track)
		}
		require.Equal(t, "Tagged", byID[a].Title)
		require.Equal(t, "Album", byID[a].Album)
		require.Equal(t, "A", byID[a].Artist)
		require.Equal(t, title, byID[z].Title)
		require.Equal(t, 2, byID[z].Number)
		require.Equal(t, "Guest", byID[z].Artist)
		require.Equal(t, "Disc", byID[z].Album)
	}
	check("Second")
	check("Second")
	p := previewOne(t, s, fmt.Sprint(z), false)
	require.False(t, p.Cue)
	require.Equal(t, "Second", p.Fallback["title"])
	r := applyEdit(s, p, tagChanges{"title": strTag("Updated")})
	require.Empty(t, r.Error)
	require.Len(t, r.Tracks, 1)
	require.Equal(t, "Guest", r.Tracks[0].Artist)
	check("Updated")
	raw, err := os.ReadFile(filepath.Join(b.Location, "album.cue"))
	require.NoError(t, err)
	require.Equal(t, cue, string(raw))
}

func TestCueMultiFileTimelinesAndMissingFile(t *testing.T) {
	needsTools(t)
	s, b, add := setupMusic(t)
	audio := cueTestFLAC(t, "artist=Artist", "album=Album")
	a, z := add("a.flac", audio), add("z.flac", audio)
	add("disc.cue", []byte(`FILE "a.flac" WAVE
 TRACK 01 AUDIO
 INDEX 01 00:00:00
 TRACK 02 AUDIO
 INDEX 01 00:00:09
FILE "z.flac" WAVE
 TRACK 03 AUDIO
 INDEX 00 00:00:00
 INDEX 01 00:00:02
 TRACK 04 AUDIO
 INDEX 01 00:00:08
FILE "missing.flac" WAVE
 TRACK 05 AUDIO
 INDEX 01 00:00:00`))
	require.NoError(t, s.SetSource(b.ID, true))
	ctx := context.Background()
	startIndexer(t, s)
	waitIndexed(t, s)
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, lib.Warnings, 1)
	require.Contains(t, lib.Warnings[0], "missing.flac")
	require.Len(t, lib.Tracks, 4)
	for i, want := range []struct {
		file       int
		start, end float64
	}{{a, 0, 9.0 / 75}, {a, 9.0 / 75, .22}, {z, 2.0 / 75, 8.0 / 75}, {z, 8.0 / 75, .22}} {
		tr := lib.Tracks[i]
		require.Equal(t, fmt.Sprintf("%d.%d", want.file, i+1), tr.ID)
		require.InDelta(t, want.start, tr.Start, .0001)
		require.InDelta(t, want.end, tr.End, .0001)
	}
	p := previewOne(t, s, lib.Tracks[3].ID, false)
	r := applyEdit(s, p, tagChanges{"title": strTag("Track Four")})
	require.Empty(t, r.Error)
	require.Equal(t, "Track Four", r.Tracks[1].Title)
}

func TestDuplicateCueSameAudioPriorityAndWarning(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	audio := cueTestFLAC(t)

	t.Run("alphabetical order when neither matches stem", func(t *testing.T) {
		s, b, add := setupMusic(t)
		add("Wolf/Album.flac", audio)
		add("Wolf/Album[CN].cue", []byte("PERFORMER \"齐秦\"\nTITLE \"狼的专辑\"\nFILE \"Album.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"狼\"\nINDEX 01 00:00:00\n"))
		add("Wolf/Album[EN].cue", []byte("PERFORMER \"Chyi Chin\"\nTITLE \"Wolf Album\"\nFILE \"Album.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Wolf\"\nINDEX 01 00:00:00\n"))
		require.NoError(t, s.SetSource(b.ID, true))
		var report scanReport
		require.NoError(t, s.scanBucket(ctx, b.ID, nil, &report))
		require.Len(t, report.warnings, 1)
		require.Equal(t, "/Wolf/Album[EN].cue", report.warnings[0].Path)
		require.Contains(t, report.warnings[0].Reason, "Album.flac")
		require.Contains(t, report.warnings[0].Reason, "Album[CN].cue")

		lib, err := s.Library(ctx)
		require.NoError(t, err)
		require.Len(t, lib.Tracks, 1)
		require.Equal(t, "齐秦", lib.Tracks[0].Artist)
		require.Equal(t, "狼的专辑", lib.Tracks[0].Album)
		require.Equal(t, "狼", lib.Tracks[0].Title)
	})

	t.Run("exact stem match wins over earlier alphabetical cue", func(t *testing.T) {
		s, b, add := setupMusic(t)
		add("Disc/CDImage.flac", audio)
		add("Disc/00-alt.cue", []byte("PERFORMER \"Alt\"\nTITLE \"Alt Album\"\nFILE \"CDImage.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Alt Song\"\nINDEX 01 00:00:00\n"))
		add("Disc/CDImage.cue", []byte("PERFORMER \"Primary\"\nTITLE \"Primary Album\"\nFILE \"CDImage.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Primary Song\"\nINDEX 01 00:00:00\n"))
		require.NoError(t, s.SetSource(b.ID, true))
		var report scanReport
		require.NoError(t, s.scanBucket(ctx, b.ID, nil, &report))
		require.Len(t, report.warnings, 1)
		require.Equal(t, "/Disc/00-alt.cue", report.warnings[0].Path)
		require.Contains(t, report.warnings[0].Reason, "CDImage.flac")
		require.Contains(t, report.warnings[0].Reason, "CDImage.cue")

		lib, err := s.Library(ctx)
		require.NoError(t, err)
		require.Len(t, lib.Tracks, 1)
		require.Equal(t, "Primary", lib.Tracks[0].Artist)
		require.Equal(t, "Primary Album", lib.Tracks[0].Album)
		require.Equal(t, "Primary Song", lib.Tracks[0].Title)
	})

	t.Run("distinct audio cues in same folder produce no warning", func(t *testing.T) {
		s, b, add := setupMusic(t)
		add("Double/CD1.flac", audio)
		add("Double/CD2.flac", audio)
		add("Double/CD1.cue", []byte("TITLE \"CD1\"\nFILE \"CD1.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nINDEX 01 00:00:00\n"))
		add("Double/CD2.cue", []byte("TITLE \"CD2\"\nFILE \"CD2.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"Two\"\nINDEX 01 00:00:00\n"))
		require.NoError(t, s.SetSource(b.ID, true))
		var report scanReport
		require.NoError(t, s.scanBucket(ctx, b.ID, nil, &report))
		require.Empty(t, report.warnings)

		lib, err := s.Library(ctx)
		require.NoError(t, err)
		require.Len(t, lib.Tracks, 2)
	})
}
