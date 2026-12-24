package http

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/zeebo/xxh3"
)

func setupMobileBackupTest(t *testing.T) (*MobileBackupService, *FileService, db.Database, *db.Bucket, string) {
	t.Helper()
	root := t.TempDir()
	bucketDir := filepath.Join(root, "photos-bucket")
	if err := os.MkdirAll(bucketDir, 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Initialize(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	bucket := &db.Bucket{
		Name:     "photos",
		Location: bucketDir,
	}
	if err := NewAPIImpl(database).CreateBucket(bucket); err != nil {
		t.Fatal(err)
	}
	filesystem := fs.NewFS(database)
	svc := NewMobileBackupService(filesystem, database, root)
	fileSvc := NewFileService(filesystem)
	return svc, fileSvc, database, bucket, bucketDir
}

func xxh3Hex(data []byte) string {
	h := xxh3.New()
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func TestMobileBackupCheck(t *testing.T) {
	svc, fileSvc, _, bucket, _ := setupMobileBackupTest(t)

	existingContent := []byte("hello-existing-photo-bytes")
	existingSum := xxh3Hex(existingContent)

	// Upload one file first using mkdirp=1
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "IMG_0001.JPG")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(existingContent); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	uploadReq := httptest.NewRequest(http.MethodPost, "/?file=/photos/MobileBackup/2026/12/IMG_0001.JPG&mkdirp=1", &body)
	uploadReq.Header.Set("Content-Type", mw.FormDataContentType())
	uploadReq.Header.Set("Content-Checksum", existingSum)
	uploadRec := httptest.NewRecorder()
	fileSvc.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mkdirp upload, got %d: %s", uploadRec.Code, uploadRec.Body.String())
	}

	// Now check 4 items:
	// 1) Same checksum, different path -> exists
	// 2) Same path, different content -> conflict with _1 suffix
	// 3) New path -> missing
	// 4) Duplicate new path in same batch -> conflict with _1 suffix
	checkPayload := backupCheckRequest{
		BucketID: bucket.ID,
		Items: []backupCheckItem{
			{
				ClientKey:  "same-content",
				TargetPath: "/MobileBackup/Other/IMG_COPY.JPG",
				Size:       int64(len(existingContent)),
				Checksum:   existingSum,
			},
			{
				ClientKey:  "same-name-diff-content",
				TargetPath: "/MobileBackup/2026/12/IMG_0001.JPG",
				Size:       999,
				Checksum:   xxh3Hex([]byte("different-content")),
			},
			{
				ClientKey:  "brand-new",
				TargetPath: "/MobileBackup/2026/12/IMG_0002.JPG",
				Size:       500,
				Checksum:   xxh3Hex([]byte("new-photo")),
			},
			{
				ClientKey:  "batch-collision",
				TargetPath: "/MobileBackup/2026/12/IMG_0002.JPG",
				Size:       600,
				Checksum:   xxh3Hex([]byte("another-new-photo")),
			},
		},
	}
	raw, _ := json.Marshal(checkPayload)
	req := httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	svc.BackupRoutes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on check, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp backupCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 4 {
		t.Fatalf("expected 4 results, got %d", len(resp.Results))
	}
	if resp.Results[0].Status != "exists" {
		t.Fatalf("item 0 expected exists, got %+v", resp.Results[0])
	}
	if resp.Results[1].Status != "conflict" || resp.Results[1].ResolvedPath != "/MobileBackup/2026/12/IMG_0001_1.JPG" {
		t.Fatalf("item 1 expected conflict -> _1, got %+v", resp.Results[1])
	}
	if resp.Results[2].Status != "missing" || resp.Results[2].ResolvedPath != "/MobileBackup/2026/12/IMG_0002.JPG" {
		t.Fatalf("item 2 expected missing, got %+v", resp.Results[2])
	}
	if resp.Results[3].Status != "conflict" || resp.Results[3].ResolvedPath != "/MobileBackup/2026/12/IMG_0002_1.JPG" {
		t.Fatalf("item 3 expected conflict -> _1, got %+v", resp.Results[3])
	}
}

func TestChunkedResumableUpload(t *testing.T) {
	svc, _, _, bucket, bucketDir := setupMobileBackupTest(t)
	routes := svc.UploadRoutes()

	// Create 150 KiB payload with 64 KiB chunk size (3 chunks: 64K, 64K, 22K)
	payload := bytes.Repeat([]byte("0123456789abcdef"), 9600) // 153,600 bytes
	chunkSize := int64(64 << 10)
	fullSum := xxh3Hex(payload)

	initReqBody, _ := json.Marshal(uploadInitRequest{
		BucketID:   bucket.ID,
		TargetPath: "/MobileBackup/iPhone/2026/12/VID_0001.MOV",
		TotalSize:  int64(len(payload)),
		ChunkSize:  chunkSize,
		Checksum:   fullSum,
		Mkdirp:     true,
		AutoRename: true,
	})
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/init", bytes.NewReader(initReqBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("init failed: %d %s", rec.Code, rec.Body.String())
	}
	var session uploadSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if session.TotalChunks != 3 || len(session.UploadedChunks) != 0 {
		t.Fatalf("unexpected init session: %+v", session)
	}

	// Upload chunk 0
	c0 := payload[0:chunkSize]
	req0 := httptest.NewRequest(http.MethodPut, "/"+session.UploadID+"/chunks/0", bytes.NewReader(c0))
	req0.Header.Set("Content-Checksum", xxh3Hex(c0))
	rec0 := httptest.NewRecorder()
	routes.ServeHTTP(rec0, req0)
	if rec0.Code != http.StatusOK {
		t.Fatalf("chunk 0 failed: %d %s", rec0.Code, rec0.Body.String())
	}

	// Simulate reconnect: calling init again should reuse session and report chunk 0 uploaded
	recResume := httptest.NewRecorder()
	routes.ServeHTTP(recResume, httptest.NewRequest(http.MethodPost, "/init", bytes.NewReader(initReqBody)))
	if recResume.Code != http.StatusOK {
		t.Fatalf("resume init failed: %d %s", recResume.Code, recResume.Body.String())
	}
	var resumed uploadSessionResponse
	_ = json.Unmarshal(recResume.Body.Bytes(), &resumed)
	if resumed.UploadID != session.UploadID || len(resumed.UploadedChunks) != 1 || resumed.UploadedChunks[0] != 0 {
		t.Fatalf("expected session reuse with chunk 0, got %+v", resumed)
	}

	// Upload remaining chunks 1 and 2
	for idx, slice := range [][]byte{payload[chunkSize : 2*chunkSize], payload[2*chunkSize:]} {
		chunkIdx := idx + 1
		req := httptest.NewRequest(http.MethodPut, "/"+session.UploadID+"/chunks/"+string(rune('0'+chunkIdx)), bytes.NewReader(slice))
		recC := httptest.NewRecorder()
		routes.ServeHTTP(recC, req)
		if recC.Code != http.StatusOK {
			t.Fatalf("chunk %d failed: %d %s", chunkIdx, recC.Code, recC.Body.String())
		}
	}

	// Complete upload
	recDone := httptest.NewRecorder()
	routes.ServeHTTP(recDone, httptest.NewRequest(http.MethodPost, "/"+session.UploadID+"/complete", nil))
	if recDone.Code != http.StatusOK {
		t.Fatalf("complete failed: %d %s", recDone.Code, recDone.Body.String())
	}
	var completeResp uploadCompleteResponse
	_ = json.Unmarshal(recDone.Body.Bytes(), &completeResp)
	if completeResp.Checksum != fullSum || completeResp.Size != int64(len(payload)) {
		t.Fatalf("unexpected complete response: %+v", completeResp)
	}

	// Verify file on disk matches payload
	diskPath := filepath.Join(bucketDir, "MobileBackup", "iPhone", "2026", "12", "VID_0001.MOV")
	diskBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("expected file on disk: %v", err)
	}
	if !bytes.Equal(diskBytes, payload) {
		t.Fatalf("disk content mismatch")
	}

	// Verify session cleaned up
	recStatus := httptest.NewRecorder()
	routes.ServeHTTP(recStatus, httptest.NewRequest(http.MethodGet, "/"+session.UploadID, nil))
	if recStatus.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after completion, got %d", recStatus.Code)
	}
}

