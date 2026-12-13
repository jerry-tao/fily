package music

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestMusicSourceChanges(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	for _, scenario := range []string{"rename", "legacy", "cached"} {
		t.Run(scenario, func(t *testing.T) {
			s, b, add := setupMusic(t)
			var id int
			if scenario == "cached" {
				for _, hz := range []int{440, 880} {
					p := filepath.Join(t.TempDir(), "note.wav")
					require.NoError(t, exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=1", hz), p).Run())
					data, e := os.ReadFile(p)
					require.NoError(t, e)
					if hz == 440 {
						id = add("note.wav", data)
						require.NoError(t, s.SetSource(b.ID, true))
						startIndexer(t, s)
						waitIndexed(t, s)
					} else {
						orig, e := s.file(id)
						require.NoError(t, e)
						require.EqualValues(t, orig.info.Size(), len(data))
						require.NoError(t, os.WriteFile(orig.path, data, 0600))
						require.NoError(t, os.Chtimes(orig.path, orig.info.ModTime(), orig.info.ModTime()))
						s.BucketChanged(b.ID, []string{"/note.wav"}, fs.PathChanges{"note.wav": false})
						waitIndexed(t, s)
					}
					playback, e := s.Playback(ctx, id, "")
					require.NoError(t, e)
					_, e = s.Prepare(ctx, id, playback.Version, "flac")
					require.NoError(t, e)
					f, e := s.file(id)
					require.NoError(t, e)
					require.Equal(t, checksumPCM(t, f.path), checksumPCM(t, s.cache.name(f, "flac")))
				}
				return
			}
			ape := silentAPE()
			id = add("first.ape", ape)
			add("first.cue", []byte("FILE \"first.ape\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00"))
			require.NoError(t, s.SetSource(b.ID, true))
			startIndexer(t, s)
			waitIndexed(t, s)
			if scenario == "legacy" {
				prev, e := s.store.Record(id)
				require.NoError(t, e)
				var m record
				require.NoError(t, json.Unmarshal(prev.Metadata, &m))
				require.True(t, m.Tracks[0].GeneratedTitle)
				m.Tracks[0].GeneratedTitle = false
				d, e := json.Marshal(m)
				require.NoError(t, e)
				r, e := s.database.GetFileByID(id)
				require.NoError(t, e)
				// Reproduce the previous release's stamp as well as its metadata.
				cue, err := os.ReadFile(filepath.Join(b.Location, "first.cue"))
				require.NoError(t, err)
				legacyStamp := digest(m.SourceVersion + digest(string(cue)) + m.CoverPath + m.LyricsPath)
				require.NoError(t, s.store.Index(r, legacyStamp, d))
				require.NoError(t, s.QueueScan())
				waitIndexed(t, s)
				lib, e := s.Library(ctx)
				require.NoError(t, e)
				require.True(t, lib.Tracks[0].GeneratedTitle)
			} else {
				b.Name = "NewName"
				require.NoError(t, s.database.UpdateBucket(b))
				add("second.ape", ape)
				add("second.cue", []byte("FILE \"second.ape\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00"))
				require.NoError(t, s.QueueScan())
				waitIndexed(t, s)
				lib, e := s.Library(ctx)
				require.NoError(t, e)
				require.Len(t, lib.Tracks, 2)
				require.Equal(t, lib.Tracks[0].Group, lib.Tracks[1].Group)
			}
		})
	}
}

func TestNestedFolderCover(t *testing.T) {
	needsTools(t)
	data := silentAPE()
	var art bytes.Buffer
	require.NoError(t, jpeg.Encode(&art, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	for _, name := range []string{"cover.jpg", "folder.jpg"} {
		t.Run(name, func(t *testing.T) {
			s, _, add := setupMusic(t)
			id := add("Music/Album/audio.ape", data)
			add("Music/Album/"+name, art.Bytes())
			w := httptest.NewRecorder()
			require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
			require.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
			require.Equal(t, art.Bytes(), w.Body.Bytes())
		})
	}
}
