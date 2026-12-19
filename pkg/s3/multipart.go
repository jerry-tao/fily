package s3

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/rclone/gofakes3"
)

const multipartDirName = "s3-multipart"

type multipartPart struct {
	Number int
	Path   string
	ETag   string // quoted hex MD5
	MD5Raw []byte
	Size   int64
}

type multipartUpload struct {
	mu         sync.Mutex
	id         gofakes3.UploadID
	bucket     string
	bucketPath string
	object     string
	dir        string
	createdAt  time.Time
	parts      map[int]multipartPart
	completed  bool
	finalETag  string
}

func newUploadID() (gofakes3.UploadID, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return gofakes3.UploadID(hex.EncodeToString(buf[:])), nil
}

func (b *Backend) multipartBaseDir(bucket *db.Bucket) string {
	return filepath.Join(bucket.Location, ".tmp", multipartDirName)
}

func (b *Backend) CreateMultipartUpload(ctx context.Context, bucketName, object string, meta map[string]string) (gofakes3.UploadID, error) {
	bucket, err := b.lookupBucket(bucketName)
	if err != nil {
		return "", err
	}
	cleanKey, isDirMarker, err := validateObjectKey(object)
	if err != nil || isDirMarker {
		return "", gofakes3.ErrorMessage(gofakes3.ErrInvalidRequest, "invalid object key")
	}
	uploadID, err := newUploadID()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(b.multipartBaseDir(bucket), string(uploadID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	up := &multipartUpload{
		id:         uploadID,
		bucket:     bucket.Name,
		bucketPath: bucket.Location,
		object:     cleanKey,
		dir:        dir,
		createdAt:  time.Now().UTC(),
		parts:      make(map[int]multipartPart),
	}
	b.mpMu.Lock()
	b.uploads[uploadID] = up
	b.mpMu.Unlock()
	return uploadID, nil
}

func (b *Backend) getUpload(bucket, object string, uploadID gofakes3.UploadID) (*multipartUpload, error) {
	b.mpMu.Lock()
	up := b.uploads[uploadID]
	b.mpMu.Unlock()
	if up == nil || up.bucket != bucket {
		return nil, gofakes3.ErrorMessage(gofakes3.ErrNoSuchUpload, "upload does not exist")
	}
	cleanKey, _, err := validateObjectKey(object)
	if err != nil || up.object != cleanKey {
		return nil, gofakes3.ErrorMessage(gofakes3.ErrNoSuchUpload, "upload does not exist")
	}
	return up, nil
}

func (b *Backend) UploadPart(ctx context.Context, bucketName, object string, uploadID gofakes3.UploadID, partNumber int, contentLength int64, body io.Reader) (string, error) {
	if partNumber < 1 || partNumber > 10000 {
		return "", gofakes3.ErrorMessage(gofakes3.ErrInvalidArgument, "invalid part number")
	}
	up, err := b.getUpload(bucketName, object, uploadID)
	if err != nil {
		return "", err
	}

	tmpFile, err := os.CreateTemp(up.dir, fmt.Sprintf("part-%05d-*.tmp", partNumber))
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := md5.New()
	n, err := io.Copy(io.MultiWriter(tmpFile, hasher), body)
	if err != nil {
		return "", err
	}
	// Per MultipartBackend contract, verify the client delivered the full declared part.
	if contentLength >= 0 && n != contentLength {
		return "", gofakes3.ErrIncompleteBody
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}

	finalPath := filepath.Join(up.dir, "part-"+strconv.Itoa(partNumber))
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", err
	}
	cleanupTmp = false

	md5Raw := hasher.Sum(nil)
	etag := `"` + hex.EncodeToString(md5Raw) + `"`

	up.mu.Lock()
	up.parts[partNumber] = multipartPart{
		Number: partNumber,
		Path:   finalPath,
		ETag:   etag,
		MD5Raw: md5Raw,
		Size:   n,
	}
	up.mu.Unlock()
	return etag, nil
}

func normalizeETag(etag string) string {
	return strings.Trim(strings.TrimSpace(etag), `"`)
}

func (b *Backend) CompleteMultipartUpload(ctx context.Context, bucketName, object string, uploadID gofakes3.UploadID, input *gofakes3.CompleteMultipartUploadRequest) (gofakes3.VersionID, string, error) {
	up, err := b.getUpload(bucketName, object, uploadID)
	if err != nil {
		return "", "", err
	}
	if input == nil || len(input.Parts) == 0 {
		return "", "", gofakes3.ErrorMessage(gofakes3.ErrMalformedXML, "no parts specified")
	}

	up.mu.Lock()
	defer up.mu.Unlock()
	if up.completed {
		return "", up.finalETag, nil
	}

	selected := make([]multipartPart, 0, len(input.Parts))
	var combinedMD5 []byte
	var totalSize int64
	prevPart := 0
	for _, reqPart := range input.Parts {
		if reqPart.PartNumber <= prevPart {
			return "", "", gofakes3.ErrorMessage(gofakes3.ErrInvalidPartOrder, "parts must be in ascending order")
		}
		prevPart = reqPart.PartNumber
		stored, ok := up.parts[reqPart.PartNumber]
		if !ok {
			return "", "", gofakes3.ErrorMessage(gofakes3.ErrInvalidPart, "one or more specified parts could not be found")
		}
		if normalizeETag(reqPart.ETag) != normalizeETag(stored.ETag) {
			return "", "", gofakes3.ErrorMessage(gofakes3.ErrInvalidPart, "part ETag mismatch")
		}
		selected = append(selected, stored)
		combinedMD5 = append(combinedMD5, stored.MD5Raw...)
		totalSize += stored.Size
	}

	vpath := virtualPath(up.bucket, up.object)
	if b.transfers != nil {
		if err := b.transfers.CheckActiveSource(vpath); err != nil {
			return "", "", gofakes3.ErrorMessage(gofakes3.ErrInternal, err.Error())
		}
	}

	sfs := b.scopedFS(ctx)
	if parent := path.Dir(up.object); parent != "." && parent != "/" {
		if err := sfs.MkdirAll(virtualPath(up.bucket, parent), 0o755); err != nil {
			return "", "", mapFSError(err, bucketName, object)
		}
	}

	pr, pw := io.Pipe()
	go func() {
		for _, part := range selected {
			pf, err := os.Open(part.Path)
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			_, err = io.Copy(pw, pf)
			_ = pf.Close()
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}
		_ = pw.Close()
	}()

	if _, _, err := writeStagedFile(sfs, vpath, pr, totalSize); err != nil {
		_ = pr.Close()
		return "", "", mapFSError(err, bucketName, object)
	}

	finalSum := md5.Sum(combinedMD5)
	finalETag := fmt.Sprintf(`"%s-%d"`, hex.EncodeToString(finalSum[:]), len(selected))

	up.completed = true
	up.finalETag = finalETag

	b.mpMu.Lock()
	delete(b.uploads, uploadID)
	b.mpMu.Unlock()
	_ = os.RemoveAll(up.dir)

	return "", finalETag, nil
}

func (b *Backend) AbortMultipartUpload(ctx context.Context, bucketName, object string, uploadID gofakes3.UploadID) error {
	b.mpMu.Lock()
	up := b.uploads[uploadID]
	if up != nil && up.bucket == bucketName {
		delete(b.uploads, uploadID)
	}
	b.mpMu.Unlock()
	if up != nil && up.bucket == bucketName {
		_ = os.RemoveAll(up.dir)
	}
	return nil
}

// CleanupExpired removes abandoned multipart upload staging directories older than maxAge.
func (b *Backend) CleanupExpired(maxAge time.Duration) {
	cutoff := time.Now().UTC().Add(-maxAge)

	b.mpMu.Lock()
	for id, up := range b.uploads {
		if up.createdAt.Before(cutoff) {
			delete(b.uploads, id)
			_ = os.RemoveAll(up.dir)
		}
	}
	b.mpMu.Unlock()

	buckets, err := db.ListBucketConfigsLookup(b.db)
	if err != nil {
		return
	}
	for _, bk := range buckets {
		base := b.multipartBaseDir(bk)
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if info.ModTime().Before(cutoff) {
				_ = os.RemoveAll(filepath.Join(base, entry.Name()))
			}
		}
	}
}
