package s3_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	filys3 "github.com/jerry-tao/fily/pkg/s3"
	"github.com/stretchr/testify/require"
)

type testEnv struct {
	database   db.Database
	filesystem fs.IndexedFileSystem
	server     *httptest.Server
	bucketDir  string
	writeKey   string
	writeSec   string
	readKey    string
	readSec    string
}

func setupTestEnv(t *testing.T, corsOrigins string) *testEnv {
	t.Helper()
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	admin, err := database.Accounts().CreateFirstAdmin("admin", "secretpass123")
	require.NoError(t, err)

	writeCred, writeSecret, err := database.Accounts().CreateS3Credential(admin.ID, "rw", db.TokenPermWrite, nil)
	require.NoError(t, err)
	readCred, readSecret, err := database.Accounts().CreateS3Credential(admin.ID, "ro", db.TokenPermRead, nil)
	require.NoError(t, err)

	bucketDir := filepath.Join(root, "bucket-docs")
	require.NoError(t, os.MkdirAll(bucketDir, 0o755))
	markerID, err := fs.BindBucketMarker(bucketDir, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(&db.Bucket{
		Name:     "docs",
		Location: bucketDir,
		MarkerID: markerID,
	}))

	files := fs.NewFS(database)
	s3Srv := filys3.NewServer(database, files, nil, filys3.Config{CORSOrigins: corsOrigins})
	ts := httptest.NewServer(s3Srv)
	t.Cleanup(ts.Close)

	return &testEnv{
		database:   database,
		filesystem: files,
		server:     ts,
		bucketDir:  bucketDir,
		writeKey:   writeCred.AccessKeyID,
		writeSec:   writeSecret,
		readKey:    readCred.AccessKeyID,
		readSec:    readSecret,
	}
}

func (e *testEnv) client(accessKey, secretKey string) *awss3.Client {
	return awss3.New(awss3.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(e.server.URL),
		UsePathStyle:     true,
		Credentials:      credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		RetryMaxAttempts: 1,
	})
}

