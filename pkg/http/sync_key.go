package http

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
)

var errSyncKeyMissing = NewHTTPError(409, 409, "尚未配置全局密钥，请先在设置中新建或导入。")

type bucketBinding struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type syncKeyInfo struct {
	Fingerprint      string          `json:"fingerprint"`
	EncryptedBuckets []bucketBinding `json:"encryptedBuckets"`
	ActiveBackups    int64           `json:"activeBackups"`
}

func keyFingerprint(key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func isEncrypted(b *db.Backup) bool { return b != nil && b.Encrypted }

func (s *APIService) keyInfo() (syncKeyInfo, error) {
	key, err := settings.SyncKey()
	if err != nil {
		return syncKeyInfo{}, err
	}
	buckets, err := s.impl.ListBucket()
	if err != nil {
		return syncKeyInfo{}, err
	}
	info := syncKeyInfo{Fingerprint: keyFingerprint(key), EncryptedBuckets: []bucketBinding{}, ActiveBackups: s.manualBackups.Load()}
	if s.ActiveEncryptedSyncs != nil {
		info.ActiveBackups += s.ActiveEncryptedSyncs()
	}
	for _, b := range buckets {
		if slices.ContainsFunc(b.Backups, isEncrypted) {
			info.EncryptedBuckets = append(info.EncryptedBuckets, bucketBinding{ID: b.ID, Name: b.Name})
		}
	}
	return info, nil
}

func (s *APIService) getSyncKeyInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.keyMu.Lock()
	info, err := s.keyInfo()
	s.keyMu.Unlock()
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(info, w)
}

func exportSyncKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key, err := settings.SyncKey()
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	if key == "" {
		ErrorResponse(errSyncKeyMissing, w)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="fily-sync-key.txt"`)
	_, _ = io.WriteString(w, key)
}

func (s *APIService) setSyncKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	if _, err := synced.NewBackupCipher(input.Key); err != nil {
		ErrorResponse(NewHTTPError(400, 400, "恢复密钥无效"), w)
		return
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	err := settings.UpdateSyncKey(func(current string) (string, error) {
		if current != "" {
			return "", NewHTTPError(409, 409, "已有全局密钥，必须先清空当前密钥才能新建或导入。")
		}
		return input.Key, nil
	})
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *APIService) clearSyncKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Fingerprint  string `json:"fingerprint"`
		Confirmation string `json:"confirmation"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil ||
		(input.Confirmation != "确认删除" && input.Confirmation != "DELETE") || input.Fingerprint == "" {
		ErrorResponse(NewHTTPError(400, 400, "请输入“确认删除”并确认当前密钥。"), w)
		return
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	info, err := s.keyInfo()
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	if len(info.EncryptedBuckets) > 0 {
		ErrorResponse(NewHTTPError(409, 409, "密钥正在使用中，请先到存储桶解除加密绑定。"), w)
		return
	}
	if info.ActiveBackups > 0 {
		ErrorResponse(NewHTTPError(409, 409, "请等待正在运行的加密备份结束后再清空密钥。"), w)
		return
	}
	err = settings.UpdateSyncKey(func(current string) (string, error) {
		if keyFingerprint(current) != input.Fingerprint {
			return "", NewHTTPError(409, 409, "当前密钥已变更，请重新核对指纹。")
		}
		return "", nil
	})
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *APIService) saveBucket(b *db.Bucket, save func(*db.Bucket) error) error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if slices.ContainsFunc(b.Backups, isEncrypted) {
		key, err := settings.SyncKey()
		if err != nil {
			return err
		}
		if key == "" {
			return errSyncKeyMissing
		}
	}
	return save(b)
}

func (s *APIService) unbindEncryption(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	bucket, err := s.impl.GetBucket(id)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	if slices.ContainsFunc(bucket.Backups, isEncrypted) {
		bucket.Backups = slices.DeleteFunc(bucket.Backups, isEncrypted)
		if err := s.impl.UpdateBucket(bucket); err != nil {
			ErrorResponse(err, w)
			return
		}
	}
	JSONResponse(bucket, w)
}
