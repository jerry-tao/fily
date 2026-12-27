package http

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/synced"
)

func backupDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", NewHTTPError(400, 400, "备份地址和存储桶目录须使用服务器上的绝对路径。")
	}
	dir, err := synced.ResolveDirectory(path)
	if err != nil {
		return "", NewHTTPError(400, 400, err.Error())
	}
	return dir, nil
}

// Keep old bindings removable even if their drive has been disconnected.
func storedDirectory(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if dir, err := backupDirectory(path); err == nil {
		return dir
	}
	return filepath.Clean(path)
}

func validateBackupTargets(bucket *db.Bucket, buckets []*db.Bucket, policy *fs.AccessPolicy) error {
	var reserved, otherSources []string
	var old *db.Bucket
	for _, other := range buckets {
		if other.ID == bucket.ID {
			old = other
			continue
		}
		otherSources = append(otherSources, other.Location)
		for _, target := range other.Backups {
			if target != nil {
				reserved = append(reserved, storedDirectory(target.Location))
			}
		}
	}

	// Compare new destinations with every retained binding, including legacy
	// relative paths. Offline bindings can still be removed.
	sourceChanged := old == nil || old.Location != bucket.Location
	previousModes := make(map[string]bool)
	if old != nil {
		for _, target := range old.Backups {
			if target != nil {
				previousModes[filepath.Clean(target.Location)] = target.Encrypted
			}
		}
	}
	if sourceChanged && len(reserved) > 0 {
		source, err := backupDirectory(bucket.Location)
		if err != nil {
			return err
		}
		for _, target := range reserved {
			if synced.OverlappingDirectories(source, target) {
				return NewHTTPError(400, 400, fmt.Sprintf("存储桶目录与其他存储桶的备份地址重叠：%s", target))
			}
		}
	}
	var changed db.Backups
	for _, target := range bucket.Backups {
		if target == nil || target.Location == "" || target.Version < -1 {
			return ErrInvalidParam
		}
		mode, known := previousModes[filepath.Clean(target.Location)]
		if known && mode != target.Encrypted {
			return NewHTTPError(400, 400, fmt.Sprintf("如需更改加密方式，请选择新的备份目录：%s", target.Location))
		}
		if known && !sourceChanged {
			reserved = append(reserved, storedDirectory(target.Location))
			delete(previousModes, filepath.Clean(target.Location))
		} else {
			changed = append(changed, target)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	source, err := backupDirectory(bucket.Location)
	if err != nil {
		return err
	}
	reserved = append(reserved, source)
	for _, path := range otherSources {
		reserved = append(reserved, storedDirectory(path))
	}
	for _, target := range changed {
		if policy != nil {
			if _, err := policy.CheckPath(target.Location); err != nil {
				return pathNotAllowedError()
			}
		}
		dir, err := backupDirectory(target.Location)
		if err != nil {
			return err
		}
		for _, used := range reserved {
			if synced.OverlappingDirectories(dir, used) {
				return NewHTTPError(400, 400, fmt.Sprintf("备份地址须与存储桶目录及其他备份地址分开，目录不能相同或相互包含：%s", target.Location))
			}
		}
		if err := synced.CheckTargetMode(dir, target.Encrypted); err != nil {
			if errors.Is(err, synced.ErrNonEmptyMirror) {
				return NewHTTPError(400, 400, fmt.Sprintf("首次明文备份请选择空目录：%s", target.Location))
			}
			if errors.Is(err, synced.ErrTargetModeMismatch) {
				return NewHTTPError(400, 400, fmt.Sprintf("此地址已有另一种加密方式的备份，请为新方式选择独立目录：%s", target.Location))
			}
			return err
		}
		reserved = append(reserved, dir)
	}
	return nil
}
