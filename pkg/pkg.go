package pkg

import (
	"fmt"
	"runtime/debug"
)

// Commit can be set by the packager with -ldflags=-X.
var Commit string

const Version = "0.0.1"

func buildCommit() string {
	if Commit != "" {
		return Commit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return "unknown"
}

func VersionString() string {
	return fmt.Sprintf("Version: %s Commit: %s", Version, buildCommit())
}

func PrintVersion() {
	fmt.Println(VersionString())
}
