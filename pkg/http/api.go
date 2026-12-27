package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/shirou/gopsutil/v4/disk"
)

type APIImpl interface {
	db.FileChecksumStore
	ListBucket() ([]*db.Bucket, error)
	GetBucket(id int) (*db.Bucket, error)
	CreateBucket(bucket *db.Bucket) error
	RegisterBucket(bucket *db.Bucket, markerConfirmation string) error
	UpdateBucket(bucket *db.Bucket) error
	DeleteBucket(id int) error

	FileInfo(id int) (*db.File, error)
	FileByPath(bucketID int, path string) (*db.File, error)
	DiskInfo() ([]Disk, error)
	DirInfo(root string) ([]fs.Dir, error)
	Search(key string) ([]*db.File, error)
	SearchFiles(ctx context.Context, search db.FileSearch) (db.FileSearchPage, error)
	ListFileEvents(ctx context.Context, query db.FileEventQuery) (db.FileEventPage, error)
	GetSettings() ([]settings.Setting, error)
	UpdateSetting(setting *settings.Setting) error
}

// TODO APIImpl should be in Service

const fileAPIReadRoute = "file-api-read"

func NewAPIService(impl APIImpl) *APIService {
	api := &APIService{
		impl: impl,
	}
	if provider, ok := impl.(interface{ AccessPolicy() *fs.AccessPolicy }); ok {
		api.policy = provider.AccessPolicy()
	}
	router := mux.NewRouter()
	// Register whitelisted File API routes directly from the shared spec so
	// route definitions, API-key authorization, and docs never drift apart.
	for _, route := range buildFileAPISpec() {
		if route.Handler != nil {
			router.HandleFunc(route.Path, route.Handler(api)).Methods(route.Method).Name(fileAPIReadRoute)
		}
	}
	router.HandleFunc("/buckets", api.postBucket).Methods("POST")
	router.HandleFunc("/buckets/{id}", api.putBucket).Methods("PUT")
	router.HandleFunc("/buckets/{id}", api.deleteBucket).Methods("DELETE")
	router.HandleFunc("/buckets/{id}/marker", api.bindBucketMarker).Methods("POST")
	router.HandleFunc("/buckets/{id}/backup", api.backupBucket).Methods("POST")
	router.HandleFunc("/buckets/{id}/encryption", api.unbindEncryption).Methods("DELETE")
	router.HandleFunc("/system/settings", api.postSettings).Methods("POST")
	router.HandleFunc("/system/settings", api.getSettings).Methods("GET")
	router.HandleFunc("/system/sync-key", api.getSyncKeyInfo).Methods("GET")
	router.HandleFunc("/system/sync-key", api.setSyncKey).Methods("PUT")
	router.HandleFunc("/system/sync-key", api.clearSyncKey).Methods("DELETE")
	router.HandleFunc("/system/sync-key/export", exportSyncKey).Methods("GET")
	router.HandleFunc("/system/decrypt", api.decryptBackup).Methods("POST", "GET")
	router.HandleFunc("/system/decrypt/index", api.backupIndex).Methods("POST", "DELETE")
	router.HandleFunc("/system/decrypt/upload", api.decryptUpload).Methods("POST")
	router.HandleFunc("/system/schedules", api.schedules).Methods("GET", "PUT")
	router.HandleFunc("/system/disks", api.diskInfo).Methods("GET")
	router.HandleFunc("/system/dirs", api.dirInfo).Methods("GET")
	router.HandleFunc("/system/dirs", api.createDirectory).Methods("POST")
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isAPIKeyRequest(r) {
				route := mux.CurrentRoute(r)
				if route == nil || route.GetName() != fileAPIReadRoute {
					jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	router.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIKeyRequest(r) {
			jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
			return
		}
		http.NotFound(w, r)
	})
	router.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIKeyRequest(r) {
			jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	api.router = router

	return api
}

type APIService struct {
	downloads sync.Map // decryptToken -> *temporaryDownload
	indexes   sync.Map // decryptToken -> *backupCatalog
	// Serialize key changes with bucket bindings and the start of manual backups.
	keyMu                sync.Mutex
	manualBackups        atomic.Int64
	ActiveEncryptedSyncs func() int64
	router               *mux.Router
	impl                 APIImpl
	policy               *fs.AccessPolicy
}

// TODO not sure does it work
func (s *APIService) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	s.router.ServeHTTP(writer, request)
}

