package s3

import (
	"bytes"
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/rclone/gofakes3"
)

// TransferChecker optionally blocks writes/deletes while a cross-volume move is active.
type TransferChecker interface {
	CheckActiveSource(path string) error
}

type bucketObjectLister interface {
	ListBucketObjects(bucketID int, prefix string) ([]*db.File, error)
}

type fastBucketReader interface {
	GetBucketConfigByName(name string) (*db.Bucket, error)
	ListBucketConfigs() ([]*db.Bucket, error)
}

const (
	maxETagCacheEntries = 4096
	maxOnDemandMD5Size  = 32 << 20 // 32 MiB
)

type etagCacheKey struct {
	bucketID int
	key      string
	size     int64
	modNano  int64
}

type actorContextKey struct{}

func withActor(ctx context.Context, actor audit.Actor) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func actorFromContext(ctx context.Context) audit.Actor {
	if a, ok := ctx.Value(actorContextKey{}).(audit.Actor); ok && a.Source != "" {
		return a
	}
	return audit.Actor{Source: "s3"}
}

// Backend adapts Fily's database and virtual filesystem to gofakes3.Backend and
// gofakes3.MultipartBackend.
type Backend struct {
	db        db.Database
	fs        fs.FileSystem
	transfers TransferChecker

	mpMu    sync.Mutex
	uploads map[gofakes3.UploadID]*multipartUpload

	etagMu    sync.RWMutex
	etagCache map[etagCacheKey][]byte
}

var (
	_ gofakes3.Backend          = (*Backend)(nil)
	_ gofakes3.MultipartBackend = (*Backend)(nil)
)

func NewBackend(database db.Database, files fs.FileSystem, transfers TransferChecker) *Backend {
	return &Backend{
		db:        database,
		fs:        files,
		transfers: transfers,
		uploads:   make(map[gofakes3.UploadID]*multipartUpload),
		etagCache: make(map[etagCacheKey][]byte),
	}
}

func (b *Backend) scopedFS(ctx context.Context) fs.FileSystem {
	return fs.WithActor(b.fs, actorFromContext(ctx))
}

func (b *Backend) getBucketRecord(name string) (*db.Bucket, error) {
	if fast, ok := b.db.(fastBucketReader); ok {
		return fast.GetBucketConfigByName(name)
	}
	return b.db.GetBucketByName(name)
}

func (b *Backend) listBucketRecords() ([]*db.Bucket, error) {
	if fast, ok := b.db.(fastBucketReader); ok {
		return fast.ListBucketConfigs()
	}
	return b.db.ListBucket()
}

func (b *Backend) lookupBucket(name string) (*db.Bucket, error) {
	bucket, err := b.getBucketRecord(name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, db.ErrNotFound) {
			return nil, gofakes3.BucketNotFound(name)
		}
		return nil, err
	}
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		if errors.Is(err, fs.ErrBucketOffline) {
			return nil, gofakes3.ErrorMessage(gofakes3.ErrSlowDown, "bucket is offline")
		}
		return nil, err
	}
	return bucket, nil
}

func validateObjectKey(key string) (cleanKey string, isDirMarker bool, err error) {
	if key == "" || strings.ContainsRune(key, 0) || strings.ContainsRune(key, '\\') {
		return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "invalid object key")
	}
	if strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "invalid object key")
	}
	isDirMarker = strings.HasSuffix(key, "/")
	trimmed := strings.Trim(key, "/")
	if trimmed == "" {
		return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "invalid object key")
	}
	parts := strings.Split(trimmed, "/")
	for i, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "invalid object key")
		}
		if i == 0 && strings.EqualFold(seg, ".tmp") {
			return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "access to internal directory denied")
		}
		if i == 0 && seg == fs.BucketMarkerName {
			return "", false, gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "access to internal file denied")
		}
	}
	return strings.Join(parts, "/"), isDirMarker, nil
}

func virtualPath(bucket, key string) string {
	return "/" + bucket + "/" + key
}

