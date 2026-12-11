package fs

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
)

// PathChanges maps bucket-relative paths to whether a removal or rename was observed.
type PathChanges map[string]bool

// IndexBucketPaths reconciles the selected files and directory subtrees. Paths
// use slash separators and are relative to the bucket, with no leading slash.
func IndexBucketPaths(database db.Database, bucket *db.Bucket, paths PathChanges, hashAll bool) (indexed, retry []string, err error) {
	if err := CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return nil, nil, err
	}
	revision := treeRevision.Load()
	indexes := make(map[string]os.FileInfo)
	parents := make(map[string]os.FileInfo)
	var files []*db.File
	var scanErr error
	for _, rel := range slices.Sorted(maps.Keys(paths)) {
		local, err := filepath.Localize(rel)
		if err != nil || !filepath.IsLocal(local) || local == "." {
			return nil, nil, ErrInvalidPath
		}
		if coveredByParent(paths, rel) {
			continue
		}
		// Finish the walk before loading rows for removal. A failed or partial
		// listing is never evidence that the remaining descendants are gone.
		tree := make(map[string]os.FileInfo)
		err = collectChangedPath(bucket, rel, local, paths[rel], tree, parents)
		if err != nil {
			if os.IsNotExist(err) {
				retry = append(retry, "/"+rel)
			} else {
				scanErr = errors.Join(scanErr, fmt.Errorf("read %s: %w", rel, err))
			}
			continue
		}
		rows, err := database.IndexedSubtree(bucket.ID, "/"+rel)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, rows...)
		maps.Copy(indexes, tree)
	}
	for key, info := range parents {
		indexes[key] = info
		row, err := database.GetFile(bucket.ID, key)
		if err == nil {
			files = append(files, row)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
	}
	if err := CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return nil, nil, err
	}
	d := dbb{db: database, bucket: bucket, hashAll: hashAll, incremental: true}
	indexed, changing, err := d.reconcile(indexes, files, revision)
	return indexed, append(retry, changing...), errors.Join(scanErr, err)
}

func coveredByParent(paths PathChanges, rel string) bool {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if _, ok := paths[dir]; ok {
			return true
		}
	}
	return false
}

func collectChangedPath(bucket *db.Bucket, rel, local string, removed bool, tree, parents map[string]os.FileInfo) error {
	if IsBucketStagingPath(rel) {
		return nil
	}
	parent := bucket.Location
	if parents["/"] == nil {
		root, err := os.Stat(parent)
		if err != nil {
			return err
		}
		parents["/"] = root
	}
	// A delayed event may now have a hidden, missing, or symlinked ancestor.
	// Stop exactly where a walk from the bucket root would have stopped.
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		child := filepath.Join(parent, part)
		info, err := os.Lstat(child)
		switch {
		case os.IsNotExist(err):
			return nil
		case err != nil:
			return err
		case IsBucketMarker(bucket.Location, child) || IsHidden(child):
			return nil
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return nil
			}
			parents["/"+strings.Join(parts[:i+1], "/")] = info
			parent = child
			continue
		}
		if removed {
			// A case-only rename can leave the old spelling accessible via Lstat.
			entries, err := os.ReadDir(parent)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == part }) {
				return nil
			}
		}
		if !info.IsDir() {
			tree["/"+rel] = info
			return nil
		}
	}
	return WalkBucketFiles(bucket.Location, local, &bucket.MarkerID, func(name string, info os.FileInfo) error {
		tree["/"+filepath.ToSlash(name)] = info
		return nil
	})
}
