package http

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
	"github.com/zeebo/xxh3"
)

func TestMobileUploadChecksumMismatchDiscardsStagedFileAndAllowsRetry(t *testing.T) {
	svc, _, _, bucket, bucketDir := setupMobileBackupTest(t)
	uploadRouter := svc.UploadRoutes()

	payload := []byte("hello-chunked-backup-payload")
	goodSum := xxh3.Hash128(nil)
	_ = goodSum
	h := xxh3.New()
	_, _ = h.Write(payload)
	realHex := hex.EncodeToString(h.Sum(nil))
	badHex := "0000000000000000"
	if badHex == realHex {
		badHex = "ffffffffffffffff"
	}

	// 1. Init with bad checksum
	initBody, _ := json.Marshal(uploadInitRequest{
		BucketID:   bucket.ID,
		TargetPath: "/IMG_001.jpg",
		TotalSize:  int64(len(payload)),
		ChunkSize:  minUploadChunkSize,
		Checksum:   badHex,
		Mkdirp:     true,
		AutoRename: false,
	})
	initRec := httptest.NewRecorder()
	uploadRouter.ServeHTTP(initRec, httptest.NewRequest(http.MethodPost, "/init", bytes.NewReader(initBody)))
	require.Equal(t, http.StatusOK, initRec.Code)
	var sess uploadSessionResponse
	require.NoError(t, json.Unmarshal(initRec.Body.Bytes(), &sess))

	// Upload chunk 0
	chunkRec := httptest.NewRecorder()
	uploadRouter.ServeHTTP(chunkRec, httptest.NewRequest(http.MethodPut, "/"+sess.UploadID+"/chunks/0", bytes.NewReader(payload)))
	require.Equal(t, http.StatusOK, chunkRec.Code)

	// Complete must fail checksum validation AND must NOT leave IMG_001.jpg in bucketDir
	compRec := httptest.NewRecorder()
	uploadRouter.ServeHTTP(compRec, httptest.NewRequest(http.MethodPost, "/"+sess.UploadID+"/complete", nil))
	require.Equal(t, http.StatusBadRequest, compRec.Code)
	_, statErr := os.Stat(filepath.Join(bucketDir, "IMG_001.jpg"))
	require.True(t, os.IsNotExist(statErr), "failed chunked upload must not commit target file")

	// 2. Retry with same filename and valid checksum must succeed without conflict
	initBody2, _ := json.Marshal(uploadInitRequest{
		BucketID:   bucket.ID,
		TargetPath: "/IMG_001.jpg",
		TotalSize:  int64(len(payload)),
		ChunkSize:  minUploadChunkSize,
		Checksum:   realHex,
		Mkdirp:     true,
		AutoRename: false,
	})
	initRec2 := httptest.NewRecorder()
	uploadRouter.ServeHTTP(initRec2, httptest.NewRequest(http.MethodPost, "/init", bytes.NewReader(initBody2)))
	require.Equal(t, http.StatusOK, initRec2.Code)
	var sess2 uploadSessionResponse
	require.NoError(t, json.Unmarshal(initRec2.Body.Bytes(), &sess2))

	chunkRec2 := httptest.NewRecorder()
	uploadRouter.ServeHTTP(chunkRec2, httptest.NewRequest(http.MethodPut, "/"+sess2.UploadID+"/chunks/0", bytes.NewReader(payload)))
	require.Equal(t, http.StatusOK, chunkRec2.Code)

	compRec2 := httptest.NewRecorder()
	uploadRouter.ServeHTTP(compRec2, httptest.NewRequest(http.MethodPost, "/"+sess2.UploadID+"/complete", nil))
	require.Equal(t, http.StatusOK, compRec2.Code)
	got, err := os.ReadFile(filepath.Join(bucketDir, "IMG_001.jpg"))
	require.NoError(t, err)
	require.Equal(t, payload, got)
}

