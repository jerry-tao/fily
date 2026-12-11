package executable

import (
	"os/exec"
)

func Lookup(command string) (string, error) {
	path, err := exec.LookPath(command)
	if err == nil {
		return path, nil
	}
	path, err = exec.LookPath(command + ".exe")
	if err == nil {
		return path, nil
	}
	return exec.LookPath(command + ".bat")
}
