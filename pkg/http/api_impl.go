package http

import (
	"context"
	"database/sql"
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/shirou/gopsutil/v4/disk"
)

func NewAPIImpl(db db.Database) APIImpl {
	return &apiImpl{db: db}
}

type apiImpl struct {
	db db.Database
}

func (a *apiImpl) DiskInfo() ([]Disk, error) {
	partitions, err := disk.Partitions(false)
	if err != nil && len(partitions) == 0 {
		return nil, err
	}

	disks := make([]Disk, 0, len(partitions))

	for _, partition := range partitions {
		usage, usageErr := disk.Usage(partition.Mountpoint)
		if usageErr != nil {
			// An ejected or inaccessible volume shouldn't hide other disks.
			err = usageErr
			continue
		}

		disks = append(disks, Disk{
			UsageStat:     *usage,
			PartitionStat: partition,
		})
	}

	if len(disks) == 0 {
		return disks, err
	}
	return disks, nil
}

func (a *apiImpl) DirInfo(root string) ([]fs.Dir, error) {
	return fs.Dirs(root)
}

func (a *apiImpl) Search(key string) ([]*db.File, error) {
	return a.db.SearchFile(key, "")
}

func (a *apiImpl) SearchFiles(ctx context.Context, search db.FileSearch) (db.FileSearchPage, error) {
	return a.db.SearchFiles(ctx, search)
}

func (a *apiImpl) ListFileEvents(ctx context.Context, query db.FileEventQuery) (db.FileEventPage, error) {
	return a.db.ListFileEvents(ctx, query)
}

func (a *apiImpl) GetSettings() ([]settings.Setting, error) {
	return settings.All(), nil
}

func (a *apiImpl) UpdateSetting(setting *settings.Setting) error {
	return settings.Update(setting)
}

func (a *apiImpl) SaveFileChecksum(file *db.File, sum []byte) error {
	return a.db.SaveFileChecksum(file, sum)
}

func (a *apiImpl) FileChecksums(bucketID int) (map[string]db.FileChecksum, error) {
	return a.db.FileChecksums(bucketID)
}

func (a *apiImpl) FileInfo(id int) (*db.File, error) {
	info, err := a.db.GetFileByID(id)
	if err != nil {
		return nil, err
	}

	if info.IsDir {
		files, _, err := a.db.ListFile(info.BucketID, info.Path, "", 0, 0)
		if err != nil {
			// TODO return error
			return nil, err
		}

		sortDirectoryEntries(files)
		info.Size = sumFileSizes(files)
		info.Files = files
	}

	return info, nil
}

func sumFileSizes(files []*db.File) int64 {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return total
}

func normalizeBucketFilePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return "/"
	}
	cleaned := pathpkg.Clean("/" + strings.ReplaceAll(trimmed, "\\", "/"))
	if cleaned == "." || cleaned == "" {
		return "/"
	}
	return cleaned
}

func (a *apiImpl) FileByPath(bucketID int, path string) (*db.File, error) {
	path = normalizeBucketFilePath(path)
	info, err := a.db.GetFile(bucketID, path)
	if path == "/" && errors.Is(err, sql.ErrNoRows) {
		// The bucket already exists while its root file is still being indexed.
		bucket, bucketErr := a.db.GetBucketConfig(bucketID)
		if bucketErr != nil {
			return nil, bucketErr
		}
		info = &db.File{BucketID: bucket.ID, Name: "/", Directory: "/", Path: "/", IsDir: true}
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if info.IsDir {
		files, _, err := a.db.ListFile(info.BucketID, info.Path, "", 0, 0)
		if err != nil {
			// TODO return error
			return nil, err
		}

		sortDirectoryEntries(files)
		info.Size = sumFileSizes(files)
		info.Files = files
	}

	return info, nil
}

func (a *apiImpl) ListBucket() ([]*db.Bucket, error) {
	return a.db.ListBucket()
}

func (a *apiImpl) GetBucket(id int) (*db.Bucket, error) {
	return a.db.GetBucket(id)
}

var (
	ErrLocationNotDir = errors.New("location is not a dir")
	ErrTmpNotDir      = errors.New("tmp is not a dir")
)

func (a *apiImpl) CreateBucket(bucket *db.Bucket) error {
	return a.RegisterBucket(bucket, "")
}

func (a *apiImpl) RegisterBucket(bucket *db.Bucket, markerConfirmation string) error {
	bucket.ID = 0 // The database assigns a fresh ID on insert.
	buckets, err := db.ListBucketConfigsLookup(a.db)
	if err != nil {
		return err
	}
	if err := validateBackupTargets(bucket, buckets); err != nil {
		return err
	}
	if loc, err := fs.ValidatePath(bucket.Location); err != nil {
		return err
	} else {
		bucket.Location = loc
	}

	stat, err := os.Stat(bucket.Location)
	if errors.Is(err, os.ErrNotExist) {
		if markerConfirmation != "" {
			return NewHTTPError(409, 409, "待确认的目录已不存在，请重新选择目录。")
		}
		err = os.MkdirAll(bucket.Location, 0o755)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !stat.IsDir() {
		return ErrLocationNotDir
	}
	if err := checkRegistrationMarker(bucket, buckets, markerConfirmation); err != nil {
		return err
	}
	if err = a.db.RegisterBucket(bucket, func(id string) error {
		if markerConfirmation != "" {
			if err := fs.CheckBucketMarker(bucket.Location, id); err != nil {
				return err
			}
			return fs.MakeHidden(filepath.Join(bucket.Location, fs.BucketMarkerName))
		}
		if _, err := fs.BindBucketMarker(bucket.Location, id); err != nil {
			return NewHTTPError(409, 409, "无法绑定存储桶目录："+err.Error())
		}
		return nil
	}); err != nil {
		return err
	}
	eventbus.Emit("bucket.change", bucket)

	return nil
}

func (a *apiImpl) UpdateBucket(bucket *db.Bucket) error {
	buckets, err := db.ListBucketConfigsLookup(a.db)
	if err != nil {
		return err
	}
	if err := validateBackupTargets(bucket, buckets); err != nil {
		return err
	}
	if err := a.db.UpdateBucket(bucket); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	eventbus.Emit("bucket.change", bucket)
	return nil
}

func (a *apiImpl) DeleteBucket(id int) error {
	if err := a.db.DeleteBucket(id); err != nil {
		return err
	}
	eventbus.Emit("bucket.change", id)
	return nil
}