// GetBuckets godoc
// @Summary      Get all buckets
// @Description  Get all buckets
// @Tags         Bucket
// @Produce      json
// @Success      200  {object}  []db.Bucket
// @Failure      400  {object}  Error
// @Failure      404  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets [get]
type apiBucket struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Size         int64  `json:"size"`
	MarkerStatus string `json:"markerStatus,omitempty"`
}

func redactBucket(b *db.Bucket) apiBucket {
	return apiBucket{
		ID:           b.ID,
		Name:         b.Name,
		Description:  b.Description,
		Size:         b.Size,
		MarkerStatus: b.MarkerStatus,
	}
}

func (s *APIService) getBuckets(writer http.ResponseWriter, request *http.Request) {
	buckets, err := s.impl.ListBucket()
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	if isAPIKeyRequest(request) {
		redacted := make([]apiBucket, 0, len(buckets))
		for _, b := range buckets {
			redacted = append(redacted, redactBucket(b))
		}
		JSONResponse(redacted, writer)
		return
	}
	JSONResponse(buckets, writer)
}

// GetBucket godoc
// @Summary      get a bucket
// @Description  get a bucket
// @Tags         Bucket
// @Produce      json
// @Param        id  path  int  true  "id"
// @Success      200  {object}  db.Bucket
// @Failure      400  {object}  Error
// @Failure      404  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets/{key} [get]
func (s *APIService) getBucket(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	bucket, err := s.impl.GetBucket(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	setMarkerStatus(bucket)
	if isAPIKeyRequest(request) {
		JSONResponse(redactBucket(bucket), writer)
		return
	}
	JSONResponse(bucket, writer)
}

func validateFolderName(name string) bool {
	// we check the union of invalid characters for windows and linux
	for _, c := range `/\:*?"<>|` {
		if strings.ContainsRune(name, c) {
			return false
		}
	}

	return true
}

// PostBucket godoc
// @Summary      Create a bucket
// @Description  Create a bucket
// @Tags         Bucket
// @Accept       json
// @Produce      json
// @Param        bucket  body  db.Bucket  true  "bucket"
// @Success      200  {object}  db.Bucket
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets [post]
func (s *APIService) postBucket(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		db.Bucket
		MarkerConfirmation string `json:"markerConfirmation"`
	}
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}
	err = json.Unmarshal(raw, &input)
	if err != nil {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	if !validateFolderName(input.Name) {
		ErrorResponse(ErrInvalidBucketName, writer)
		return
	}

	if input.Location == "" {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	err = s.saveBucket(&input.Bucket, func(bucket *db.Bucket) error {
		return s.impl.RegisterBucket(bucket, input.MarkerConfirmation)
	})
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(input.Bucket, writer)
}

// PutBucket godoc
// @Summary      Update a bucket
// @Description  Update a bucket
// @Tags         Bucket
// @Accept       json
// @Produce      json
// @Param        id  path  int  true  "bucket id"
// @Param        bucket  body  db.Bucket  true  "bucket"
// @Success      200  {object}  db.Bucket
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets/{id} [put]
func (s *APIService) putBucket(writer http.ResponseWriter, request *http.Request) {
	defer request.Body.Close()

	id, err := strconv.Atoi(mux.Vars(request)["id"])
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}
	var bucket db.Bucket
	if err = json.NewDecoder(request.Body).Decode(&bucket); err != nil || (bucket.ID != 0 && bucket.ID != id) {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}
	bucket.ID = id

	if !validateFolderName(bucket.Name) {
		ErrorResponse(ErrInvalidBucketName, writer)
		return
	}
	err = s.saveBucket(&bucket, s.impl.UpdateBucket)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(bucket, writer)
}

// DeleteBucket godoc
// @Summary      Delete a bucket
// @Description  Delete a bucket
// @Tags         Bucket
// @Produce      json
// @Param        id  path  int  true  "bucket id"
// @Success      200  {object}  nil
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets/{id} [delete]
func (s *APIService) deleteBucket(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	s.keyMu.Lock()
	err = s.impl.DeleteBucket(id)
	s.keyMu.Unlock()
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(nil, writer)
}