func TestS3EndToEndWithAWSSDK(t *testing.T) {
	env := setupTestEnv(t, "*")
	ctx := context.Background()
	rw := env.client(env.writeKey, env.writeSec)
	ro := env.client(env.readKey, env.readSec)

	// 1. ListBuckets & HeadBucket
	buckets, err := rw.ListBuckets(ctx, &awss3.ListBucketsInput{})
	require.NoError(t, err)
	require.Len(t, buckets.Buckets, 1)
	require.Equal(t, "docs", aws.ToString(buckets.Buckets[0].Name))

	_, err = rw.HeadBucket(ctx, &awss3.HeadBucketInput{Bucket: aws.String("docs")})
	require.NoError(t, err)

	// 2. PutObject (including SSE-S3 AES256 like AlphaFlow audit_storage.py) & GetObject + Range
	payload := []byte("hello alphaflow & obsidian livesync!")
	_, err = rw.PutObject(ctx, &awss3.PutObjectInput{
		Bucket:               aws.String("docs"),
		Key:                  aws.String("notes/2026/hello.txt"),
		Body:                 bytes.NewReader(payload),
		ContentType:          aws.String("text/plain"),
		ServerSideEncryption: types.ServerSideEncryptionAes256,
	})
	require.NoError(t, err)

	headOut, err := ro.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("notes/2026/hello.txt"),
	})
	require.NoError(t, err)
	require.Equal(t, int64(len(payload)), aws.ToInt64(headOut.ContentLength))

	getOut, err := ro.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("notes/2026/hello.txt"),
	})
	require.NoError(t, err)
	got, err := io.ReadAll(getOut.Body)
	_ = getOut.Body.Close()
	require.NoError(t, err)
	require.Equal(t, payload, got)

	rangeOut, err := ro.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("notes/2026/hello.txt"),
		Range:  aws.String("bytes=6-14"),
	})
	require.NoError(t, err)
	rangeGot, err := io.ReadAll(rangeOut.Body)
	_ = rangeOut.Body.Close()
	require.NoError(t, err)
	require.Equal(t, "alphaflow", string(rangeGot))

	// 3. Read-only credential cannot write or delete
	_, err = ro.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("notes/forbidden.txt"),
		Body:   strings.NewReader("nope"),
	})
	require.Error(t, err)

	// 4. CopyObject & ListObjectsV2 with prefix + delimiter (Obsidian LiveSync pattern)
	copyOut, err := rw.CopyObject(ctx, &awss3.CopyObjectInput{
		Bucket:     aws.String("docs"),
		Key:        aws.String("archive/hello-copy.txt"),
		CopySource: aws.String("docs/notes/2026/hello.txt"),
	})
	require.NoError(t, err)
	require.Equal(t, aws.ToString(headOut.ETag), aws.ToString(copyOut.CopyObjectResult.ETag))

	listOut, err := ro.ListObjectsV2(ctx, &awss3.ListObjectsV2Input{
		Bucket:    aws.String("docs"),
		Delimiter: aws.String("/"),
	})
	require.NoError(t, err)
	require.Len(t, listOut.CommonPrefixes, 2)
	require.Equal(t, "archive/", aws.ToString(listOut.CommonPrefixes[0].Prefix))
	require.Equal(t, "notes/", aws.ToString(listOut.CommonPrefixes[1].Prefix))

	// 5. Presigned PUT & Presigned GET (AlphaFlow browser direct upload/download pattern)
	presigner := awss3.NewPresignClient(rw)
	putPresigned, err := presigner.PresignPutObject(ctx, &awss3.PutObjectInput{
		Bucket:      aws.String("docs"),
		Key:         aws.String("uploads/direct.bin"),
		ContentType: aws.String("application/octet-stream"),
	}, awss3.WithPresignExpires(5*time.Minute))
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, putPresigned.URL, bytes.NewReader([]byte("direct-upload-body")))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	getPresigned, err := presigner.PresignGetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("uploads/direct.bin"),
	}, awss3.WithPresignExpires(5*time.Minute))
	require.NoError(t, err)

	getResp, err := http.Get(getPresigned.URL)
	require.NoError(t, err)
	directGot, err := io.ReadAll(getResp.Body)
	_ = getResp.Body.Close()
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, getResp.StatusCode)
	require.Equal(t, "direct-upload-body", string(directGot))

	// 6. Multipart upload via s3/manager (> 5MB part size)
	largeData := bytes.Repeat([]byte("0123456789abcdef"), 400*1024) // ~6.4 MiB
	uploader := manager.NewUploader(rw, func(u *manager.Uploader) {
		u.PartSize = 5 * 1024 * 1024
		u.Concurrency = 2
	})
	_, err = uploader.Upload(ctx, &awss3.PutObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("large/multi.bin"),
		Body:   bytes.NewReader(largeData),
	})
	require.NoError(t, err)

	diskBytes, err := os.ReadFile(filepath.Join(env.bucketDir, "large", "multi.bin"))
	require.NoError(t, err)
	require.Equal(t, largeData, diskBytes)

	// 7. DeleteObject (existing and idempotent missing) & DeleteObjects
	_, err = rw.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("uploads/direct.bin"),
	})
	require.NoError(t, err)
	_, err = rw.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String("uploads/does-not-exist.bin"),
	})
	require.NoError(t, err)

	_, err = rw.DeleteObjects(ctx, &awss3.DeleteObjectsInput{
		Bucket: aws.String("docs"),
		Delete: &types.Delete{
			Objects: []types.ObjectIdentifier{
				{Key: aws.String("archive/hello-copy.txt")},
				{Key: aws.String("large/multi.bin")},
			},
		},
	})
	require.NoError(t, err)

	// 8. Protected internal paths (.tmp, .fily-bucket-id) are rejected
	_, err = rw.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String(".tmp/evil.txt"),
		Body:   strings.NewReader("bad"),
	})
	require.Error(t, err)

	_, err = rw.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String("docs"),
		Key:    aws.String(fs.BucketMarkerName),
	})
	require.Error(t, err)
}

func TestS3CORSPreflightForObsidianAndBrowser(t *testing.T) {
	env := setupTestEnv(t, "app://obsidian.md,http://localhost:3000")

	req, err := http.NewRequest(http.MethodOptions, env.server.URL+"/docs/test.md", nil)
	require.NoError(t, err)
	req.Header.Set("Origin", "app://obsidian.md")
	req.Header.Set("Access-Control-Request-Method", "PUT")
	req.Header.Set("Access-Control-Request-Headers", "authorization,content-type,x-amz-date,x-amz-checksum-crc32")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	require.Equal(t, "app://obsidian.md", resp.Header.Get("Access-Control-Allow-Origin"))
	require.Contains(t, resp.Header.Get("Access-Control-Allow-Headers"), "x-amz-checksum-crc32")
	require.Contains(t, resp.Header.Get("Access-Control-Expose-Headers"), "ETag")
}