func (b *Backend) ListBuckets(ctx context.Context) ([]gofakes3.BucketInfo, error) {
	buckets, err := b.listBucketRecords()
	if err != nil {
		return nil, err
	}
	out := make([]gofakes3.BucketInfo, 0, len(buckets))
	for _, bk := range buckets {
		created := time.Now().UTC()
		if info, err := os.Stat(bk.Location); err == nil {
			created = info.ModTime().UTC()
		}
		out = append(out, gofakes3.BucketInfo{
			Name:         bk.Name,
			CreationDate: gofakes3.NewContentTime(created),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (b *Backend) BucketExists(ctx context.Context, name string) (bool, error) {
	bucket, err := b.getBucketRecord(name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		if errors.Is(err, fs.ErrBucketOffline) {
			return false, gofakes3.ErrorMessage(gofakes3.ErrSlowDown, "bucket is offline")
		}
		return false, err
	}
	return true, nil
}

func (b *Backend) CreateBucket(ctx context.Context, name string) error {
	return gofakes3.ErrorMessage(gofakes3.ErrMethodNotAllowed, "buckets must be managed in Fily")
}

func (b *Backend) DeleteBucket(ctx context.Context, name string) error {
	return gofakes3.ErrorMessage(gofakes3.ErrMethodNotAllowed, "buckets must be managed in Fily")
}

func (b *Backend) listObjects(bucketID int, prefix string) ([]*db.File, error) {
	if lister, ok := b.db.(bucketObjectLister); ok {
		return lister.ListBucketObjects(bucketID, prefix)
	}
	all, err := b.db.IndexedFiles(bucketID)
	if err != nil {
		return nil, err
	}
	filtered := make([]*db.File, 0, len(all))
	p := "/" + strings.TrimPrefix(prefix, "/")
	for _, f := range all {
		if f.IsDir {
			continue
		}
		if prefix != "" && !strings.HasPrefix(f.Path, p) {
			continue
		}
		filtered = append(filtered, f)
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].Path < filtered[j].Path })
	return filtered, nil
}

func (b *Backend) ListBucket(ctx context.Context, name string, prefix *gofakes3.Prefix, page gofakes3.ListBucketPage) (*gofakes3.ObjectList, error) {
	bucket, err := b.lookupBucket(name)
	if err != nil {
		return nil, err
	}
	if prefix == nil {
		prefix = &gofakes3.Prefix{}
	}
	files, err := b.listObjects(bucket.ID, prefix.Prefix)
	if err != nil {
		return nil, err
	}

	result := gofakes3.NewObjectList()
	seenPrefixes := make(map[string]struct{})
	maxKeys := page.MaxKeys

	type entry struct {
		isPrefix bool
		key      string
		file     *db.File
	}
	entries := make([]entry, 0, len(files))
	for _, f := range files {
		key := strings.TrimPrefix(f.Path, "/")
		if key == "" || strings.HasPrefix(key, ".tmp/") || key == fs.BucketMarkerName {
			continue
		}
		var match gofakes3.PrefixMatch
		if !prefix.Match(key, &match) {
			continue
		}
		if match.CommonPrefix {
			if _, ok := seenPrefixes[match.MatchedPart]; ok {
				continue
			}
			seenPrefixes[match.MatchedPart] = struct{}{}
			entries = append(entries, entry{isPrefix: true, key: match.MatchedPart})
		} else {
			entries = append(entries, entry{isPrefix: false, key: key, file: f})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })

	count := int64(0)
	for _, e := range entries {
		if page.HasMarker && e.key <= page.Marker {
			continue
		}
		if maxKeys > 0 && count >= maxKeys {
			result.IsTruncated = true
			break
		}
		if e.isPrefix {
			result.AddPrefix(e.key)
		} else {
			etag := fileETag(e.file)
			result.Add(&gofakes3.Content{
				Key:          e.key,
				LastModified: gofakes3.NewContentTime(e.file.ModTime.UTC()),
				ETag:         etag,
				Size:         e.file.Size,
				StorageClass: gofakes3.StorageStandard,
			})
		}
		result.NextMarker = e.key
		count++
	}
	if !result.IsTruncated {
		result.NextMarker = ""
	}
	return result, nil
}

func (b *Backend) HeadObject(ctx context.Context, bucketName, objectName string) (*gofakes3.Object, error) {
	bucket, err := b.lookupBucket(bucketName)
	if err != nil {
		return nil, err
	}
	cleanKey, _, err := validateObjectKey(objectName)
	if err != nil {
		return nil, gofakes3.KeyNotFound(objectName)
	}
	info, err := b.scopedFS(ctx).Stat(virtualPath(bucket.Name, cleanKey))
	if err != nil {
		return nil, mapFSError(err, bucketName, objectName)
	}
	if info.IsDir() {
		return nil, gofakes3.KeyNotFound(objectName)
	}
	return b.objectMeta(bucket, cleanKey, info, io.NopCloser(bytes.NewReader(nil)), nil), nil
}

func (b *Backend) GetObject(ctx context.Context, bucketName, objectName string, rangeRequest *gofakes3.ObjectRangeRequest) (*gofakes3.Object, error) {
	bucket, err := b.lookupBucket(bucketName)
	if err != nil {
		return nil, err
	}
	cleanKey, _, err := validateObjectKey(objectName)
	if err != nil {
		return nil, gofakes3.KeyNotFound(objectName)
	}
	vpath := virtualPath(bucket.Name, cleanKey)
	sfs := b.scopedFS(ctx)
	info, err := sfs.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err, bucketName, objectName)
	}
	if info.IsDir() {
		return nil, gofakes3.KeyNotFound(objectName)
	}
	f, err := sfs.Open(vpath)
	if err != nil {
		return nil, mapFSError(err, bucketName, objectName)
	}

	rnge, err := rangeRequest.Range(info.Size())
	if err != nil {
		_ = f.Close()
		return nil, err
	}

	var contents io.ReadCloser = f
	if rnge != nil {
		if _, err := f.Seek(rnge.Start, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
		contents = &limitedReadCloser{
			Reader: io.LimitReader(f, rnge.Length),
			Closer: f,
		}
	}
	return b.objectMeta(bucket, cleanKey, info, contents, rnge), nil
}

func (b *Backend) PutObject(ctx context.Context, bucketName, key string, meta map[string]string, input io.Reader, size int64) (gofakes3.PutObjectResult, error) {
	bucket, err := b.lookupBucket(bucketName)
	if err != nil {
		return gofakes3.PutObjectResult{}, err
	}
	cleanKey, isDirMarker, err := validateObjectKey(key)
	if err != nil {
		return gofakes3.PutObjectResult{}, err
	}
	vpath := virtualPath(bucket.Name, cleanKey)
	sfs := b.scopedFS(ctx)

	if isDirMarker {
		// S3 clients often create 0-byte "dir/" placeholder objects.
		if _, err := io.Copy(io.Discard, input); err != nil {
			return gofakes3.PutObjectResult{}, err
		}
		if err := sfs.MkdirAll(vpath, 0o755); err != nil {
			return gofakes3.PutObjectResult{}, mapFSError(err, bucketName, key)
		}
		emptySum := md5.Sum(nil)
		return gofakes3.PutObjectResult{ETag: `"` + hex.EncodeToString(emptySum[:]) + `"`}, nil
	}

	if b.transfers != nil {
		if err := b.transfers.CheckActiveSource(vpath); err != nil {
			return gofakes3.PutObjectResult{}, gofakes3.ErrorMessage(gofakes3.ErrInternal, err.Error())
		}
	}

	if parent := path.Dir(cleanKey); parent != "." && parent != "/" {
		if err := sfs.MkdirAll(virtualPath(bucket.Name, parent), 0o755); err != nil {
			return gofakes3.PutObjectResult{}, mapFSError(err, bucketName, key)
		}
	}

	etag, md5Raw, err := writeStagedFile(sfs, vpath, input, size)
	if err != nil {
		return gofakes3.PutObjectResult{}, mapFSError(err, bucketName, key)
	}
	if info, statErr := sfs.Stat(vpath); statErr == nil {
		b.putCachedETag(bucket.ID, cleanKey, info.Size(), info.ModTime(), md5Raw)
	}
	return gofakes3.PutObjectResult{ETag: etag}, nil
}

func (b *Backend) DeleteObject(ctx context.Context, bucketName, objectName string) (gofakes3.ObjectDeleteResult, error) {
	bucket, err := b.lookupBucket(bucketName)
	if err != nil {
		return gofakes3.ObjectDeleteResult{}, err
	}
	cleanKey, _, err := validateObjectKey(objectName)
	if err != nil {
		// S3 DeleteObject is idempotent for missing keys.
		return gofakes3.ObjectDeleteResult{}, nil
	}
	vpath := virtualPath(bucket.Name, cleanKey)
	if b.transfers != nil {
		if err := b.transfers.CheckActiveSource(vpath); err != nil {
			return gofakes3.ObjectDeleteResult{}, gofakes3.ErrorMessage(gofakes3.ErrInternal, err.Error())
		}
	}
	sfs := b.scopedFS(ctx)
	info, err := sfs.Stat(vpath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, sql.ErrNoRows) {
			return gofakes3.ObjectDeleteResult{}, nil
		}
		return gofakes3.ObjectDeleteResult{}, mapFSError(err, bucketName, objectName)
	}
	if info.IsDir() {
		// Only remove empty directories when deleting a directory placeholder.
		dirPath := filepath.Join(bucket.Location, filepath.FromSlash(cleanKey))
		entries, readErr := os.ReadDir(dirPath)
		if readErr == nil && len(entries) > 0 {
			return gofakes3.ObjectDeleteResult{}, nil
		}
	}
	if err := sfs.RemoveAll(vpath); err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, sql.ErrNoRows) {
			return gofakes3.ObjectDeleteResult{}, nil
		}
		return gofakes3.ObjectDeleteResult{}, mapFSError(err, bucketName, objectName)
	}
	return gofakes3.ObjectDeleteResult{}, nil
}

