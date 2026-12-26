// Package executable resolves the media tools shared by Fily's services.
package executable

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func variable(name string) string { return strings.ToUpper(name) + "_PATH" }

func configured(name string) string {
	if path := os.Getenv(variable(name)); path != "" {
		return path
	}
	return name
}

// Find returns an empty path when the configured tool is unavailable.
func Find(name string) string {
	path, err := exec.LookPath(configured(name))
	if err != nil {
		return ""
	}
	return path
}

func Command(name string, args ...string) *exec.Cmd {
	return HideWindow(exec.Command(configured(name), args...))
}

func mediaTools() []string {
	names := []string{"ffmpeg", "ffprobe", "vips"}
	if runtime.GOOS == "windows" {
		names = append(names, "vipsheader", "vipsthumbnail")
	}
	return names
}

func optionalMediaTools() []string {
	return []string{"dcraw_emu"}
}

func allMediaTools() []string {
	return append(mediaTools(), optionalMediaTools()...)
}

func filename(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// AddLocalTools supports existing server data directories, including nested
// tool bundles. Never add arbitrary data directories to the process PATH.
// Set only missing overrides so the face worker inherits the same choices.
func AddLocalTools(dir string) error {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	tools := allMediaTools()
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		for _, name := range tools {
			if !strings.EqualFold(entry.Name(), filename(name)) || os.Getenv(variable(name)) != "" {
				continue
			}
			if resolved, err := exec.LookPath(path); err == nil {
				return os.Setenv(variable(name), resolved)
			}
		}
		return nil
	})
}

func bundledDir(name, bin, appDir string) string {
	if name == "vips" && runtime.GOOS != "windows" {
		return appDir
	}
	return bin
}

// UseBundled pins desktop tools to the installation even when the parent
// process has set its own FFmpeg or vips paths.
func UseBundled(bin, appDir string) error {
	for _, name := range mediaTools() {
		dir := bundledDir(name, bin, appDir)
		path, err := exec.LookPath(filepath.Join(dir, filename(name)))
		if err != nil {
			return err
		}
		if err := os.Setenv(variable(name), path); err != nil {
			return err
		}
	}
	for _, name := range optionalMediaTools() {
		dir := bundledDir(name, bin, appDir)
		path, err := exec.LookPath(filepath.Join(dir, filename(name)))
		if err != nil {
			continue
		}
		if err := os.Setenv(variable(name), path); err != nil {
			return err
		}
	}
	return nil
}

// UseOptionalBundled wires any bundled media tools found beside a standalone
// binary without overriding explicit *_PATH variables or failing if absent.
func UseOptionalBundled(bin, appDir string) error {
	for _, name := range allMediaTools() {
		if os.Getenv(variable(name)) != "" {
			continue
		}
		dir := bundledDir(name, bin, appDir)
		path, err := exec.LookPath(filepath.Join(dir, filename(name)))
		if err != nil {
			continue
		}
		if err := os.Setenv(variable(name), path); err != nil {
			return err
		}
	}
	return nil
}
