//go:build !windows

package executable

import (
	"os/exec"
)

func Lookup(command string) (string, error) {
	return exec.LookPath(command)
}