func (b *Backend) DeleteMulti(ctx context.Context, bucketName string, objects ...string) (gofakes3.MultiDeleteResult, error) {
	if _, err := b.lookupBucket(bucketName); err != nil {
		return gofakes3.MultiDeleteResult{}, err
	}
	var res gofakes3.MultiDeleteResult
	for _, obj := range objects {
		if _, err := b.DeleteObject(ctx, bucketName, obj); err != nil {
			res.Error = append(res.Error, gofakes3.ErrorResult{
				Key:     obj,
				Code:    gofakes3.ErrInternal,
				Message: err.Error(),
			})
		} else {
			res.Deleted = append(res.Deleted, gofakes3.ObjectID{Key: obj})
		}
	}
	return res, nil
}

func (b *Backend) CopyObject(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string, meta map[string]string) (gofakes3.CopyObjectResult, error) {
	if _, err := b.lookupBucket(srcBucket); err != nil {
		return gofakes3.CopyObjectResult{}, err
	}
	dst, err := b.lookupBucket(dstBucket)
	if err != nil {
		return gofakes3.CopyObjectResult{}, err
	}
	cleanSrc, _, err := validateObjectKey(srcKey)
	if err != nil {
		return gofakes3.CopyObjectResult{}, gofakes3.KeyNotFound(srcKey)
	}
	cleanDst, _, err := validateObjectKey(dstKey)
	if err != nil {
		return gofakes3.CopyObjectResult{}, err
	}
	sfs := b.scopedFS(ctx)
	srcPath := virtualPath(srcBucket, cleanSrc)
	srcInfo, err := sfs.Stat(srcPath)
	if err != nil {
		return gofakes3.CopyObjectResult{}, mapFSError(err, srcBucket, srcKey)
	}
	if srcInfo.IsDir() {
		return gofakes3.CopyObjectResult{}, gofakes3.KeyNotFound(srcKey)
	}

	// Self-copy is a no-op metadata refresh in S3.
	if srcBucket == dstBucket && cleanSrc == cleanDst {
		hash := computeObjectHash(sfs, srcPath, srcInfo)
		return gofakes3.CopyObjectResult{
			ETag:         `"` + hex.EncodeToString(hash) + `"`,
			LastModified: gofakes3.NewContentTime(srcInfo.ModTime().UTC()),
		}, nil
	}

	srcFile, err := sfs.Open(srcPath)
	if err != nil {
		return gofakes3.CopyObjectResult{}, mapFSError(err, srcBucket, srcKey)
	}
	defer srcFile.Close()

	dstPath := virtualPath(dst.Name, cleanDst)
	if parent := path.Dir(cleanDst); parent != "." && parent != "/" {
		if err := sfs.MkdirAll(virtualPath(dst.Name, parent), 0o755); err != nil {
			return gofakes3.CopyObjectResult{}, mapFSError(err, dstBucket, dstKey)
		}
	}

	etag, md5Raw, err := writeStagedFile(sfs, dstPath, srcFile, srcInfo.Size())
	if err != nil {
		return gofakes3.CopyObjectResult{}, mapFSError(err, dstBucket, dstKey)
	}
	dstInfo, err := sfs.Stat(dstPath)
	modTime := time.Now().UTC()
	if err == nil {
		modTime = dstInfo.ModTime().UTC()
		b.putCachedETag(dst.ID, cleanDst, dstInfo.Size(), dstInfo.ModTime(), md5Raw)
	}
	return gofakes3.CopyObjectResult{
		ETag:         etag,
		LastModified: gofakes3.NewContentTime(modTime),
	}, nil
}

