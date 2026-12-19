package fs

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/zeebo/xxh3"
)

// Serialize cleanup requests so repeated clicks see the saved outcomes.
type DuplicateCleaner struct {
	DB db.Database
	mu sync.Mutex
}

type verifiedDuplicate struct {
	file   db.DuplicateFile
	bucket *dbb
	path   string
	info   os.FileInfo
	digest []byte
}

var errDuplicateChanged = errors.New("文件或所在位置已变化")
var errDuplicateAlias = errors.New("与保留项指向同一文件")

func (c *DuplicateCleaner) verify(file db.DuplicateFile, g db.DuplicateGroup, buckets map[int]*db.Bucket) (*verifiedDuplicate, error) {
	indexed, err := c.DB.GetFileByID(file.ID)
	if err != nil {
		return nil, err
	}
	if indexed.BucketID != file.BucketID || indexed.Path != file.Path || indexed.IsDir || indexed.Size != g.Size ||
		len(g.Checksum) == 0 || !bytes.Equal(indexed.Checksum, g.Checksum) {
		return nil, errDuplicateChanged
	}
	b := buckets[file.BucketID]
	if b == nil || b.MarkerID != file.Marker || file.Marker == "" {
		return nil, errDuplicateChanged
	}
	v := &verifiedDuplicate{file: file, bucket: &dbb{db: c.DB, bucket: b}}
	if v.path, err = v.resolve(); err != nil {
		return nil, err
	}
	v.info, err = os.Lstat(v.path)
	if err != nil {
		return nil, err
	}
	if !v.info.Mode().IsRegular() || v.info.Size() != g.Size {
		return nil, errDuplicateChanged
	}
	f, err := os.Open(v.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !v.matches(info) {
		return nil, errDuplicateChanged
	}
	indexHash, strongHash := xxh3.New(), sha256.New()
	n, err := io.Copy(io.MultiWriter(indexHash, strongHash), f)
	if err != nil {
		return nil, err
	}
	if n != g.Size || !bytes.Equal(indexHash.Sum(nil), g.Checksum) {
		return nil, errDuplicateChanged
	}
	v.digest = strongHash.Sum(nil)
	return v, nil
}

func (v *verifiedDuplicate) resolve() (string, error) {
	return resolveDuplicatePath(v.bucket, v.file.Path, v.file.Marker)
}

func resolveDuplicatePath(bucket *dbb, indexedPath, marker string) (string, error) {
	b := bucket.bucket
	if err := CheckBucketMarker(b.Location, marker); err != nil {
		return "", err
	}
	p, err := resolveDAVPath(bucket, "/"+b.Name+indexedPath, false)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(b.Location)
	if err != nil {
		return "", err
	}
	if p != filepath.Join(root, filepath.FromSlash(indexedPath)) || !strings.HasPrefix(indexedPath, "/") {
		return "", errDuplicateChanged
	}
	return p, nil
}

func (v *verifiedDuplicate) matches(info os.FileInfo) bool {
	return info != nil && info.Mode().IsRegular() && os.SameFile(v.info, info) &&
		v.info.Size() == info.Size() && v.info.ModTime().Equal(info.ModTime())
}

func (v *verifiedDuplicate) recheck() error {
	p, err := v.resolve()
	if err != nil {
		return err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if p != v.path || !v.matches(info) {
		return errDuplicateChanged
	}
	return nil
}

func (c *DuplicateCleaner) remove(keep, copy *verifiedDuplicate, group db.DuplicateGroup) error {
	if keep.path == copy.path {
		return errDuplicateAlias
	}
	if !bytes.Equal(keep.digest, copy.digest) {
		return errDuplicateChanged
	}
	publishMu.Lock()
	defer publishMu.Unlock()
	if err := copy.recheck(); err != nil {
		return err
	}
	if err := keep.recheck(); err != nil {
		return err
	}
	if err := copy.bucket.makeSureTmpDirExist(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(copy.bucket.TmpDir(), "duplicate-")
	if err != nil {
		return err
	}
	defer os.Remove(dir) // Nonempty if recovery is needed.
	staged := filepath.Join(dir, "copy")
	moved := false
	err = c.DB.Duplicates().RemoveCopy(keep.file, copy.file, keep.bucket.bucket.Location, copy.bucket.bucket.Location, group, func() error {
		if err := os.Rename(copy.path, staged); err != nil {
			return err
		}
		moved = true
		info, err := os.Lstat(staged)
		if err != nil || !copy.matches(info) {
			return errDuplicateChanged
		}
		return keep.recheck()
	})
	if err != nil {
		if moved {
			if _, statErr := os.Lstat(copy.path); !os.IsNotExist(statErr) {
				return fmt.Errorf("原路径已被占用，副本保存在 %s: %w", staged, err)
			}
			return errors.Join(err, os.Rename(staged, copy.path))
		}
		return err
	}
	treeRevision.Add(1)
	return os.Remove(staged)
}

func (c *DuplicateCleaner) Clean(id int64) (db.DuplicateReport, error) {
	return c.CleanAs(id, 0)
}

func (c *DuplicateCleaner) CleanAs(id int64, accountID int) (db.DuplicateReport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	store := c.DB.Duplicates()
	report, err := store.Report(id)
	if err != nil || report.State == "done" {
		return report, err
	}
	locations, err := db.ListBucketConfigsLookup(c.DB)
	if err != nil {
		return report, err
	}
	buckets := make(map[int]*db.Bucket, len(locations))
	for _, bucket := range locations {
		buckets[bucket.ID] = bucket
	}
	report.State = "done"
	for _, group := range report.Groups {
		keep, keepErr := c.verify(group.Files[0], group, buckets)
		for i := 1; i < len(group.Files); i++ {
			file := &group.Files[i]
			if file.Result == "已删除" || file.Result == "已移出索引" {
				continue
			}
			event := audit.Event{Actor: audit.Actor{Source: "duplicates", AccountID: accountID},
				Action: "delete", BucketID: file.BucketID, Bucket: file.Bucket, Path: file.Path}
			err := keepErr
			if err != nil {
				file.Result = "已跳过，保留文件无法核实"
				event.Status = "skipped"
			} else {
				var copy *verifiedDuplicate
				copy, err = c.verify(*file, group, buckets)
				if errors.Is(err, sql.ErrNoRows) {
					file.Result = "已移出索引"
					event.Status = "skipped"
					event.Record(err)
					continue
				}
				if err == nil {
					if audit.Enabled() {
						event.Before = audit.Snapshot(copy.info)
						event.Before.FileID = file.ID
					}
					err = c.remove(keep, copy, group)
				} else {
					event.Status = "skipped"
				}
				if err == nil {
					file.Result = "已删除"
					event.Record(nil)
					recordFileEvents(c.DB, fileEventFromInfo(
						db.FileEventDeleted,
						db.FileEventSourceDuplicates,
						file.BucketID,
						file.Bucket,
						file.Path,
						copy.info,
						group.Checksum,
					))
					continue
				}
				file.Result = "已跳过，" + err.Error()
			}
			event.Record(err)
			log.Warnf("duplicate cleanup %s%s: %v", file.Bucket, file.Path, err)
			report.State = "partial"
		}
	}
	return report, store.Save(id, report)
}
