package pkg

import (
	"fmt"
	"runtime/debug"
)

const Version = "0.1.2"

// The desktop packager sets Commit and overrides buildVersion for dev builds.
var Commit string
var buildVersion = Version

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
	return fmt.Sprintf("Version: %s Commit: %s", buildVersion, buildCommit())
}

func PrintVersion() {
	fmt.Println(VersionString())
}