// FileInfo godoc
// @Summary      Get file info
// @Description  Get file info in the bucket, this api is used to get webdavFile info and list all files in the dir
// @Tags         Bucket
// @Produce      json
// @Param        id  path  string  true  "bucket id"
// @Param        file  query  string  true  "file name"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /buckets/{id}/file [get]
func (s *APIService) fileInfo(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	info, err := s.impl.FileInfo(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writeFileInfo(info, writer)
}

func (s *APIService) fileInfoByPath(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	path := request.URL.Query().Get("file")
	info, err := s.impl.FileByPath(id, path)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writeFileInfo(info, writer)
}

type Disk struct {
	UsageStat     disk.UsageStat     `json:"usageStat"`
	PartitionStat disk.PartitionStat `json:"partitionStat"`
}

// DiskInfo godoc
// @Summary      Get disk info
// @Description  Get disk info by partitions
// @Tags         System
// @Produce      json
// @Success      200  {object}  []Disk
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /system/disks [get]
func (s *APIService) diskInfo(writer http.ResponseWriter, request *http.Request) {
	disks, err := s.impl.DiskInfo()
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(disks, writer)
}

// DirInfo godoc
// @Summary      Get system dir info
// @Description  Get system dir info
// @Tags         System
// @Produce      json
// @Param        path  query  string  true  "dir path"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  Error
// @Failure      500  {object}  Error
// @Router       /system/dirs [get]
func (s *APIService) dirInfo(writer http.ResponseWriter, request *http.Request) {
	root := request.URL.Query().Get("path")
	res := make(map[string]interface{})
	dirs, err := s.impl.DirInfo(root)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	res["files"] = dirs
	if s.policy != nil && s.policy.Restricted() {
		res["restricted"] = true
		res["parent"] = s.policy.ParentDir(root)
	}
	if request.URL.Query().Get("include") == "bin" {
		objects, err := encryptedFiles(root, s.policy)
		if err != nil {
			ErrorResponse(err, writer)
			return
		}
		res["objects"] = objects
	}
	res["sep"] = fs.Sep
	JSONResponse(res, writer)
}

func (s *APIService) postSettings(writer http.ResponseWriter, request *http.Request) {
	defer request.Body.Close()

	var set settings.Setting
	err := json.NewDecoder(request.Body).Decode(&set)
	if err != nil {
		ErrorResponse(ErrInvalidParam, writer)
		return
	}

	for _, item := range set.Items {
		if item == nil {
			ErrorResponse(ErrInvalidParam, writer)
			return
		}
		if set.Group == "Sync" && item.Key == "key" {
			ErrorResponse(NewHTTPError(409, 409, "请在密钥管理中操作全局密钥。"), writer)
			return
		}
	}
	err = s.impl.UpdateSetting(&set)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(set, writer)
}

func (s *APIService) getSettings(writer http.ResponseWriter, request *http.Request) {
	set, err := s.impl.GetSettings()
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(set, writer)
}

func (s *APIService) search(writer http.ResponseWriter, request *http.Request) {
	key := request.URL.Query().Get("key")
	files, err := s.impl.Search(key)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	JSONResponse(files, writer)
}

// JSONResponse returns a JSON response with the code 200
func JSONResponse(data any, w http.ResponseWriter) {
	jsonResponse(http.StatusOK, data, w)
}

func jsonResponse(code int, data any, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	err := json.NewEncoder(w).Encode(data)
	if err != nil {
		// TODO return error
		return
	}
}

type Error struct {
	httpCode           int    `json:"-"`
	Err                string `json:"error"`
	Code               int    `json:"code"`
	MarkerConfirmation string `json:"markerConfirmation,omitempty"`
}

func (e *Error) Error() string {
	return e.Err
}

func NewHTTPError(httpCode, code int, err string) *Error {
	return &Error{
		httpCode: httpCode,
		Err:      err,
		Code:     code,
	}
}

var (
	ErrInvalidParam      = NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid param")
	ErrInvalidBucketName = NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid bucket name")
	ErrNotFound          = NewHTTPError(http.StatusNotFound, http.StatusNotFound, "not found")
)

// ErrorResponse returns a Error response with the code 500
func ErrorResponse(err error, writer http.ResponseWriter) {
	var he *Error
	if errors.Is(err, sql.ErrNoRows) {
		jsonResponse(http.StatusNotFound, ErrNotFound, writer)
	} else if errors.Is(err, fs.ErrPathNotAllowed) || errors.Is(err, fs.ErrSystemPathDenied) {
		jsonResponse(http.StatusForbidden, pathNotAllowedError(), writer)
	} else if errors.Is(err, fs.ErrBucketOffline) || errors.Is(err, fs.ErrFileChanging) {
		jsonResponse(http.StatusConflict, NewHTTPError(409, 409, err.Error()), writer)
	} else if errors.As(err, &he) {
		jsonResponse(he.httpCode, he, writer)
	} else {
		jsonResponse(http.StatusInternalServerError, &Error{
			Err:  err.Error(),
			Code: http.StatusInternalServerError,
		}, writer)
	}
}
