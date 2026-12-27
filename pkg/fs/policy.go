package fs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// AllowedRootsFile is stored inside Fily's host-side data directory and is
// never writable through the Web/HTTP API.
const AllowedRootsFile = "allowed-roots.json"

var (
	ErrPathNotAllowed   = fmt.Errorf("path is outside allowed directories: %w", os.ErrPermission)
	ErrSystemPathDenied = fmt.Errorf("system or application data directory cannot be allowed: %w", os.ErrPermission)
	ErrNoAllowedRoots   = errors.New("no allowed directories configured")
)

type allowedRootsConfig struct {
	Roots []string `json:"roots"`
}

// AccessPolicyOptions configures host filesystem path restrictions.
type AccessPolicyOptions struct {
	// Restricted enforces that every host path must lie within Roots.
	// When false, all non-excluded paths are permitted (used for legacy/test setups).
	Restricted bool
	// Roots is the whitelist of permitted host root directories.
	Roots []string
	// ExcludeDirs are directories (such as Fily's own data directory) that are
	// never accessible even if they sit inside an allowed root.
	ExcludeDirs []string
	// BlockSystemDirs rejects OS-critical directories (e.g. C:\Windows, /etc).
	BlockSystemDirs bool
}

// AccessPolicy enforces which host directories Fily is allowed to browse,
// register as buckets or backup targets, or read during recovery.
type AccessPolicy struct {
	mu              sync.RWMutex
	restricted      bool
	blockSystemDirs bool
	excludeDirs     []string
	roots           []string
}

// NewAccessPolicy builds a validated AccessPolicy.
func NewAccessPolicy(opts AccessPolicyOptions) (*AccessPolicy, error) {
	p := &AccessPolicy{
		restricted:      opts.Restricted,
		blockSystemDirs: opts.BlockSystemDirs,
	}
	for _, dir := range opts.ExcludeDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		resolved, err := resolvePathForPolicy(dir)
		if err != nil {
			resolved = filepath.Clean(dir)
		}
		p.excludeDirs = append(p.excludeDirs, resolved)
	}
	if len(opts.Roots) > 0 {
		if err := p.SetRoots(opts.Roots); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Restricted reports whether whitelist enforcement is active.
func (p *AccessPolicy) Restricted() bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.restricted
}

// Roots returns a copy of the currently configured allowed root directories.
func (p *AccessPolicy) Roots() []string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.roots)
}

// ValidateAllowedRoot validates and canonicalizes a candidate whitelist root.
func (p *AccessPolicy) ValidateAllowedRoot(dir string) (string, error) {
	p.mu.RLock()
	blockSys := p.blockSystemDirs
	excludes := slices.Clone(p.excludeDirs)
	p.mu.RUnlock()
	return validateAllowedRoot(dir, excludes, blockSys)
}

// ValidateAllowedRoot validates a candidate whitelist root against excluded
// directories and OS system directories without needing a policy instance.
func ValidateAllowedRoot(dir string, excludeDirs []string) (string, error) {
	var resolvedExcludes []string
	for _, ex := range excludeDirs {
		if strings.TrimSpace(ex) == "" {
			continue
		}
		if r, err := resolvePathForPolicy(ex); err == nil {
			resolvedExcludes = append(resolvedExcludes, r)
		} else {
			resolvedExcludes = append(resolvedExcludes, filepath.Clean(ex))
		}
	}
	return validateAllowedRoot(dir, resolvedExcludes, true)
}

func validateAllowedRoot(dir string, excludeDirs []string, blockSystemDirs bool) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%w: must be an absolute path", ErrPathNotAllowed)
	}
	if isDangerousOSPath(dir) {
		return "", fmt.Errorf("%w: unsupported path format", ErrPathNotAllowed)
	}
	resolved, err := resolvePathForPolicy(dir)
	if err != nil {
		return "", err
	}
	if blockSystemDirs && isSystemDirectory(resolved) {
		return "", fmt.Errorf("%w: %s", ErrSystemPathDenied, resolved)
	}
	for _, ex := range excludeDirs {
		if pathWithin(ex, resolved) || pathWithin(resolved, ex) {
			return "", fmt.Errorf("%w: overlaps application data directory", ErrSystemPathDenied)
		}
	}
	return resolved, nil
}

// SetRoots replaces the whitelist atomically after validating all entries.
func (p *AccessPolicy) SetRoots(roots []string) error {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	blockSys := p.blockSystemDirs
	excludes := slices.Clone(p.excludeDirs)
	p.mu.RUnlock()

	normalized := make([]string, 0, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		resolved, err := validateAllowedRoot(r, excludes, blockSys)
		if err != nil {
			return err
		}
		if !containsPath(normalized, resolved) {
			normalized = append(normalized, resolved)
		}
	}
	p.mu.Lock()
	p.roots = normalized
	p.mu.Unlock()
	return nil
}