// writeStagedFile streams input into Fily's staged file and returns the quoted MD5 ETag and raw MD5 bytes.
func writeStagedFile(sfs fs.FileSystem, vpath string, input io.Reader, expectedSize int64) (string, []byte, error) {
	f, err := sfs.OpenFile(vpath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return "", nil, err
	}

	hasher := md5.New()
	reader := io.TeeReader(input, hasher)
	// Wrap reader so io.Copy routes through dbf.ReadFrom, ensuring any read error
	// marks dbf.writeErr and prevents Close() from publishing a partial file.
	n, copyErr := io.Copy(f, struct{ io.Reader }{reader})
	if copyErr == nil && expectedSize >= 0 && n != expectedSize {
		// Force a write error on dbf so Close() discards the staged file.
		_, _ = io.Copy(f, failingReader{err: gofakes3.ErrIncompleteBody})
		_ = f.Close()
		return "", nil, gofakes3.ErrIncompleteBody
	}
	closeErr := f.Close()
	if copyErr != nil {
		return "", nil, copyErr
	}
	if closeErr != nil {
		return "", nil, closeErr
	}
	sum := hasher.Sum(nil)
	return `"` + hex.EncodeToString(sum) + `"`, sum, nil
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

type limitedReadCloser struct {
	io.Reader
	io.Closer
}

func (b *Backend) getCachedETag(bucketID int, key string, size int64, modTime time.Time) ([]byte, bool) {
	k := etagCacheKey{bucketID: bucketID, key: key, size: size, modNano: modTime.UTC().UnixNano()}
	b.etagMu.RLock()
	sum, ok := b.etagCache[k]
	b.etagMu.RUnlock()
	return sum, ok
}

func (b *Backend) putCachedETag(bucketID int, key string, size int64, modTime time.Time, sum []byte) {
	if len(sum) == 0 {
		return
	}
	k := etagCacheKey{bucketID: bucketID, key: key, size: size, modNano: modTime.UTC().UnixNano()}
	b.etagMu.Lock()
	if len(b.etagCache) >= maxETagCacheEntries {
		clear(b.etagCache)
	}
	b.etagCache[k] = append([]byte(nil), sum...)
	b.etagMu.Unlock()
}

func (b *Backend) objectMeta(bucket *db.Bucket, key string, info os.FileInfo, contents io.ReadCloser, rnge *gofakes3.ObjectRange) *gofakes3.Object {
	meta := map[string]string{
		"Last-Modified": info.ModTime().UTC().Format(http.TimeFormat),
		"Content-Type":  detectContentType(key),
	}
	hash, ok := b.getCachedETag(bucket.ID, key, info.Size(), info.ModTime())
	if !ok {
		if info.Size() <= maxOnDemandMD5Size {
			diskPath := filepath.Join(bucket.Location, filepath.FromSlash(key))
			if f, err := os.Open(diskPath); err == nil {
				h := md5.New()
				if _, err := io.Copy(h, f); err == nil {
					hash = h.Sum(nil)
					b.putCachedETag(bucket.ID, key, info.Size(), info.ModTime(), hash)
				}
				_ = f.Close()
			}
		}
		if len(hash) == 0 {
			hash = fallbackETagBytes(key, info.Size(), info.ModTime())
		}
	}
	return &gofakes3.Object{
		Name:     key,
		Metadata: meta,
		Size:     info.Size(),
		Contents: contents,
		Hash:     hash,
		Range:    rnge,
	}
}

func detectContentType(key string) string {
	if ext := path.Ext(key); ext != "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
	}
	return "application/octet-stream"
}

