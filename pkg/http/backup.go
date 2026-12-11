package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
)

type backupRequest struct {
	Destination string                `json:"destination"`
	Encrypt     *synced.EncryptConfig `json:"encrypt,omitempty"` // Older clients may send the current global key.
}

type backupResult struct {
	Location string    `json:"location"`
	Time     time.Time `json:"time"`
}

func (s *APIService) backupBucket(w http.ResponseWriter, r *http.Request) {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	var input backupRequest
	if err != nil || id <= 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	bucket, err := s.impl.GetBucket(id)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	encrypt, err := s.beginManualBackup(input.Encrypt)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	defer s.manualBackups.Add(-1)
	result, err := createSnapshot(s.impl, bucket, input.Destination, encrypt)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	jsonResponse(http.StatusCreated, result, w)
}

func (s *APIService) beginManualBackup(requested *synced.EncryptConfig) (synced.EncryptConfig, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	key, err := settings.SyncKey()
	if err != nil {
		return synced.EncryptConfig{}, err
	}
	if key == "" {
		return synced.EncryptConfig{}, errSyncKeyMissing
	}
	if requested != nil && requested.Key != key {
		return synced.EncryptConfig{}, NewHTTPError(400, 400, "手动备份必须使用当前全局密钥。")
	}
	s.manualBackups.Add(1)
	if requested != nil {
		return *requested, nil
	}
	return synced.EncryptConfig{Key: key}, nil
}

// Each run publishes a separate CLI-compatible snapshot under the supplied parent.
func createSnapshot(index db.FileChecksumStore, bucket *db.Bucket, destination string, encrypt synced.EncryptConfig) (*backupResult, error) {
	if !filepath.IsAbs(destination) {
		return nil, NewHTTPError(400, 400, "备份目录必须是服务器上的绝对路径")
	}
	parent, err := filepath.EvalSymlinks(destination)
	if err != nil {
		return nil, NewHTTPError(400, 400, "找不到备份目录，请选择服务器上已有的目录")
	}
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return nil, err
	}
	source, err := os.Stat(bucket.Location)
	if err != nil {
		return nil, err
	}
	if !source.IsDir() {
		return nil, errors.New("存储桶目录不可用")
	}
	// Compare filesystem identities so aliases and case-insensitive paths are
	// handled the same way as ordinary nested directories.
	for dir := parent; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || os.SameFile(info, source) {
			return nil, NewHTTPError(400, 400, "请选择存储桶以外的备份目录")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	stage, err := os.MkdirTemp(parent, ".fily-snapshot-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	service, err := synced.NewService(&synced.Config{
		Location: bucket.Location, MarkerID: &bucket.MarkerID,
		Encrypt: encrypt,
		Target:  []synced.Target{{Location: stage, Encrypted: true}},
	})
	if err != nil {
		return nil, NewHTTPError(400, 400, "恢复密钥无效，请使用 Fily 恢复配置")
	}
	if err := service.SyncBucket(index, bucket.ID); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	name := fmt.Sprintf("fily-%d-%s-%s", bucket.ID, now.Format("20060102T150405Z"), strings.TrimPrefix(filepath.Base(stage), ".fily-snapshot-"))
	location := filepath.Join(parent, name)
	if err := os.Rename(stage, location); err != nil {
		return nil, err
	}
	return &backupResult{Location: location, Time: now}, nil
}
