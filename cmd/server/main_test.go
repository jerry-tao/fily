package main

import (
	"context"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommandLine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := filepath.Join(t.TempDir(), "unused")
	for _, arg := range []string{"version", "--version", "--help"} {
		require.NoError(t, run(ctx, []string{"--path", root, arg}))
	}
	for _, arg := range []string{"--unknown", "--listen=", "--path=", "invalid"} {
		require.Error(t, run(ctx, []string{"--path", root, arg}))
	}
	require.Error(t, run(ctx, []string{"--path", root, "--web", filepath.Join(t.TempDir(), "missing")}))
	require.NoDirExists(t, root)
}

func TestResolveWorkspace(t *testing.T) {
	app := t.TempDir()
	exe := filepath.Join(app, "fily")

	spa, err := resolveWorkspace("", exe)
	require.NoError(t, err)
	require.Nil(t, spa)

	dist := filepath.Join(app, "dist")
	require.NoError(t, os.MkdirAll(dist, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>ok</html>"), 0o644))

	// Auto-detects dist/ beside executable.
	spa, err = resolveWorkspace("", exe)
	require.NoError(t, err)
	require.NotNil(t, spa)
	sub, err := iofs.Sub(spa, "dist")
	require.NoError(t, err)
	data, err := iofs.ReadFile(sub, "index.html")
	require.NoError(t, err)
	require.Equal(t, "<html>ok</html>", string(data))

	// Accepts explicit --web pointing directly at the exported directory.
	spa, err = resolveWorkspace(dist, "")
	require.NoError(t, err)
	sub, err = iofs.Sub(spa, "dist")
	require.NoError(t, err)
	data, err = iofs.ReadFile(sub, "index.html")
	require.NoError(t, err)
	require.Equal(t, "<html>ok</html>", string(data))

	// Accepts explicit --web pointing at a parent directory containing dist/.
	spa, err = resolveWorkspace(app, "")
	require.NoError(t, err)
	sub, err = iofs.Sub(spa, "dist")
	require.NoError(t, err)
	data, err = iofs.ReadFile(sub, "index.html")
	require.NoError(t, err)
	require.Equal(t, "<html>ok</html>", string(data))
}

func TestPrepareBundledMedia(t *testing.T) {
	app := t.TempDir()
	exe := filepath.Join(app, "fily")
	mediaBin := filepath.Join(app, "media", "bin")
	require.NoError(t, os.MkdirAll(mediaBin, 0o755))
	ext := ""
	vipsDir := app
	if runtime.GOOS == "windows" {
		ext = ".exe"
		vipsDir = mediaBin
	}
	vipsPath := filepath.Join(vipsDir, "vips"+ext)
	ffmpegPath := filepath.Join(mediaBin, "ffmpeg"+ext)
	require.NoError(t, os.WriteFile(vipsPath, nil, 0o755))
	require.NoError(t, os.WriteFile(ffmpegPath, nil, 0o755))

	t.Setenv("VIPSHOME", "")
	t.Setenv("VIPS_PATH", "")
	t.Setenv("FFMPEG_PATH", "")
	t.Setenv("FFPROBE_PATH", "")
	t.Setenv("PATH", "/usr/bin:/bin")

	require.NoError(t, prepareBundledMedia(exe))
	require.Equal(t, filepath.Join(app, "media"), os.Getenv("VIPSHOME"))
	require.Equal(t, vipsPath, os.Getenv("VIPS_PATH"))
	require.Equal(t, ffmpegPath, os.Getenv("FFMPEG_PATH"))
	require.Empty(t, os.Getenv("FFPROBE_PATH"))
}
