package http

import (
	"database/sql"
	"errors"
	"os"
	"sort"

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
	if err != nil {
		return nil, err
	}

	disks := make([]Disk, 0)

	for _, partition := range partitions {
		usage, err := disk.Usage(partition.Mountpoint)
		if err != nil {
			return nil, err
		}

		disks = append(disks, Disk{
			UsageStat:     *usage,
			PartitionStat: partition,
		})
	}

	return disks, nil
}

func (a *apiImpl) DirInfo(root string) ([]fs.Dir, error) {
	return fs.Dirs(root)
}

func (a *apiImpl) Search(key string) ([]*db.File, error) {
	return a.db.SearchFile(key, "")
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

		sort.Slice(files, func(i, j int) bool {
			if files[i].IsDir && !files[j].IsDir {
				return true
			}
			if !files[i].IsDir && files[j].IsDir {
				return false
			}

			return files[i].Name < files[j].Name
		})
		info.Files = files
	}

	return info, nil
}

func (a *apiImpl) FileByPath(bucketID int, path string) (*db.File, error) {
	info, err := a.db.GetFile(bucketID, path)
	if path == "/" && errors.Is(err, sql.ErrNoRows) {
		// The bucket already exists while its root file is still being indexed.
		bucket, bucketErr := a.db.GetBucket(bucketID)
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

		sort.Slice(files, func(i, j int) bool {
			if files[i].IsDir && !files[j].IsDir {
				return true
			}
			if !files[i].IsDir && files[j].IsDir {
				return false
			}

			return files[i].Name < files[j].Name
		})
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
	bucket.ID = 0 // The database assigns a fresh ID on insert.
	if err := a.validateBackupTargets(bucket); err != nil {
		return err
	}
	if loc, err := fs.ValidatePath(bucket.Location); err != nil {
		return err
	} else {
		bucket.Location = loc
	}

	stat, err := os.Stat(bucket.Location)
	if errors.Is(err, os.ErrNotExist) {
		err = os.MkdirAll(bucket.Location, 0o755)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !stat.IsDir() {
		return ErrLocationNotDir
	}
	bucket.MarkerID, err = fs.ReadBucketMarker(bucket.Location)
	if err != nil && !errors.Is(err, fs.ErrMarkerMissing) {
		return NewHTTPError(409, 409, "无法创建存储桶标记："+err.Error())
	}
	if err = a.db.RegisterBucket(bucket, func(id string) error {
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
	if err := a.validateBackupTargets(bucket); err != nil {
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
