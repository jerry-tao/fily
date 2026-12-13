package video

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Generate small inputs with the same FFmpeg binary that the service uses.
func generateMedia(t *testing.T, service *Service, name string, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	cmd := exec.Command(service.config.FFMpegPath, "-nostdin", "-loglevel", "error")
	cmd.Args = append(cmd.Args, args...)
	cmd.Args = append(cmd.Args, path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate %s: %v\n%s", name, err, output)
	}
	return path
}

func testVideo(t *testing.T, service *Service) string {
	t.Helper()
	// Span the default six-second HLS segment and include regular keyframes.
	return generateMedia(t, service, "pattern.flv",
		"-f", "lavfi", "-i", "testsrc2=size=768x320:rate=10:duration=8",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=8",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-c:a", "aac")
}

func TestServicePreservesSharedTempDirectory(t *testing.T) {
	root := t.TempDir()
	keep := filepath.Join(root, "unrelated.txt")
	require.NoError(t, os.WriteFile(keep, []byte("keep"), 0o600))
	service, err := NewService(ContextConfig{Format: FormatMP4, TmpPath: root})
	require.NoError(t, err)
	require.FileExists(t, keep)
	video := testVideo(t, service)
	first, err := service.CreateContext(video, nil)
	require.NoError(t, err)
	second, err := service.CreateContext(video, nil)
	require.NoError(t, err)
	require.NotEqual(t, first.contextConfig.TmpPath, second.contextConfig.TmpPath)
	require.NoError(t, first.Close())
	require.NoDirExists(t, first.contextConfig.TmpPath)
	require.DirExists(t, second.contextConfig.TmpPath)
	require.NoError(t, service.Stop())
	require.NoDirExists(t, second.contextConfig.TmpPath)
	require.FileExists(t, keep)
}

// This test requires ffmpeg and ffprobe to be installed on the system.
func TestNewServiceReturnsServiceInstance(t *testing.T) {

	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	assert.NoError(t, err)
	assert.NotNil(t, service)
	assert.NoError(t, service.Stop())
}

func TestCreateContextReturnsContextInstance(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	context, err := service.CreateContext(testVideo(t, service), nil)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if context == nil {
		t.Error("expected context instance, got nil")
	}

	content, err := context.Content()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if content == nil {
		t.Error("expected content instance, got nil")
	}
	assert.NoError(t, service.Stop())
}