func TestDirectUploadRejectsForgedChecksumAndDedupVerifiesDiskFile(t *testing.T) {
	backupSvc, fileSvc, _, bucket, bucketDir := setupMobileBackupTest(t)

	payload := []byte("real-photo-bytes-12345")
	h := xxh3.New()
	_, _ = h.Write(payload)
	realHex := hex.EncodeToString(h.Sum(nil))

	makeUploadReq := func(checksumHeader string) *http.Request {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", "a.jpg")
		require.NoError(t, err)
		_, err = part.Write(payload)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		req := httptest.NewRequest(http.MethodPost, "/?file=/photos/a.jpg", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if checksumHeader != "" {
			req.Header.Set("Content-Checksum", checksumHeader)
		}
		return req
	}

	// Forged checksum header is rejected and no file is committed
	recBad := httptest.NewRecorder()
	fileSvc.ServeHTTP(recBad, makeUploadReq("1122334455667788"))
	require.Equal(t, http.StatusBadRequest, recBad.Code)
	_, statErr := os.Stat(filepath.Join(bucketDir, "a.jpg"))
	require.True(t, os.IsNotExist(statErr))

	// Valid upload succeeds and server stores real checksum
	recOK := httptest.NewRecorder()
	fileSvc.ServeHTTP(recOK, makeUploadReq(realHex))
	require.Equal(t, http.StatusOK, recOK.Code)

	// Dedup check hits while file exists on disk
	checkReqBody, _ := json.Marshal(backupCheckRequest{
		BucketID: bucket.ID,
		Items: []backupCheckItem{{
			ClientKey:  "k1",
			TargetPath: "/b.jpg",
			Size:       int64(len(payload)),
			Checksum:   realHex,
		}},
	})
	checkRec1 := httptest.NewRecorder()
	backupSvc.BackupRoutes().ServeHTTP(checkRec1, httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(checkReqBody)))
	require.Equal(t, http.StatusOK, checkRec1.Code)
	var resp1 backupCheckResponse
	require.NoError(t, json.Unmarshal(checkRec1.Body.Bytes(), &resp1))
	require.Len(t, resp1.Results, 1)
	require.Equal(t, "exists", resp1.Results[0].Status)

	// Remove file on disk without updating index: dedup check must NOT report exists!
	require.NoError(t, os.Remove(filepath.Join(bucketDir, "a.jpg")))
	checkRec2 := httptest.NewRecorder()
	backupSvc.BackupRoutes().ServeHTTP(checkRec2, httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(checkReqBody)))
	require.Equal(t, http.StatusOK, checkRec2.Code)
	var resp2 backupCheckResponse
	require.NoError(t, json.Unmarshal(checkRec2.Body.Bytes(), &resp2))
	require.Len(t, resp2.Results, 1)
	require.Equal(t, "missing", resp2.Results[0].Status)
}

func TestSetupTokenProtectsFirstAdmin(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()

	auth := NewAuth(database.Accounts())
	auth.SetSetupToken("secret-bootstrap-token")
	routes := auth.Routes()

	// Status advertises setupTokenRequired
	stRec := httptest.NewRecorder()
	routes.ServeHTTP(stRec, httptest.NewRequest(http.MethodGet, "/status", nil))
	require.Equal(t, http.StatusOK, stRec.Code)
	require.Contains(t, stRec.Body.String(), `"setupTokenRequired":true`)

	// Missing or wrong token is rejected with 403
	badReq := httptest.NewRequest(http.MethodPost, "/setup", bytes.NewBufferString(`{"username":"admin","password":"password123","setupToken":"wrong"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	routes.ServeHTTP(badRec, badReq)
	require.Equal(t, http.StatusForbidden, badRec.Code)

	// Valid token creates first admin
	okReq := httptest.NewRequest(http.MethodPost, "/setup", bytes.NewBufferString(`{"username":"admin","password":"password123","setupToken":"secret-bootstrap-token"}`))
	okReq.Header.Set("Content-Type", "application/json")
	okRec := httptest.NewRecorder()
	routes.ServeHTTP(okRec, okReq)
	require.Equal(t, http.StatusOK, okRec.Code)
}

func TestRedactLogPathHidesMediaTicket(t *testing.T) {
	require.Equal(t, "/api/media/play/[REDACTED]/remux/index.m3u8", redactLogPath("/api/media/play/deadbeef1234/remux/index.m3u8"))
	require.Equal(t, "/api/media/play/[REDACTED]", redactLogPath("/api/media/play/deadbeef1234"))
	require.Equal(t, "/api/media/items/123", redactLogPath("/api/media/items/123"))
}
