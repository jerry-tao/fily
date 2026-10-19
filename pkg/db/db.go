package db

import (
	"errors"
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

type Database interface {
	Debug() Database
	CreateBucket(bucket *Bucket) error
	GetBucket(id int) (*Bucket, error)
	GetBucketByName(name string) (*Bucket, error)
	ListBucket() ([]*Bucket, error)
	UpdateBucket(bucket *Bucket) error
	DeleteBucket(id int) error

	CreateFile(file *File) error
	GetFile(bucket int, path string) (*File, error)
	GetFileByID(id int) (*File, error)
	UpdateFile(file *File) error
	// ListFile by dir does not include sub directories and the dir itself
	// ListFile by prefix with suffix "/" will be the correct way to list a directory with all sub directories
	// ListFile by prefix without suffix "/"  may include unwanted files
	// eg: /dir/file.txt /dirfile.txt, when prefix is /dir without suffix "/", both files will be included
	ListFile(bucket int, dir, prefix string, offset, limit uint64) ([]*File, int64, error)
	DeleteFile(id int) error
	SearchFile(key, ext string) ([]*File, error)

	CreatePhoto(photo *Photo) error
	ListPhotos(bucketID int,
		albumID int,
		city string,
		timeRange []int64,
		photoType PhotoType,
		live *bool,
		offset, limit uint64) ([]*Photo, int64, error)
	OutdatedPhotos(offset, limit uint64) ([]ID, int64, error)
	GetPhoto(id int) (*Photo, error)
	GetPhotoGroup(group string) ([]TypeItem, error)
	DeletePhoto(id int) error
	GetPhotoByFileID(id int) (*Photo, error)
	ListPhotoFile(b int, offset, limit uint64) ([]*File, int64, error)
	CreateAlbum(album *Album) error
	ListAlbum() ([]*Album, error)
	AddToAlbum(albumID int, photoID int) error
	UpdateAlbum(album *Album) error
	DeleteAlbum(id int) error

	CreateFace(face *Face) error
	CreateRecognition(recognition *Recognition) error
	CreateFaceDetect(id int) error
	DeleteFace(id int) error
	ListFaces(n int) ([]*Face, error)
	UpdateFace(face *Face) error
	DeleteRecognize(id int) error
	ReRecognize(id int) error
	ListRecognize(id int) ([]*Recognition, error)
	ListUndetectedPhotos(offset, limit uint64) ([]*Photo, int64, error)
	Close() error
}