func TestCreateContextMP4(t *testing.T) {
	config := ContextConfig{
		Format:  FormatMP4,
		HWAccel: HWAccelAuto,
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	context, err := service.CreateContext(testVideo(t, service), nil)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if context == nil {
		t.Error("expected context instance, got nil")
	}

	content, err := context.Content()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if content == nil {
		t.Error("expected content instance, got nil")
	}
	defer content.Close()
	buf := &bytes.Buffer{}
	_, err = io.Copy(buf, content)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if buf.Len() == 0 {
		t.Error("expected content to be written, got empty")
	}
	assert.NoError(t, context.Close())
	assert.NoError(t, service.Stop())
}

func TestCreateContextHLS(t *testing.T) {
	config := ContextConfig{
		Format:  FormatHLS,
		HWAccel: HWAccelAuto,
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	context, err := service.CreateContext(testVideo(t, service), nil)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if context == nil {
		t.Error("expected context instance, got nil")
	}
	assert.Equal(t, "application/x-mpegURL", context.MimeType())
	content, err := context.Content()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if content == nil {
		t.Error("expected content instance, got nil")
	}

	defer content.Close()
	buf := &bytes.Buffer{}
	_, err = io.Copy(buf, content)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if buf.Len() == 0 {
		t.Error("expected content to be written, got empty")
	}

	stream := context.Stream("Origin")
	if stream == nil {
		t.Error("expected stream instance, got nil")
	}
	ch, err := stream.Chunk(0, 0)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	second, err := stream.Chunk(0, 0)
	require.NoError(t, err)
	chunkBuf := &bytes.Buffer{}
	_, err = io.Copy(chunkBuf, ch)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if chunkBuf.Len() == 0 {
		t.Error("expected chunk to be written, got empty")
	}
	same, err := io.ReadAll(second)
	require.NoError(t, err)
	require.NoError(t, second.Close())
	require.NoError(t, ch.Close())
	require.Equal(t, chunkBuf.Bytes(), same)
	assert.NoError(t, context.Close())
	assert.NoError(t, service.Stop())
}

func TestCreateContextHLSWithIdle(t *testing.T) {
	config := ContextConfig{
		Format:      FormatHLS,
		HWAccel:     HWAccelAuto,
		IdleTimeout: 2, // TODO default value does not work
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	context, err := service.CreateContext(testVideo(t, service), &config)
	assert.NoError(t, err)
	assert.NotNil(t, context)
	time.Sleep(time.Second * 5)
	assert.Equal(t, ErrIdleTimeout, context.Close())
	// TODO close service will have error
}

func TestMultiStreamMP4CreatesMultipleStreams(t *testing.T) {
	config := ContextConfig{
		Format:  FormatMP4,
		HWAccel: HWAccelAuto,
		StreamSpec: []StreamSpec{
			Origin,
			{
				Name:  "Force",
				Force: true,
			},
		},
	}
	service, err := NewService(config)
	assert.NoError(t, err)

	context, err := service.CreateContext(testVideo(t, service), nil)
	assert.NoError(t, err)
	assert.NotNil(t, context)

	content, err := context.Content()
	assert.NoError(t, err)
	assert.NotNil(t, content)

	assert.Equal(t, context.MimeType(), "video/mp4")

	stream1 := context.Stream("Origin")
	assert.NotNil(t, stream1)
	stream2 := context.Stream("Force")
	assert.NotNil(t, stream2)
	assert.NoError(t, context.Close())
	assert.NoError(t, service.Stop())
}

func TestMultiStreamHLSCreatesMultipleStreams(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		StreamSpec: []StreamSpec{
			Origin,
			{
				Name:  "Force",
				Force: true,
			},
		},
	}
	service, err := NewService(config)
	assert.NoError(t, err)

	context, err := service.CreateContext(testVideo(t, service), nil)
	assert.NoError(t, err)
	assert.NotNil(t, context)
	content, err := context.Content()
	assert.NoError(t, err)
	assert.NotNil(t, content)
	stream1 := context.Stream("Origin")
	assert.NotNil(t, stream1)
	stream2 := context.Stream("Force")
	assert.NotNil(t, stream2)
	assert.NoError(t, context.Close())
	assert.NoError(t, service.Stop())
}

func TestCreateContextReturnsErrorForInvalidPath(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	context, err := service.CreateContext("/invalid/path/to/video.mp4", nil)
	if err == nil {
		t.Error("expected error for invalid path, got nil")
	}
	if context != nil {
		t.Error("expected nil context, got instance")
	}
	assert.NoError(t, service.Stop())
}

func TestCreateContextReturnsErrorForNonMediaFile(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}
	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	path := filepath.Join(t.TempDir(), "not-media.txt")
	require.NoError(t, os.WriteFile(path, []byte("not a media file"), 0o600))
	_, err = service.Probe(path)
	require.Error(t, err)
	assert.NoError(t, service.Stop())
}

func TestProbeReturnsProbeInfo(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	probeInfo, err := service.Probe(testVideo(t, service))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if probeInfo == nil {
		t.Error("expected probe info, got nil")
	}
	if probeInfo.Format != "flv" {
		t.Errorf("expected format flv, got %s", probeInfo.Format)
	}
	assert.NoError(t, service.Stop())
}

func TestProbeReturnsErrorForInvalidPath(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	_, err = service.Probe("/invalid/path/to/video.mp4")
	if err == nil {
		t.Error("expected error for invalid path, got nil")
	}
	assert.NoError(t, service.Stop())
}

func TestProbeReturnsErrorForNoVideo(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	audio := generateMedia(t, service, "tone.mp3", "-f", "lavfi", "-i", "sine=duration=0.25")
	_, err = service.Probe(audio)
	if !errors.Is(err, ErrNoVideoFound) {
		t.Errorf("expected ErrNoVideoFound, got %v", err)
	}
	assert.NoError(t, service.Stop())
}

func TestProbeParsesVideoStreamInfo(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	probeInfo, err := service.Probe(testVideo(t, service))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if probeInfo.VideoCodec != "h264" {
		t.Error("expected video codec, got empty")
	}
	if probeInfo.Width != 768 || probeInfo.Height != 320 {
		t.Error("expected non-zero width and height")
	}
	assert.NoError(t, service.Stop())
}

func TestProbeParsesAudioStreamInfo(t *testing.T) {
	config := ContextConfig{
		Format:        FormatHLS,
		ChunkDuration: 10,
		MaxBuffer:     100,
		MinBuffer:     10,
		HWAccel:       HWAccelAuto,
	}

	service, err := NewService(config)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	probeInfo, err := service.Probe(testVideo(t, service))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if probeInfo.AudioCodec != "aac" {
		t.Error("expected audio codec, got empty")
	}
	assert.NoError(t, service.Stop())
}