func TestCleanupExpiredUploads(t *testing.T) {
	svc, _, _, bucket, _ := setupMobileBackupTest(t)
	routes := svc.UploadRoutes()

	initReqBody, _ := json.Marshal(uploadInitRequest{
		BucketID:   bucket.ID,
		TargetPath: "/MobileBackup/stale.bin",
		TotalSize:  128 << 10,
		ChunkSize:  64 << 10,
	})
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/init", bytes.NewReader(initReqBody)))
	var session uploadSessionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &session)

	// Backdate meta.json UpdatedAt
	dir := svc.sessionDir(session.UploadID)
	meta, err := readUploadMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	meta.UpdatedAt = time.Now().UTC().Add(-48 * time.Hour)
	if err := writeUploadMeta(dir, meta); err != nil {
		t.Fatal(err)
	}

	svc.CleanupExpired(24 * time.Hour)

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected expired session dir to be deleted, err=%v", err)
	}
	_ = io.EOF
}

func TestMobileBackupCheckLazyOnDemandHash(t *testing.T) {
	svc, _, database, bucket, bucketDir := setupMobileBackupTest(t)

	// Place an unhashed file directly on disk and index bucket with hashAll=false.
	legacyBytes := []byte("legacy-unhashed-photo-payload-12345")
	legacySum := xxh3Hex(legacyBytes)
	legacyPath := filepath.Join(bucketDir, "OldArchive", "IMG_LEGACY.HEIC")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, legacyBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.NewFSWithHashPolicy(database, func() bool { return false }).IndexBucket(bucket.Name); err != nil {
		t.Fatal(err)
	}

	// Confirm DB checksum is initially empty.
	before, err := database.FileChecksums(bucket.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before["OldArchive/IMG_LEGACY.HEIC"].Checksum != "" {
		t.Fatalf("expected empty checksum before lazy hash, got %q", before["OldArchive/IMG_LEGACY.HEIC"].Checksum)
	}

	// Check 2 items:
	// 1) Same content at a different path -> should trigger on-demand hash and return exists!
	// 2) Same path & same size, different content -> should detect conflict and rename!
	sameSizeDiffBytes := []byte("DIFFERENT-unhashed-photo-load-99999")
	if len(sameSizeDiffBytes) != len(legacyBytes) {
		t.Fatalf("test setup error: sizes must match")
	}
	checkPayload := backupCheckRequest{
		BucketID: bucket.ID,
		Items: []backupCheckItem{
			{
				ClientKey:  "dedup-across-dirs",
				TargetPath: "/MobileBackup/2026/12/IMG_NEW.HEIC",
				Size:       int64(len(legacyBytes)),
				Checksum:   legacySum,
			},
			{
				ClientKey:  "same-path-same-size-diff-content",
				TargetPath: "/OldArchive/IMG_LEGACY.HEIC",
				Size:       int64(len(sameSizeDiffBytes)),
				Checksum:   xxh3Hex(sameSizeDiffBytes),
			},
		},
	}
	raw, _ := json.Marshal(checkPayload)
	rec := httptest.NewRecorder()
	svc.BackupRoutes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("check failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp backupCheckResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Results[0].Status != "exists" || resp.Results[0].ExistingPath != "/OldArchive/IMG_LEGACY.HEIC" {
		t.Fatalf("expected lazy hash dedup hit, got %+v", resp.Results[0])
	}
	if resp.Results[1].Status != "conflict" || resp.Results[1].ResolvedPath != "/OldArchive/IMG_LEGACY_1.HEIC" {
		t.Fatalf("expected same-size diff-content conflict, got %+v", resp.Results[1])
	}

	// Confirm checksum was persisted to DB.
	after, err := database.FileChecksums(bucket.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after["OldArchive/IMG_LEGACY.HEIC"].Checksum != legacySum {
		t.Fatalf("expected persisted checksum %q, got %q", legacySum, after["OldArchive/IMG_LEGACY.HEIC"].Checksum)
	}
}
