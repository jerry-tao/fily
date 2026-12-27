//go:build !windows

package fs

import (
	"os"
	"path/filepath"
	"strings"
)

func isDangerousOSPath(p string) bool {
	return strings.ContainsRune(p, 0)
}

func pathsEqual(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func pathWithin(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || filepath.IsLocal(rel)
}

var blockedUnixRoots = []string{
	"/System",
	"/Library",
	"/etc",
	"/private/etc",
	"/var",
	"/private/var",
	"/proc",
	"/sys",
	"/dev",
	"/bin",
	"/sbin",
	"/usr",
	"/boot",
	"/root",
}

func isSystemDirectory(resolved string) bool {
	resolved = filepath.Clean(resolved)
	if resolved == "/" {
		return true
	}
	for _, blocked := range blockedUnixRoots {
		if pathWithin(blocked, resolved) {
			return true
		}
	}
	// Block sensitive credential directories inside the user's home directory.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if homeResolved, err := filepath.EvalSymlinks(home); err == nil {
			home = homeResolved
		}
		for _, sub := range []string{".ssh", ".gnupg", ".aws", ".kube"} {
			if pathWithin(filepath.Join(home, sub), resolved) {
				return true
			}
		}
	}
	return false
}