// CheckPath validates that target is permitted by the policy and returns its
// canonicalized path. For non-existent targets (e.g. creating a new directory
// or bucket folder), the nearest existing ancestor is resolved through symlinks.
func (p *AccessPolicy) CheckPath(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || !filepath.IsAbs(target) {
		return "", ErrInvalidPath
	}
	if isDangerousOSPath(target) {
		return "", ErrPathNotAllowed
	}
	resolved, err := resolvePathForPolicy(target)
	if err != nil {
		return "", err
	}
	if p == nil {
		return resolved, nil
	}
	p.mu.RLock()
	restricted := p.restricted
	blockSys := p.blockSystemDirs
	excludes := p.excludeDirs
	roots := p.roots
	p.mu.RUnlock()

	for _, ex := range excludes {
		if pathWithin(ex, resolved) {
			return "", ErrPathNotAllowed
		}
	}
	if blockSys && isSystemDirectory(resolved) {
		return "", ErrPathNotAllowed
	}
	if !restricted {
		return resolved, nil
	}
	for _, root := range roots {
		if pathWithin(root, resolved) {
			return resolved, nil
		}
	}
	return "", ErrPathNotAllowed
}

// ParentDir returns the parent directory for browsing. When restricted and path
// is an allowed root itself, it returns "/" so the UI navigates back to the
// allowed roots list instead of stepping outside the whitelist.
func (p *AccessPolicy) ParentDir(dir string) string {
	if p == nil || !p.Restricted() {
		return ""
	}
	if dir == "" || dir == "/" {
		return "/"
	}
	resolved, err := resolvePathForPolicy(dir)
	if err != nil {
		return "/"
	}
	p.mu.RLock()
	roots := p.roots
	p.mu.RUnlock()
	for _, root := range roots {
		if pathsEqual(root, resolved) {
			return "/"
		}
	}
	parent := filepath.Dir(resolved)
	if parent == resolved {
		return "/"
	}
	for _, root := range roots {
		if pathWithin(root, parent) {
			return parent
		}
	}
	return "/"
}

// ListDirs lists directories allowed by the policy. When restricted and path is
// "" or "/", it returns the configured allowed roots as top-level entries.
func (p *AccessPolicy) ListDirs(path string) ([]Dir, error) {
	if p == nil || !p.Restricted() {
		return Dirs(path)
	}
	if path == "" || path == "/" {
		roots := p.Roots()
		res := make([]Dir, 0, len(roots))
		for _, root := range roots {
			info, err := os.Stat(root)
			if err != nil || !info.IsDir() {
				continue
			}
			res = append(res, Dir{
				Name: root,
				Path: root,
				More: p.hasAllowedSubdir(root),
			})
		}
		return res, nil
	}
	resolved, err := p.CheckPath(path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return nil, err
	}
	var res []Dir
	for _, entry := range entries {
		full := filepath.Join(resolved, entry.Name())
		if !entry.IsDir() {
			// Follow symlinks only if they point to a directory inside the allowed roots.
			if entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			info, statErr := os.Stat(full)
			if statErr != nil || !info.IsDir() {
				continue
			}
		}
		if IsHidden(full) {
			continue
		}
		if _, checkErr := p.CheckPath(full); checkErr != nil {
			continue
		}
		res = append(res, Dir{
			Name: entry.Name(),
			Path: full,
			More: p.hasAllowedSubdir(full),
		})
	}
	return res, nil
}

func (p *AccessPolicy) hasAllowedSubdir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() && !IsHidden(filepath.Join(dir, entry.Name())) {
			if _, err := p.CheckPath(filepath.Join(dir, entry.Name())); err == nil {
				return true
			}
		}
	}
	return false
}

// LoadAllowedRoots reads <dataDir>/allowed-roots.json.
// It returns (nil, false, nil) if the file does not exist.
func LoadAllowedRoots(dataDir string) ([]string, bool, error) {
	path := filepath.Join(dataDir, AllowedRootsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err = decodeAllowedRootsText(data)
	if err != nil {
		return nil, true, fmt.Errorf("decode %s: %w", AllowedRootsFile, err)
	}
	var cfg allowedRootsConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", AllowedRootsFile, err)
	}
	return cfg.Roots, true, nil
}

// decodeAllowedRootsText supports UTF-8 (with optional BOM) as well as UTF-16
// files written by the Windows NSIS installer.
func decodeAllowedRootsText(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		decoded, _, err := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder(), data)
		return decoded, err
	}
	return bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), nil
}

// SaveAllowedRoots atomically writes <dataDir>/allowed-roots.json.
func SaveAllowedRoots(dataDir string, roots []string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	clean := make([]string, 0, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !containsPath(clean, r) {
			clean = append(clean, r)
		}
	}
	payload, err := json.MarshalIndent(allowedRootsConfig{Roots: clean}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	tmp, err := os.CreateTemp(dataDir, ".allowed-roots-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, filepath.Join(dataDir, AllowedRootsFile))
}

// resolvePathForPolicy resolves symlinks for existing paths, or resolves the
// deepest existing ancestor and re-appends the remaining clean segments.
func resolvePathForPolicy(target string) (string, error) {
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	var tail []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, filepath.Clean(resolved))
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...)), nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

func containsPath(list []string, target string) bool {
	for _, item := range list {
		if pathsEqual(item, target) {
			return true
		}
	}
	return false
}
