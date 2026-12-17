package music

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func synthAudio(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	full := append([]string{"-v", "error"}, args...)
	full = append(full, out)
	cmd := exec.Command("ffmpeg", full...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v failed: %v\n%s", full, err, output)
	}
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	return data
}

func TestStreamAudioWriteThroughAndCacheHit(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, _, add := setupMusic(t)

	// Synthesize an ALAC .m4a (24-bit / 48kHz / stereo), matching real-world ALAC->FLAC streaming.
	alac := synthAudio(t, "boy.m4a",
		"-f", "lavfi", "-i", "aevalsrc=0.2*sin(440*2*PI*t)|0.2*sin(660*2*PI*t):s=48000:d=1.2",
		"-c:a", "alac", "-sample_fmt", "s32p", "-f", "ipod",
	)
	id := add("Adele/12 I Found A Boy.m4a", alac)

	p, err := s.Playback(ctx, id, "")
	require.NoError(t, err)
	require.Equal(t, "alac", p.Audio.Codec)
	flacIdx := slices.IndexFunc(p.Options, func(o Option) bool { return o.Mode == "flac" })
	require.GreaterOrEqual(t, flacIdx, 0)
	require.Equal(t, p.Audio.Bits, p.Options[flacIdx].Bits)
	require.False(t, p.Options[flacIdx].Cached)

	// HEAD on uncached stream must not invoke FFmpeg or write cache.
	headW := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(headW, httptest.NewRequest(http.MethodHead, "/", nil), id, p.Version, "flac", 0, 0, false))
	require.Equal(t, http.StatusOK, headW.Code)
	require.Equal(t, "audio/flac", headW.Header().Get("Content-Type"))
	require.Equal(t, "none", headW.Header().Get("Accept-Ranges"))
	require.Equal(t, "1", headW.Header().Get("X-Fily-Stream"))
	require.Empty(t, headW.Body.Bytes())

	// First GET streams live and writes through to cache.
	w := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(w, httptest.NewRequest(http.MethodGet, "/", nil), id, p.Version, "flac", 0, 0, false))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "audio/flac", w.Header().Get("Content-Type"))
	require.Equal(t, "none", w.Header().Get("Accept-Ranges"))
	require.Equal(t, "1", w.Header().Get("X-Fily-Stream"))
	require.NotEmpty(t, w.Body.Bytes())

	streamedPath := filepath.Join(t.TempDir(), "streamed.flac")
	require.NoError(t, os.WriteFile(streamedPath, w.Body.Bytes(), 0600))
	f, err := s.file(id)
	require.NoError(t, err)
	require.Equal(t, checksumPCM(t, f.path), checksumPCM(t, streamedPath))

	// Playback now reports cached=true, and the on-disk cache has full seekable duration.
	p2, err := s.Playback(ctx, id, "")
	require.NoError(t, err)
	require.True(t, p2.Options[flacIdx].Cached)
	cachedPath := s.cache.name(f, "flac")
	cachedMeta, err := probe(ctx, cachedPath)
	require.NoError(t, err)
	require.InDelta(t, 1.2, cachedMeta.Duration, 0.1)
	require.Equal(t, checksumPCM(t, f.path), checksumPCM(t, cachedPath))

	// Second GET serves from cache with HTTP 206 Partial Content.
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.Header.Set("Range", "bytes=0-31")
	w2 := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(w2, r2, id, p.Version, "flac", 0, 0, false))
	require.Equal(t, http.StatusPartialContent, w2.Code)
	require.Empty(t, w2.Header().Get("X-Fily-Stream"))
	require.Equal(t, 32, w2.Body.Len())
	require.Contains(t, w2.Header().Get("Content-Range"), "bytes 0-31/")
}

