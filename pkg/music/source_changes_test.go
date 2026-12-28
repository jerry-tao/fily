package music

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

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
	var jpgArt, pngArt bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpgArt, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	require.NoError(t, png.Encode(&pngArt, image.NewGray(image.Rect(0, 0, 8, 8))))
	cases := []struct {
		name, mime string
		art        []byte
	}{
		{"cover.jpg", "image/jpeg", jpgArt.Bytes()},
		{"cover.png", "image/png", pngArt.Bytes()},
		{"folder.jpg", "image/jpeg", jpgArt.Bytes()},
		{"folder.png", "image/png", pngArt.Bytes()},
		{"Cover.PNG", "image/png", pngArt.Bytes()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, b, add := setupMusic(t)
			id := add("Music/Album/audio.ape", data)
			add("Music/Album/"+tc.name, tc.art)
			require.NoError(t, s.SetSource(b.ID, true))
			var report scanReport
			require.NoError(t, s.scanBucket(context.Background(), b.ID, nil, &report))
			lib, err := s.Library(context.Background())
			require.NoError(t, err)
			require.Len(t, lib.Tracks, 1)
			require.True(t, lib.Tracks[0].Cover)
			w := httptest.NewRecorder()
			require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
			require.Equal(t, tc.mime, w.Header().Get("Content-Type"))
			require.Equal(t, tc.art, w.Body.Bytes())
		})
	}
}

func TestEmbeddedCoverPriorityOverCoverPNG(t *testing.T) {
	needsTools(t)
	tmp := t.TempDir()
	// Create a distinct red embedded image and a blue external cover.png.
	redImg := image.NewRGBA(image.Rect(0, 0, 16, 16))
	blueImg := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			redImg.Set(x, y, color.RGBA{R: 240, G: 20, B: 20, A: 255})
			blueImg.Set(x, y, color.RGBA{R: 20, G: 20, B: 240, A: 255})
		}
	}
	var embeddedArt, externalPNG bytes.Buffer
	require.NoError(t, jpeg.Encode(&embeddedArt, redImg, &jpeg.Options{Quality: 95}))
	require.NoError(t, png.Encode(&externalPNG, blueImg))
	picPath := filepath.Join(tmp, "embedded.jpg")
	require.NoError(t, os.WriteFile(picPath, embeddedArt.Bytes(), 0600))
	audioPath := filepath.Join(tmp, "tagged.mp3")
	out, err := exec.Command(
		"ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.3",
		"-i", picPath,
		"-map", "0:a", "-map", "1:v",
		"-c:a", "libmp3lame", "-c:v", "mjpeg",
		"-disposition:v", "attached_pic",
		audioPath,
	).CombinedOutput()
	require.NoError(t, err, string(out))
	audioBytes, err := os.ReadFile(audioPath)
	require.NoError(t, err)

	s, b, add := setupMusic(t)
	id := add("Album/tagged.mp3", audioBytes)
	add("Album/cover.png", externalPNG.Bytes())
	require.NoError(t, s.SetSource(b.ID, true))
	var report scanReport
	require.NoError(t, s.scanBucket(context.Background(), b.ID, nil, &report))
	lib, err := s.Library(context.Background())
	require.NoError(t, err)
	require.Len(t, lib.Tracks, 1)
	require.True(t, lib.Tracks[0].Cover)

	w := httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
	require.NotEqual(t, externalPNG.Bytes(), w.Body.Bytes())
	got, err := jpeg.Decode(bytes.NewReader(w.Body.Bytes()))
	require.NoError(t, err)
	r, _, bl, _ := got.At(8, 8).RGBA()
	require.Greater(t, r, bl, "expected embedded red cover to take precedence over external blue cover.png")
}

func TestCoverPNGIncrementalScanAndPriority(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, b, add := setupMusic(t)
	id := add("Album/track.ape", silentAPE())
	require.NoError(t, s.SetSource(b.ID, true))
	startIndexer(t, s)
	waitIndexed(t, s)
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, lib.Tracks, 1)
	require.False(t, lib.Tracks[0].Cover)

	var folderPNG, coverPNG bytes.Buffer
	require.NoError(t, png.Encode(&folderPNG, image.NewGray(image.Rect(0, 0, 8, 8))))
	require.NoError(t, png.Encode(&coverPNG, image.NewRGBA(image.Rect(0, 0, 8, 8))))

	add("Album/folder.png", folderPNG.Bytes())
	s.BucketChanged(b.ID, []string{"/Album/folder.png"}, fs.PathChanges{"Album/folder.png": false})
	waitIndexed(t, s)
	lib, err = s.Library(ctx)
	require.NoError(t, err)
	require.True(t, lib.Tracks[0].Cover)
	w := httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, "image/png", w.Header().Get("Content-Type"))
	require.Equal(t, folderPNG.Bytes(), w.Body.Bytes())

	// cover.png takes priority over folder.png
	add("Album/cover.png", coverPNG.Bytes())
	s.BucketChanged(b.ID, []string{"/Album/cover.png"}, fs.PathChanges{"Album/cover.png": false})
	waitIndexed(t, s)
	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, "image/png", w.Header().Get("Content-Type"))
	require.Equal(t, coverPNG.Bytes(), w.Body.Bytes())
}

func TestCoverCacheServesListAndDetailRefreshes(t *testing.T) {
	needsTools(t)
	red := image.NewRGBA(image.Rect(0, 0, 16, 16))
	blue := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			red.Set(x, y, color.RGBA{R: 240, G: 20, B: 20, A: 255})
			blue.Set(x, y, color.RGBA{R: 20, G: 20, B: 240, A: 255})
		}
	}
	var redArt, blueArt bytes.Buffer
	require.NoError(t, jpeg.Encode(&redArt, red, &jpeg.Options{Quality: 90}))
	require.NoError(t, jpeg.Encode(&blueArt, blue, &jpeg.Options{Quality: 90}))

	s, b, add := setupMusic(t)
	id := add("Album/track.ape", silentAPE())
	coverPath := filepath.Join(b.Location, "Album", "cover.jpg")
	add("Album/cover.jpg", redArt.Bytes())
	require.NoError(t, s.SetSource(b.ID, true))
	var report scanReport
	require.NoError(t, s.scanBucket(context.Background(), b.ID, nil, &report))

	cached, err := s.store.CoverCache(id)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(s.cache.dir, cached.CacheKey+".media")))
	w := httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, redArt.Bytes(), w.Body.Bytes())

	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, redArt.Bytes(), w.Body.Bytes())

	require.NoError(t, os.Remove(coverPath))
	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, redArt.Bytes(), w.Body.Bytes())

	require.NoError(t, os.WriteFile(coverPath, blueArt.Bytes(), 0600))
	next := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(coverPath, next, next))
	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, redArt.Bytes(), w.Body.Bytes(), "list requests must not probe the source")

	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/?refresh=1", nil), id))
	require.Equal(t, blueArt.Bytes(), w.Body.Bytes())

	w = httptest.NewRecorder()
	require.NoError(t, s.Cover(w, httptest.NewRequest("GET", "/", nil), id))
	require.Equal(t, blueArt.Bytes(), w.Body.Bytes())
}
