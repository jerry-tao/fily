package executable

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

var (
	m          sync.Mutex
	commandMap = map[string]string{}
)

// Register must be called in init() to register the command.
// Currently we rely on FFmpeg, FFprobe, vips and face.
func Register(command string) {
	commandMap[command] = command
}

// Check checks if the binary is available in the system.
// Must be called before any other functions, so it's safe to avoid mutex.
func Check(binaryPath string) error {
	binary, err := filepath.Abs(binaryPath)
	if err != nil {
		return err
	}
	// Set up the binary path.
	_, err = os.Stat(binary)
	if err != nil {
		// binary not found, this should not happen.
		return err
	}

	err = appendPath(binary)
	if err != nil {
		return err
	}

	var path string
	for _, command := range commandMap {
		path, err = Lookup(command)
		if err != nil {
			return err
		}

		commandMap[command] = path
	}

	return nil
}

func Command(command string, args ...string) *exec.Cmd {
	m.Lock()
	commandPath, ok := commandMap[command]
	m.Unlock()

	if !ok {
		return nil
	}

	return exec.Command(commandPath, args...)
}

func appendPath(base string) error {
	return filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() {
			currentPath := os.Getenv("PATH")
			newPath := fmt.Sprintf("%s%s%s", path, string(os.PathListSeparator), currentPath)

			if err = os.Setenv("PATH", newPath); err != nil {
				return err
			}
		}

		return nil
	})
}
