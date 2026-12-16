package executable

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func toolFile(t *testing.T, dir, name string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, filename(name))
	require.NoError(t, os.WriteFile(path, nil, 0o700))
	return path
}

func TestServerLookup(t *testing.T) {
	dir := t.TempDir()
	for _, name := range mediaTools() {
		t.Setenv(variable(name), "")
	}
	t.Setenv("PATH", dir)
	bin := filepath.Join(dir, "binary")
	require.NoError(t, AddLocalTools(bin))
	require.Empty(t, Find("ffmpeg"))
	system := toolFile(t, dir, "ffmpeg")
	require.Equal(t, system, Find("ffmpeg"))
	local := toolFile(t, filepath.Join(bin, "tools"), "ffmpeg")
	custom := toolFile(t, dir, "custom-probe")
	t.Setenv("FFPROBE_PATH", custom)
	toolFile(t, bin, "ffprobe")
	require.NoError(t, AddLocalTools(bin))
	require.Equal(t, local, Find("ffmpeg"))
	require.Equal(t, custom, Command("ffprobe", "-version").Path)
	require.Equal(t, dir, os.Getenv("PATH"))
}

func TestDesktopToolsIgnoreOverrides(t *testing.T) {
	app := t.TempDir()
	bin := filepath.Join(app, "media", "bin")
	want := map[string]string{}
	for _, name := range mediaTools() {
		t.Setenv(variable(name), "unavailable")
		dir := bin
		if runtime.GOOS != "windows" && name == "vips" {
			dir = app
		}
		want[name] = toolFile(t, dir, name)
	}
	require.NoError(t, UseBundled(bin, app))
	for name, path := range want {
		require.Equal(t, path, Find(name))
		require.Equal(t, path, Command(name).Path)
	}
	require.NoError(t, os.Remove(want["ffmpeg"]))
	require.Error(t, UseBundled(bin, app))
}

func TestOptionalBundledTools(t *testing.T) {
	app := t.TempDir()
	bin := filepath.Join(app, "media", "bin")
	for _, name := range mediaTools() {
		t.Setenv(variable(name), "")
	}
	customFFmpeg := toolFile(t, t.TempDir(), "ffmpeg")
	t.Setenv("FFMPEG_PATH", customFFmpeg)
	toolFile(t, bin, "ffmpeg")
	vipsDir := bin
	if runtime.GOOS != "windows" {
		vipsDir = app
	}
	bundledVips := toolFile(t, vipsDir, "vips")

	require.NoError(t, UseOptionalBundled(bin, app))
	require.Equal(t, customFFmpeg, Find("ffmpeg"))
	require.Equal(t, bundledVips, Find("vips"))
	require.Empty(t, os.Getenv("FFPROBE_PATH"))
}