func fileETag(f *db.File) string {
	if len(f.Checksum) > 0 {
		return `"` + hex.EncodeToString(f.Checksum) + `"`
	}
	return `"` + hex.EncodeToString(fallbackETagBytes(f.Path, f.Size, f.ModTime)) + `"`
}

func fallbackETagBytes(key string, size int64, modTime time.Time) []byte {
	sum := md5.Sum([]byte(fmt.Sprintf("%s:%d:%d", key, size, modTime.UTC().UnixNano())))
	return sum[:]
}

func computeObjectHash(sfs fs.FileSystem, vpath string, info os.FileInfo) []byte {
	f, err := sfs.Open(vpath)
	if err != nil {
		return fallbackETagBytes(vpath, info.Size(), info.ModTime())
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return fallbackETagBytes(vpath, info.Size(), info.ModTime())
	}
	return h.Sum(nil)
}

func mapFSError(err error, bucket, key string) error {
	if err == nil {
		return nil
	}
	var s3Err *gofakes3.ErrorResponse
	if errors.As(err, &s3Err) {
		return err
	}
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		return gofakes3.KeyNotFound(key)
	case errors.Is(err, fs.ErrBucketOffline):
		return gofakes3.ErrorMessage(gofakes3.ErrSlowDown, "bucket is offline")
	case errors.Is(err, os.ErrPermission):
		return gofakes3.ErrorMessage(gofakes3.ErrMethodNotAllowed, err.Error())
	case errors.Is(err, os.ErrInvalid), errors.Is(err, fs.ErrInvalidPath):
		return gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, err.Error())
	default:
		return err
	}
}
