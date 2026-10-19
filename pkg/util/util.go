package util

import (
	"math/rand"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func GenRandomKey(length int) string {
	// generate a random key
	base := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, length)

	for i := range buf {
		buf[i] = base[rand.Intn(length)]
	}

	return string(buf)
}

// FindExecutable find the execute command by the following order:
// 1. Find the command in the environment variable {command}_PATH
// 2. Find the command in the system PATH
func FindExecutable(command string) string {
	env := strings.ToUpper(command) + "_PATH"
	path := os.Getenv(env)

	if path != "" {
		return path
	}

	if runtime.GOOS == "windows" {
		path, _ = exec.LookPath(command + ".exe")
	} else {
		path, _ = exec.LookPath(command)
	}

	return path
}
