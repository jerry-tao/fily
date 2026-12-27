package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/zeebo/xxh3"
)

const (
	defaultUploadChunkSize = 4 << 20  // 4 MiB
	maxUploadChunkSize     = 32 << 20 // 32 MiB
	minUploadChunkSize     = 64 << 10 // 64 KiB
	maxUploadTotalSize     = 64 << 30 // 64 GiB
	maxUploadTotalChunks   = 16384
	uploadSessionTTL       = 24 * time.Hour
	maxBackupCheckBatch    = 500
)

// MobileBackupStore is the subset of database methods needed for mobile backup dedup and uploads.
type MobileBackupStore interface {
	db.FileChecksumStore
	GetBucket(id int) (*db.Bucket, error)
}

type backupCheckRequest struct {
	BucketID int               `json:"bucketId"`
	Items    []backupCheckItem `json:"items"`
}

type backupCheckItem struct {
	ClientKey  string `json:"clientKey"`
	TargetPath string `json:"targetPath"`
	Size       int64  `json:"size"`
	Checksum   string `json:"checksum"`
}

type backupCheckResult struct {
	ClientKey    string `json:"clientKey"`
	Status       string `json:"status"` // "exists" | "missing" | "conflict"
	ExistingPath string `json:"existingPath,omitempty"`
	ResolvedPath string `json:"resolvedPath,omitempty"`
}

type backupCheckResponse struct {
	Results []backupCheckResult `json:"results"`
}

type uploadInitRequest struct {
	BucketID   int    `json:"bucketId"`
	TargetPath string `json:"targetPath"`
	TotalSize  int64  `json:"totalSize"`
	ChunkSize  int64  `json:"chunkSize"`
	Checksum   string `json:"checksum"`
	ModTime    int64  `json:"modTime"`
	Mkdirp     bool   `json:"mkdirp"`
	AutoRename bool   `json:"autoRename"`
}