func TestStreamAudioCUESliceAndMidTrackSeek(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, _, add := setupMusic(t)

	wav := synthAudio(t, "album.wav",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=3",
		"-c:a", "pcm_s16le", "-f", "wav",
	)
	id := add("Album/disc.wav", wav)

	p, err := s.Playback(ctx, id, "")
	require.NoError(t, err)

	// Stream only Track 2 (1.5s .. 3.0s) without transcoding the whole file.
	w := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(w, httptest.NewRequest(http.MethodGet, "/", nil), id, p.Version, "flac", 1.5, 3.0, false))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "1", w.Header().Get("X-Fily-Stream"))

	f, err := s.file(id)
	require.NoError(t, err)
	sliceCache := s.cache.nameRange(f, "flac", 1.5, 3.0, p.Audio.Duration)
	require.NotEqual(t, s.cache.name(f, "flac"), sliceCache)
	require.FileExists(t, sliceCache)
	require.NoFileExists(t, s.cache.name(f, "flac"))

	sliceMeta, err := probe(ctx, sliceCache)
	require.NoError(t, err)
	require.InDelta(t, 1.5, sliceMeta.Duration, 0.1)

	// Mid-track seek (seek=true) streams from 2.2s..3.0s and does NOT write a cache entry.
	wSeek := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(wSeek, httptest.NewRequest(http.MethodGet, "/", nil), id, p.Version, "flac", 2.2, 3.0, true))
	require.Equal(t, http.StatusOK, wSeek.Code)
	require.Equal(t, "1", wSeek.Header().Get("X-Fily-Stream"))
	seekFile := filepath.Join(t.TempDir(), "seek.flac")
	require.NoError(t, os.WriteFile(seekFile, wSeek.Body.Bytes(), 0600))
	require.NotEmpty(t, checksumPCM(t, seekFile))

	entries, err := os.ReadDir(s.cache.dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "seek must not create extra cache files")
}

func TestStreamAudioAllModes(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, _, add := setupMusic(t)

	wav := synthAudio(t, "tone.wav",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1",
		"-c:a", "pcm_s16le", "-f", "wav",
	)
	wavID := add("tone.wav", wav)
	wp, err := s.Playback(ctx, wavID, "")
	require.NoError(t, err)

	for _, tc := range []struct {
		mode string
		mime string
	}{
		{"aac", "audio/mp4"},
		{"mp3", "audio/mpeg"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			w := httptest.NewRecorder()
			require.NoError(t, s.ServeAudioRange(w, httptest.NewRequest(http.MethodGet, "/", nil), wavID, wp.Version, tc.mode, 0, 0, false))
			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, tc.mime, w.Header().Get("Content-Type"))
			require.Equal(t, "1", w.Header().Get("X-Fily-Stream"))
			require.NotEmpty(t, w.Body.Bytes())

			streamOut := filepath.Join(t.TempDir(), "out."+tc.mode)
			require.NoError(t, os.WriteFile(streamOut, w.Body.Bytes(), 0600))
			require.NotEmpty(t, checksumPCM(t, streamOut))

			f, err := s.file(wavID)
			require.NoError(t, err)
			cached, err := probe(ctx, s.cache.name(f, tc.mode))
			require.NoError(t, err)
			require.InDelta(t, 1.0, cached.Duration, 0.15)
		})
	}

	// Container remux copy mode (.mka containing AAC -> fMP4 pipe + faststart cache)
	mka := synthAudio(t, "voice.mka",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1",
		"-c:a", "aac", "-f", "matroska",
	)
	mkaID := add("voice.mka", mka)
	mp, err := s.Playback(ctx, mkaID, "")
	require.NoError(t, err)

	w := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(w, httptest.NewRequest(http.MethodGet, "/", nil), mkaID, mp.Version, "copy", 0, 0, false))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "audio/mp4", w.Header().Get("Content-Type"))
	require.Equal(t, "1", w.Header().Get("X-Fily-Stream"))

	f, err := s.file(mkaID)
	require.NoError(t, err)
	cached, err := probe(ctx, s.cache.name(f, "copy"))
	require.NoError(t, err)
	require.Equal(t, "aac", cached.Codec)
	require.InDelta(t, 1.0, cached.Duration, 0.15)
}

func TestStreamAudioOverBudgetStillStreams(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, _, add := setupMusic(t)
	s.cache.budget = 16 // smaller than any audio file

	wav := synthAudio(t, "big.wav",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=0.5",
		"-c:a", "pcm_s16le", "-f", "wav",
	)
	id := add("big.wav", wav)
	p, err := s.Playback(ctx, id, "")
	require.NoError(t, err)

	w := httptest.NewRecorder()
	require.NoError(t, s.ServeAudioRange(w, httptest.NewRequest(http.MethodGet, "/", nil), id, p.Version, "flac", 0, 0, false))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "1", w.Header().Get("X-Fily-Stream"))

	out := filepath.Join(t.TempDir(), "stream.flac")
	require.NoError(t, os.WriteFile(out, w.Body.Bytes(), 0600))
	f, err := s.file(id)
	require.NoError(t, err)
	require.Equal(t, checksumPCM(t, f.path), checksumPCM(t, out))

	entries, _ := os.ReadDir(s.cache.dir)
	require.Empty(t, entries)
}

