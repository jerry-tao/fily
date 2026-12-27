package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccessPolicyWhitelistAndPrefixTrap(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "data")
	sibling := filepath.Join(base, "data2")
	sub := filepath.Join(allowed, "photos")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	require.NoError(t, os.MkdirAll(sibling, 0o755))

	policy, err := NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{allowed},
		BlockSystemDirs: false, // t.TempDir() lives under /var/folders on macOS
	})
	require.NoError(t, err)

	got, err := policy.CheckPath(allowed)
	require.NoError(t, err)
	require.NotEmpty(t, got)

	gotSub, err := policy.CheckPath(sub)
	require.NoError(t, err)
	require.True(t, pathWithin(got, gotSub))

	// Non-existent nested path inside allowed root is permitted (for creation).
	_, err = policy.CheckPath(filepath.Join(sub, "2026", "vacation"))
	require.NoError(t, err)

	// Sibling with matching string prefix ("data2" vs "data") must be rejected.
	_, err = policy.CheckPath(sibling)
	require.ErrorIs(t, err, ErrPathNotAllowed)

	// Path traversal escaping root must be rejected.
	_, err = policy.CheckPath(filepath.Join(allowed, "..", "data2"))
	require.ErrorIs(t, err, ErrPathNotAllowed)
}

func TestAccessPolicySymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(allowed, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))

	escapeLink := filepath.Join(allowed, "escape")
	require.NoError(t, os.Symlink(outside, escapeLink))

	policy, err := NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{allowed},
		BlockSystemDirs: false,
	})
	require.NoError(t, err)

	_, err = policy.CheckPath(escapeLink)
	require.ErrorIs(t, err, ErrPathNotAllowed)

	_, err = policy.CheckPath(filepath.Join(escapeLink, "new-folder"))
	require.ErrorIs(t, err, ErrPathNotAllowed)

	// Listing allowed root should hide the escaping symlink.
	dirs, err := policy.ListDirs(allowed)
	require.NoError(t, err)
	require.Empty(t, dirs)
}

func TestAccessPolicyExcludesDataDir(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "fily-data")
	allowed := filepath.Join(base, "storage")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.MkdirAll(allowed, 0o755))

	// Trying to allow the data dir itself or its parent must fail.
	_, err := NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{dataDir},
		ExcludeDirs:     []string{dataDir},
		BlockSystemDirs: false,
	})
	require.ErrorIs(t, err, ErrSystemPathDenied)

	_, err = NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{base},
		ExcludeDirs:     []string{dataDir},
		BlockSystemDirs: false,
	})
	require.ErrorIs(t, err, ErrSystemPathDenied)

	policy, err := NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{allowed},
		ExcludeDirs:     []string{dataDir},
		BlockSystemDirs: false,
	})
	require.NoError(t, err)
	_, err = policy.CheckPath(dataDir)
	require.ErrorIs(t, err, ErrPathNotAllowed)
	_, err = policy.CheckPath(allowed)
	require.NoError(t, err)
}

func TestAccessPolicyListDirsAndParentDir(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "rootA")
	child := filepath.Join(rootA, "child")
	require.NoError(t, os.MkdirAll(child, 0o755))

	policy, err := NewAccessPolicy(AccessPolicyOptions{
		Restricted:      true,
		Roots:           []string{rootA},
		BlockSystemDirs: false,
	})
	require.NoError(t, err)

	top, err := policy.ListDirs("/")
	require.NoError(t, err)
	require.Len(t, top, 1)
	require.True(t, top[0].More)

	resolvedRoot := top[0].Path
	require.Equal(t, "/", policy.ParentDir(resolvedRoot))
	require.Equal(t, resolvedRoot, policy.ParentDir(filepath.Join(resolvedRoot, "child")))

	sub, err := policy.ListDirs(resolvedRoot)
	require.NoError(t, err)
	require.Len(t, sub, 1)
	require.Equal(t, "child", sub[0].Name)
}

func TestAccessPolicySaveAndLoadRoots(t *testing.T) {
	dir := t.TempDir()
	roots, exists, err := LoadAllowedRoots(dir)
	require.NoError(t, err)
	require.False(t, exists)
	require.Empty(t, roots)

	want := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	require.NoError(t, SaveAllowedRoots(dir, append(want, want[0])))

	got, exists, err := LoadAllowedRoots(dir)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, want, got)

	// Verify UTF-16LE with BOM (written by Windows NSIS installer) decodes Unicode paths.
	utf16JSON := []byte{0xFF, 0xFE}
	for _, r := range `{"roots":["D:\\我的照片"]}` {
		utf16JSON = append(utf16JSON, byte(r), byte(r>>8))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, AllowedRootsFile), utf16JSON, 0o600))
	gotUTF16, exists, err := LoadAllowedRoots(dir)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, []string{`D:\我的照片`}, gotUTF16)
}

func TestAccessPolicyBlocksSystemDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		_, err := ValidateAllowedRoot(`C:\`, nil)
		require.ErrorIs(t, err, ErrSystemPathDenied)
		_, err = ValidateAllowedRoot(`C:\Windows`, nil)
		require.ErrorIs(t, err, ErrSystemPathDenied)
		_, err = ValidateAllowedRoot(`\\server\share`, nil)
		require.ErrorIs(t, err, ErrPathNotAllowed)
	} else {
		_, err := ValidateAllowedRoot("/", nil)
		require.ErrorIs(t, err, ErrSystemPathDenied)
		_, err = ValidateAllowedRoot("/etc", nil)
		require.ErrorIs(t, err, ErrSystemPathDenied)
	}
}
