//go:build windows

package fs

import (
	"os"
	"path/filepath"
	"strings"
)

func isDangerousOSPath(p string) bool {
	if strings.ContainsRune(p, 0) {
		return true
	}
	// Reject UNC paths (\\server\share) and Win32 device namespaces (\\?\, \\.\).
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return true
	}
	// Reject NTFS alternate data streams (any colon after the drive letter).
	vol := filepath.VolumeName(p)
	rest := strings.TrimPrefix(p, vol)
	return strings.Contains(rest, ":")
}

func normalizeWindowsPath(p string) string {
	return strings.ToLower(filepath.Clean(p))
}

func pathsEqual(a, b string) bool {
	return normalizeWindowsPath(a) == normalizeWindowsPath(b)
}

func pathWithin(root, target string) bool {
	rootClean := filepath.Clean(root)
	targetClean := filepath.Clean(target)
	if !strings.EqualFold(filepath.VolumeName(rootClean), filepath.VolumeName(targetClean)) {
		return false
	}
	rel, err := filepath.Rel(strings.ToLower(rootClean), strings.ToLower(targetClean))
	if err != nil {
		return false
	}
	return rel == "." || filepath.IsLocal(rel)
}

func isSystemDirectory(resolved string) bool {
	resolved = filepath.Clean(resolved)
	sysDrive := strings.TrimSpace(os.Getenv("SystemDrive"))
	if sysDrive == "" {
		sysDrive = "C:"
	}
	sysDriveRoot := sysDrive + `\`
	// Forbid exposing the entire system drive (e.g. C:\).
	if pathsEqual(resolved, sysDriveRoot) {
		return true
	}

	candidates := []string{
		os.Getenv("SystemRoot"),
		os.Getenv("WINDIR"),
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramData"),
		filepath.Join(sysDriveRoot, "Windows"),
		filepath.Join(sysDriveRoot, "Program Files"),
		filepath.Join(sysDriveRoot, "Program Files (x86)"),
		filepath.Join(sysDriveRoot, "ProgramData"),
		filepath.Join(sysDriveRoot, "System Volume Information"),
		filepath.Join(sysDriveRoot, "$Recycle.Bin"),
	}
	for _, blocked := range candidates {
		blocked = strings.TrimSpace(blocked)
		if blocked == "" {
			continue
		}
		if pathWithin(blocked, resolved) {
			return true
		}
	}

	// Block AppData and sensitive credential folders inside user profiles.
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" && pathWithin(appData, resolved) {
		return true
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" && pathWithin(localAppData, resolved) {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, sub := range []string{"AppData", ".ssh", ".gnupg", ".aws", ".kube"} {
			if pathWithin(filepath.Join(home, sub), resolved) {
				return true
			}
		}
	}
	return false
}