func TestStreamAudioCancelledLeavesNoPartialCache(t *testing.T) {
	needsTools(t)
	s, _, add := setupMusic(t)

	wav := synthAudio(t, "cancel.wav",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1",
		"-c:a", "pcm_s16le", "-f", "wav",
	)
	id := add("cancel.wav", wav)
	p, err := s.Playback(context.Background(), id, "")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	require.Error(t, s.ServeAudioRange(w, req, id, p.Version, "flac", 0, 0, false))

	entries, _ := os.ReadDir(s.cache.dir)
	require.Empty(t, entries)
}

func TestVerifyFLACHeader(t *testing.T) {
	makeHeader := func(rate, channels, bits int) []byte {
		h := make([]byte, 42)
		copy(h[:4], "fLaC")
		h[4] = 0x80 // last block, type 0 (STREAMINFO)
		h[7] = 34
		h[18] = byte(rate >> 12)
		h[19] = byte(rate >> 4)
		h[20] = byte((rate&0x0f)<<4) | byte(((channels-1)&0x07)<<1) | byte(((bits-1)>>4)&0x01)
		h[21] = byte(((bits - 1) & 0x0f) << 4)
		return h
	}

	for _, tc := range []struct{ rate, ch, bits int }{
		{44100, 2, 16},
		{96000, 2, 24},
		{192000, 6, 32},
	} {
		m := metadata{Audio: Audio{Rate: tc.rate, Channels: tc.ch, Bits: tc.bits}}
		require.NoError(t, verifyFLACHeader(makeHeader(tc.rate, tc.ch, tc.bits), m), fmt.Sprintf("%+v", tc))
		require.ErrorIs(t, verifyFLACHeader(makeHeader(tc.rate, tc.ch, tc.bits), metadata{Audio: Audio{Rate: tc.rate, Channels: tc.ch, Bits: 8}}), ErrRepresentation)
	}
	require.ErrorIs(t, verifyFLACHeader([]byte("short"), metadata{}), ErrRepresentation)
}

func TestPrepareRangeSliceAndFaststartRangeServe(t *testing.T) {
	needsTools(t)
	ctx := context.Background()
	s, _, add := setupMusic(t)

	wav := synthAudio(t, "album.wav",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=3",
		"-c:a", "pcm_s16le", "-f", "wav",
	)
	id := add("Album/disc.wav", wav)

	p, err := s.Playback(ctx, id, "")
	require.NoError(t, err)

	// Prepare only a CUE track slice (1.0s..2.5s) as AAC (faststart MP4) and FLAC.
	for _, tc := range []struct {
		mode string
		mime string
	}{
		{"flac", "audio/flac"},
		{"aac", "audio/mp4"},
		{"mp3", "audio/mpeg"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			audio, err := s.PrepareRange(ctx, id, p.Version, tc.mode, 1.0, 2.5)
			require.NoError(t, err)
			require.InDelta(t, 1.5, audio.Duration, 0.15)

			// Subsequent Range request must hit cache with 206 Partial Content (seekable).
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Range", "bytes=0-31")
			w := httptest.NewRecorder()
			require.NoError(t, s.ServeAudioRange(w, req, id, p.Version, tc.mode, 1.0, 2.5, false))
			require.Equal(t, http.StatusPartialContent, w.Code)
			require.Equal(t, tc.mime, w.Header().Get("Content-Type"))
			require.Empty(t, w.Header().Get("X-Fily-Stream"))
			require.Equal(t, 32, w.Body.Len())
			require.Contains(t, w.Header().Get("Content-Range"), "bytes 0-31/")

			// Whole-file cache must NOT have been created by a slice prepare.
			f, err := s.file(id)
			require.NoError(t, err)
			require.NoFileExists(t, s.cache.name(f, tc.mode))
		})
	}
}