type uploadSessionMeta struct {
	UploadID    string    `json:"uploadId"`
	BucketID    int       `json:"bucketId"`
	BucketName  string    `json:"bucketName"`
	TargetPath  string    `json:"targetPath"`
	TotalSize   int64     `json:"totalSize"`
	ChunkSize   int64     `json:"chunkSize"`
	TotalChunks int       `json:"totalChunks"`
	Checksum    string    `json:"checksum"`
	ModTime     int64     `json:"modTime"`
	Mkdirp      bool      `json:"mkdirp"`
	AutoRename  bool      `json:"autoRename"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type uploadSessionResponse struct {
	UploadID       string `json:"uploadId"`
	BucketID       int    `json:"bucketId"`
	TargetPath     string `json:"targetPath"`
	TotalSize      int64  `json:"totalSize"`
	ChunkSize      int64  `json:"chunkSize"`
	TotalChunks    int    `json:"totalChunks"`
	UploadedChunks []int  `json:"uploadedChunks"`
	UploadedBytes  int64  `json:"uploadedBytes"`
}

type uploadCompleteResponse struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Checksum string `json:"checksum"`
}

// MobileBackupService provides deduplication checks and resumable chunked uploads
// for mobile photo/video backup clients.
type MobileBackupService struct {
	fs        fs.FileSystem
	store     MobileBackupStore
	uploadDir string
	mu        sync.Mutex
}

func NewMobileBackupService(filesystem fs.FileSystem, store MobileBackupStore, dataRoot string) *MobileBackupService {
	uploadDir := filepath.Join(dataRoot, "tmp", "mobile_uploads")
	return &MobileBackupService{
		fs:        filesystem,
		store:     store,
		uploadDir: uploadDir,
	}
}

func (s *MobileBackupService) BackupRoutes() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/check", s.handleCheck).Methods(http.MethodPost)
	return r
}

func (s *MobileBackupService) UploadRoutes() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/init", s.handleUploadInit).Methods(http.MethodPost)
	r.HandleFunc("/{uploadId}", s.handleUploadStatus).Methods(http.MethodGet)
	r.HandleFunc("/{uploadId}", s.handleUploadCancel).Methods(http.MethodDelete)
	r.HandleFunc("/{uploadId}/chunks/{index:[0-9]+}", s.handleUploadChunk).Methods(http.MethodPut)
	r.HandleFunc("/{uploadId}/complete", s.handleUploadComplete).Methods(http.MethodPost)
	return r
}

func (s *MobileBackupService) CleanupExpired(maxAge time.Duration) {
	if maxAge <= 0 {
		maxAge = uploadSessionTTL
	}
	entries, err := os.ReadDir(s.uploadDir)
	if err != nil {
		return
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sessionPath := filepath.Join(s.uploadDir, entry.Name())
		meta, err := readUploadMeta(sessionPath)
		if err != nil {
			info, statErr := entry.Info()
			if statErr == nil && info.ModTime().Before(cutoff) {
				_ = os.RemoveAll(sessionPath)
			}
			continue
		}
		if meta.UpdatedAt.Before(cutoff) {
			_ = os.RemoveAll(sessionPath)
		}
	}
}

func (s *MobileBackupService) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req backupCheckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	if req.BucketID <= 0 || len(req.Items) == 0 || len(req.Items) > maxBackupCheckBatch {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	bucket, err := s.store.GetBucket(req.BucketID)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	checksums, err := s.store.FileChecksums(req.BucketID)
	if err != nil {
		ErrorResponse(err, w)
		return
	}

	type unhashedCandidate struct {
		normPath string
		info     db.FileChecksum
	}

	byChecksumSize := make(map[string][]string, len(checksums))
	byPath := make(map[string]db.FileChecksum, len(checksums))
	occupied := make(map[string]struct{}, len(checksums))
	unhashedBySize := make(map[int64][]unhashedCandidate)

	for rel, info := range checksums {
		norm := normalizeBucketFilePath(rel)
		byPath[norm] = info
		occupied[norm] = struct{}{}
		if len(info.Checksum) == 16 {
			key := strings.ToLower(info.Checksum) + ":" + strconv.FormatInt(info.Size, 10)
			byChecksumSize[key] = append(byChecksumSize[key], norm)
		} else {
			unhashedBySize[info.Size] = append(unhashedBySize[info.Size], unhashedCandidate{
				normPath: norm,
				info:     info,
			})
		}
	}

	// Verify a candidate indexed path still exists on disk, is online, has matching size,
	// and whose actual on-disk file version corresponds to the expected checksum.
	verifyIndexedMatch := func(normPath, expectedChecksum string, expectedSize int64) bool {
		info, ok := byPath[normPath]
		if !ok {
			return false
		}
		diskPath := filepath.Join(bucket.Location, filepath.FromSlash(strings.TrimPrefix(normPath, "/")))
		stat, statErr := os.Stat(diskPath)
		if statErr != nil || !stat.Mode().IsRegular() || stat.Size() != expectedSize {
			return false
		}
		if !info.ModTime.IsZero() && stat.ModTime().Unix() == info.ModTime.Unix() && strings.EqualFold(info.Checksum, expectedChecksum) {
			return true
		}
		sumBytes, hashErr := fs.HashFileVersion(diskPath, stat)
		if hashErr != nil || len(sumBytes) != 8 {
			return false
		}
		sumHex := hex.EncodeToString(sumBytes)
		info.Checksum = sumHex
		info.Size = stat.Size()
		info.ModTime = stat.ModTime()
		byPath[normPath] = info
		_ = s.store.SaveFileChecksum(&db.File{
			ID:       info.ID,
			BucketID: req.BucketID,
			Path:     normPath,
			Size:     stat.Size(),
			ModTime:  stat.ModTime(),
		}, sumBytes)
		return strings.EqualFold(sumHex, expectedChecksum)
	}

	findVerifiedMatch := func(normChecksum string, size int64) (string, bool) {
		key := normChecksum + ":" + strconv.FormatInt(size, 10)
		for _, candidatePath := range byChecksumSize[key] {
			if verifyIndexedMatch(candidatePath, normChecksum, size) {
				return candidatePath, true
			}
		}
		return "", false
	}

	// On-demand hash any unhashed files in the bucket that share the exact size of an incoming item,
	// and cache the computed XXH3-64 digest back to SQLite (matching Fily's lazy hashing policy).
	ensureSizeHashed := func(size int64) {
		candidates := unhashedBySize[size]
		if len(candidates) == 0 {
			return
		}
		delete(unhashedBySize, size)
		for _, cand := range candidates {
			diskPath := filepath.Join(bucket.Location, filepath.FromSlash(strings.TrimPrefix(cand.normPath, "/")))
			stat, statErr := os.Stat(diskPath)
			if statErr != nil || !stat.Mode().IsRegular() || stat.Size() != cand.info.Size {
				continue
			}
			sumBytes, hashErr := fs.HashFileVersion(diskPath, stat)
			if hashErr != nil || len(sumBytes) != 8 {
				continue
			}
			sumHex := hex.EncodeToString(sumBytes)
			cand.info.Checksum = sumHex
			cand.info.ModTime = stat.ModTime()
			byPath[cand.normPath] = cand.info
			key := sumHex + ":" + strconv.FormatInt(cand.info.Size, 10)
			byChecksumSize[key] = append(byChecksumSize[key], cand.normPath)
			_ = s.store.SaveFileChecksum(&db.File{
				ID:       cand.info.ID,
				BucketID: req.BucketID,
				Path:     cand.normPath,
				Size:     cand.info.Size,
				ModTime:  stat.ModTime(),
			}, sumBytes)
		}
	}

	results := make([]backupCheckResult, 0, len(req.Items))
	for _, item := range req.Items {
		normTarget := normalizeBucketFilePath(item.TargetPath)
		normChecksum := strings.ToLower(strings.TrimSpace(item.Checksum))

		if normChecksum != "" {
			if existingPath, ok := findVerifiedMatch(normChecksum, item.Size); ok {
				results = append(results, backupCheckResult{
					ClientKey:    item.ClientKey,
					Status:       "exists",
					ExistingPath: existingPath,
					ResolvedPath: existingPath,
				})
				continue
			}
			ensureSizeHashed(item.Size)
			if existingPath, ok := findVerifiedMatch(normChecksum, item.Size); ok {
				results = append(results, backupCheckResult{
					ClientKey:    item.ClientKey,
					Status:       "exists",
					ExistingPath: existingPath,
					ResolvedPath: existingPath,
				})
				continue
			}
		}

		existing, existsAtPath := byPath[normTarget]
		if !existsAtPath {
			if _, takenInBatch := occupied[normTarget]; !takenInBatch {
				occupied[normTarget] = struct{}{}
				results = append(results, backupCheckResult{
					ClientKey:    item.ClientKey,
					Status:       "missing",
					ResolvedPath: normTarget,
				})
				continue
			}
			resolved := nextAvailablePath(normTarget, occupied)
			occupied[resolved] = struct{}{}
			results = append(results, backupCheckResult{
				ClientKey:    item.ClientKey,
				Status:       "conflict",
				ExistingPath: normTarget,
				ResolvedPath: resolved,
			})
			continue
		}

		// File exists at targetPath.
		if existing.Size == item.Size &&
			(normChecksum == "" || strings.EqualFold(existing.Checksum, normChecksum)) {
			results = append(results, backupCheckResult{
				ClientKey:    item.ClientKey,
				Status:       "exists",
				ExistingPath: normTarget,
				ResolvedPath: normTarget,
			})
			continue
		}

		resolved := nextAvailablePath(normTarget, occupied)
		occupied[resolved] = struct{}{}
		results = append(results, backupCheckResult{
			ClientKey:    item.ClientKey,
			Status:       "conflict",
			ExistingPath: normTarget,
			ResolvedPath: resolved,
		})
	}

	JSONResponse(backupCheckResponse{Results: results}, w)
}

func nextAvailablePath(targetPath string, occupied map[string]struct{}) string {
	dir := path.Dir(targetPath)
	base := path.Base(targetPath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 10000; i++ {
		candidate := path.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, exists := occupied[candidate]; !exists {
			return candidate
		}
	}
	return path.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixNano(), ext))
}

func (s *MobileBackupService) handleUploadInit(w http.ResponseWriter, r *http.Request) {
	var req uploadInitRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	if req.BucketID <= 0 || req.TotalSize < 0 || req.TotalSize > maxUploadTotalSize || strings.TrimSpace(req.TargetPath) == "" {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	bucket, err := s.store.GetBucket(req.BucketID)
	if err != nil {
		ErrorResponse(err, w)
		return
	}

	chunkSize := req.ChunkSize
	if chunkSize <= 0 {
		chunkSize = defaultUploadChunkSize
	}
	if chunkSize < minUploadChunkSize || chunkSize > maxUploadChunkSize {
		ErrorResponse(ErrInvalidParam, w)
		return
	}

	targetPath := normalizeBucketFilePath(req.TargetPath)
	if targetPath == "/" {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	normChecksum := strings.ToLower(strings.TrimSpace(req.Checksum))
	if normChecksum != "" {
		if b, err := hex.DecodeString(normChecksum); err != nil || len(b) != 8 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
	}

	totalChunks := int((req.TotalSize + chunkSize - 1) / chunkSize)
	if req.TotalSize == 0 {
		totalChunks = 1
	}
	if totalChunks <= 0 || totalChunks > maxUploadTotalChunks {
		ErrorResponse(ErrInvalidParam, w)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.uploadDir, 0o755); err != nil {
		ErrorResponse(err, w)
		return
	}

	// Reuse an existing in-progress session with the same target + size + chunkSize + checksum.
	if existing, ok := s.findReusableSessionLocked(req.BucketID, targetPath, req.TotalSize, chunkSize, normChecksum); ok {
		existing.UpdatedAt = time.Now().UTC()
		_ = writeUploadMeta(s.sessionDir(existing.UploadID), existing)
		chunks, bytes := listUploadedChunks(s.sessionDir(existing.UploadID), existing.TotalChunks)
		JSONResponse(uploadSessionResponse{
			UploadID:       existing.UploadID,
			BucketID:       existing.BucketID,
			TargetPath:     existing.TargetPath,
			TotalSize:      existing.TotalSize,
			ChunkSize:      existing.ChunkSize,
			TotalChunks:    existing.TotalChunks,
			UploadedChunks: chunks,
			UploadedBytes:  bytes,
		}, w)
		return
	}

	uploadID, err := newUploadID()
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	now := time.Now().UTC()
	meta := uploadSessionMeta{
		UploadID:    uploadID,
		BucketID:    bucket.ID,
		BucketName:  bucket.Name,
		TargetPath:  targetPath,
		TotalSize:   req.TotalSize,
		ChunkSize:   chunkSize,
		TotalChunks: totalChunks,
		Checksum:    normChecksum,
		ModTime:     req.ModTime,
		Mkdirp:      req.Mkdirp,
		AutoRename:  req.AutoRename,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	dir := s.sessionDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		ErrorResponse(err, w)
		return
	}
	if err := writeUploadMeta(dir, meta); err != nil {
		_ = os.RemoveAll(dir)
		ErrorResponse(err, w)
		return
	}

	JSONResponse(uploadSessionResponse{
		UploadID:       meta.UploadID,
		BucketID:       meta.BucketID,
		TargetPath:     meta.TargetPath,
		TotalSize:      meta.TotalSize,
		ChunkSize:      meta.ChunkSize,
		TotalChunks:    meta.TotalChunks,
		UploadedChunks: []int{},
		UploadedBytes:  0,
	}, w)
}

func (s *MobileBackupService) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	uploadID := mux.Vars(r)["uploadId"]
	if !validUploadID(uploadID) {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	dir := s.sessionDir(uploadID)
	meta, err := readUploadMeta(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			jsonResponse(http.StatusNotFound, Error{Code: http.StatusNotFound, Err: "上传会话不存在或已过期"}, w)
			return
		}
		ErrorResponse(err, w)
		return
	}
	chunks, bytes := listUploadedChunks(dir, meta.TotalChunks)
	JSONResponse(uploadSessionResponse{
		UploadID:       meta.UploadID,
		BucketID:       meta.BucketID,
		TargetPath:     meta.TargetPath,
		TotalSize:      meta.TotalSize,
		ChunkSize:      meta.ChunkSize,
		TotalChunks:    meta.TotalChunks,
		UploadedChunks: chunks,
		UploadedBytes:  bytes,
	}, w)
}

func (s *MobileBackupService) handleUploadChunk(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	uploadID := vars["uploadId"]
	if !validUploadID(uploadID) {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	index, err := strconv.Atoi(vars["index"])
	if err != nil || index < 0 {
		ErrorResponse(ErrInvalidParam, w)
		return
	}

	dir := s.sessionDir(uploadID)
	meta, err := readUploadMeta(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			jsonResponse(http.StatusNotFound, Error{Code: http.StatusNotFound, Err: "上传会话不存在或已过期"}, w)
			return
		}
		ErrorResponse(err, w)
		return
	}
	if index >= meta.TotalChunks {
		ErrorResponse(ErrInvalidParam, w)
		return
	}

	expectedSize := expectedChunkSize(meta, index)
	tmpPath := filepath.Join(dir, fmt.Sprintf("%d.part.tmp", index))
	partPath := filepath.Join(dir, fmt.Sprintf("%d.part", index))

	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		ErrorResponse(err, w)
		return
	}

	hasher := xxh3.New()
	limited := io.LimitReader(r.Body, expectedSize+1)
	written, copyErr := io.Copy(io.MultiWriter(out, hasher), limited)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			ErrorResponse(copyErr, w)
		} else {
			ErrorResponse(closeErr, w)
		}
		return
	}
	if written != expectedSize {
		_ = os.Remove(tmpPath)
		jsonResponse(http.StatusBadRequest, Error{
			Code: http.StatusBadRequest,
			Err:  fmt.Sprintf("分片大小不匹配：期望 %d 字节，实际 %d 字节", expectedSize, written),
		}, w)
		return
	}

	if wantChecksum := strings.TrimSpace(r.Header.Get("Content-Checksum")); wantChecksum != "" {
		gotChecksum := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(wantChecksum, gotChecksum) {
			_ = os.Remove(tmpPath)
			jsonResponse(http.StatusBadRequest, Error{Code: http.StatusBadRequest, Err: "分片校验和不匹配"}, w)
			return
		}
	}

	if err := os.Rename(tmpPath, partPath); err != nil {
		_ = os.Remove(tmpPath)
		ErrorResponse(err, w)
		return
	}

	s.mu.Lock()
	meta.UpdatedAt = time.Now().UTC()
	_ = writeUploadMeta(dir, meta)
	s.mu.Unlock()

	JSONResponse(map[string]any{
		"index": index,
		"size":  written,
	}, w)
}

func (s *MobileBackupService) handleUploadComplete(w http.ResponseWriter, r *http.Request) {
	uploadID := mux.Vars(r)["uploadId"]
	if !validUploadID(uploadID) {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	dir := s.sessionDir(uploadID)
	meta, err := readUploadMeta(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			jsonResponse(http.StatusNotFound, Error{Code: http.StatusNotFound, Err: "上传会话不存在或已过期"}, w)
			return
		}
		ErrorResponse(err, w)
		return
	}

	for i := 0; i < meta.TotalChunks; i++ {
		partPath := filepath.Join(dir, fmt.Sprintf("%d.part", i))
		info, err := os.Stat(partPath)
		if err != nil {
			jsonResponse(http.StatusBadRequest, Error{
				Code: http.StatusBadRequest,
				Err:  fmt.Sprintf("缺少分片 %d", i),
			}, w)
			return
		}
		if info.Size() != expectedChunkSize(meta, i) {
			jsonResponse(http.StatusBadRequest, Error{
				Code: http.StatusBadRequest,
				Err:  fmt.Sprintf("分片 %d 大小不完整", i),
			}, w)
			return
		}
	}

	actorFS := fs.WithActor(s.fs, fileActor(r, "mobile"))
	virtualPath := "/" + meta.BucketName + meta.TargetPath
	if meta.Mkdirp {
		parentRel := path.Dir(meta.TargetPath)
		if parentRel != "/" && parentRel != "." && parentRel != "" {
			if err := actorFS.MkdirAll("/"+meta.BucketName+parentRel, 0o755); err != nil {
				log.Error("mobile upload mkdirp:", err)
				ErrorResponse(err, w)
				return
			}
		}
	}

	targetFile, finalVirtualPath, err := openTargetUploadFile(actorFS, meta.BucketName, meta.TargetPath, meta.AutoRename)
	if errors.Is(err, os.ErrExist) {
		jsonResponse(http.StatusConflict, Error{Code: http.StatusConflict, Err: "目标文件已存在"}, w)
		return
	}
	if err != nil {
		log.Error("mobile upload open target:", err)
		ErrorResponse(err, w)
		return
	}

	committed := false
	defer func() {
		if !committed {
			_ = fs.DiscardFile(targetFile)
		}
	}()

	hasher := xxh3.New()
	var totalWritten int64
	for i := 0; i < meta.TotalChunks; i++ {
		partPath := filepath.Join(dir, fmt.Sprintf("%d.part", i))
		partFile, err := os.Open(partPath)
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		n, copyErr := targetFile.ReadFrom(io.TeeReader(partFile, hasher))
		_ = partFile.Close()
		if copyErr != nil {
			ErrorResponse(copyErr, w)
			return
		}
		totalWritten += n
	}

	if totalWritten != meta.TotalSize {
		jsonResponse(http.StatusBadRequest, Error{Code: http.StatusBadRequest, Err: "合并后文件大小与预期不符"}, w)
		return
	}

	sum := hasher.Sum(nil)
	sumHex := hex.EncodeToString(sum)
	if meta.Checksum != "" && !strings.EqualFold(meta.Checksum, sumHex) {
		jsonResponse(http.StatusBadRequest, Error{Code: http.StatusBadRequest, Err: "文件完整性校验失败"}, w)
		return
	}

	targetFile.SetChecksum(sum)
	targetFile.SetSize(totalWritten)
	committed = true
	if err := targetFile.Close(); err != nil {
		if errors.Is(err, os.ErrExist) {
			jsonResponse(http.StatusConflict, Error{Code: http.StatusConflict, Err: "目标文件已存在"}, w)
			return
		}
		log.Error("mobile upload commit:", err)
		ErrorResponse(err, w)
		return
	}

	_ = os.RemoveAll(dir)
	_ = virtualPath

	JSONResponse(uploadCompleteResponse{
		Path:     finalVirtualPath,
		Size:     totalWritten,
		Checksum: sumHex,
	}, w)
}

func openTargetUploadFile(filesystem fs.FileSystem, bucketName, targetRel string, autoRename bool) (fs.File, string, error) {
	candidateRel := targetRel
	dir := path.Dir(targetRel)
	base := path.Base(targetRel)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	maxAttempts := 1
	if autoRename {
		maxAttempts = 100
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			candidateRel = path.Join(dir, fmt.Sprintf("%s_%d%s", stem, attempt, ext))
		}
		vpath := "/" + bucketName + candidateRel
		f, err := filesystem.OpenFile(vpath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o666)
		if err == nil {
			return f, vpath, nil
		}
		if !errors.Is(err, os.ErrExist) || !autoRename {
			return nil, "", err
		}
	}
	return nil, "", os.ErrExist
}

func (s *MobileBackupService) handleUploadCancel(w http.ResponseWriter, r *http.Request) {
	uploadID := mux.Vars(r)["uploadId"]
	if !validUploadID(uploadID) {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	_ = os.RemoveAll(s.sessionDir(uploadID))
	w.WriteHeader(http.StatusNoContent)
}

func (s *MobileBackupService) sessionDir(uploadID string) string {
	return filepath.Join(s.uploadDir, uploadID)
}

func (s *MobileBackupService) findReusableSessionLocked(bucketID int, targetPath string, totalSize, chunkSize int64, checksum string) (uploadSessionMeta, bool) {
	entries, err := os.ReadDir(s.uploadDir)
	if err != nil {
		return uploadSessionMeta{}, false
	}
	cutoff := time.Now().UTC().Add(-uploadSessionTTL)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		meta, err := readUploadMeta(filepath.Join(s.uploadDir, entry.Name()))
		if err != nil || meta.UpdatedAt.Before(cutoff) {
			continue
		}
		if meta.BucketID == bucketID &&
			meta.TargetPath == targetPath &&
			meta.TotalSize == totalSize &&
			meta.ChunkSize == chunkSize &&
			meta.Checksum == checksum {
			return meta, true
		}
	}
	return uploadSessionMeta{}, false
}

func expectedChunkSize(meta uploadSessionMeta, index int) int64 {
	if meta.TotalSize == 0 {
		return 0
	}
	if index < meta.TotalChunks-1 {
		return meta.ChunkSize
	}
	rem := meta.TotalSize % meta.ChunkSize
	if rem == 0 {
		return meta.ChunkSize
	}
	return rem
}

func listUploadedChunks(dir string, totalChunks int) ([]int, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []int{}, 0
	}
	chunks := make([]int, 0, len(entries))
	var totalBytes int64
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".part") {
			continue
		}
		idxStr := strings.TrimSuffix(name, ".part")
		idx, err := strconv.Atoi(idxStr)
		if err != nil || idx < 0 || idx >= totalChunks {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		chunks = append(chunks, idx)
		totalBytes += info.Size()
	}
	sort.Ints(chunks)
	return chunks, totalBytes
}

func newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validUploadID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func writeUploadMeta(dir string, meta uploadSessionMeta) error {
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "meta.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "meta.json"))
}

func readUploadMeta(dir string) (uploadSessionMeta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return uploadSessionMeta{}, err
	}
	var meta uploadSessionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return uploadSessionMeta{}, err
	}
	return meta, nil
}
