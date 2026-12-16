package db

import (
	"context"
	"errors"
	"time"
)

type PhotoType int

const (
	PhotoTypeAll PhotoType = iota
	PhotoTypePhoto
	PhotoTypeVideo
)

var (
	// ErrAlreadyExist is returned when the unique constraint is violated
	ErrAlreadyExist = errors.New("already exist")
	// ErrInvalidValue is returned when the other constraints are violated
	ErrInvalidValue = errors.New("invalid value")
	// ErrNotFound is returned when the record is not found, both for get and delete, but not for list.
	ErrNotFound = errors.New("not found")
)

type PhotoReader interface {
	ListPhotoFolders() ([]PhotoFolder, error)
	ListFolderPhotos(bucketID int, directory string, offset, limit uint64) ([]*Photo, int64, error)
	ListGroupPhotos(group, key string, offset, limit uint64) ([]*Photo, int64, error)
	ListPhotos(bucketID int,
		albumID int,
		city string,
		timeRange []int64,
		photoType PhotoType,
		live *bool,
		offset, limit uint64) ([]*Photo, int64, error)
	GetPhoto(id int) (*Photo, error)
	GetPhotoGroup(group string) ([]TypeItem, error)
	ListAlbum() ([]*Album, error)
	ListFaces(n int) ([]*Face, error)
	ListRecognize(id int) ([]*Recognition, error)
	ListUndetectedPhotos(offset, limit uint64) ([]*Photo, int64, error)
}

type Database interface {
	FileChecksumStore
	Duplicates() *DuplicateStore
	Notify(title, content string, details ...NotificationDetail)
	RecentNotifications() ([]Notification, error)
	AllNotifications() ([]Notification, error)
	NotificationDetails(id int64) ([]NotificationDetail, error)
	FinishTask(run TaskRun, notificationTitle string, details ...NotificationDetail)
	RecentTaskRuns() ([]TaskRun, error)
	Accounts() *AccountStore
	Music() *MusicStore
	People() *PeopleStore
	PhotoReader
	PhotosInBuckets(ids []int) PhotoReader
	Debug() Database
	CreateBucket(bucket *Bucket) error
	RegisterBucket(bucket *Bucket, bind func(string) error) error
	GetBucket(id int) (*Bucket, error)
	GetBucketConfig(id int) (*Bucket, error)
	GetBucketByName(name string) (*Bucket, error)
	ListBucket() ([]*Bucket, error)
	UpdateBucket(bucket *Bucket) error
	DeleteBucket(id int) error

	CreateFile(file *File) error
	StoreUploadedFile(file *File, publish func() error) error
	PublishFileTree(target FileTreePath, movedFrom *FileTreePath, copied []*File, publish func() error) error
	GetFile(bucket int, path string) (*File, error)
	GetFileByID(id int) (*File, error)
	IndexedFiles(bucketID int) ([]*File, error)
	IndexedSubtree(bucketID int, path string) ([]*File, error)
	UpdateFile(file *File) error
	// ListFile by dir does not include sub directories and the dir itself
	// ListFile by prefix with suffix "/" will be the correct way to list a directory with all sub directories
	// ListFile by prefix without suffix "/"  may include unwanted files
	// eg: /dir/file.txt /dirfile.txt, when prefix is /dir without suffix "/", both files will be included
	ListFile(bucket int, dir, prefix string, offset, limit uint64) ([]*File, int64, error)
	DeleteFile(id int) error
	DeleteFileTree(bucketID int, path string) error
	SearchFile(key, ext string) ([]*File, error)
	SearchFiles(ctx context.Context, search FileSearch) (FileSearchPage, error)
	RecordFileEvents(events ...FileEvent) error
	ListFileEvents(ctx context.Context, query FileEventQuery) (FileEventPage, error)
	PruneFileEvents(maxRows int, maxAge time.Duration) (int64, error)

	CreatePhoto(photo *Photo) error
	OutdatedPhotos(offset, limit uint64) ([]ID, int64, error)
	DeletePhoto(id int) error
	GetPhotoByFileID(id int) (*Photo, error)
	ListPhotoFile(b int, offset, limit uint64) ([]*File, int64, error)
	CreateAlbum(album *Album) error
	AddToAlbum(albumID int, photoID int) error
	UpdateAlbum(album *Album) error
	DeleteAlbum(id int) error

	CreateFace(face *Face) error
	CreateRecognition(recognition *Recognition) error
	CreateFaceDetect(id int) error
	DeleteFace(id int) error
	UpdateFace(face *Face) error
	DeleteRecognize(id int) error
	ReRecognize(id int) error
	Close() error
}
