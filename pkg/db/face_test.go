package db

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCreateFace(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	face := &Face{Name: "test_face"}
	err := db.CreateFace(face)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if face.ID == 0 {
		t.Error("expected face ID to be set, got 0")
	}
}

// - 检测照片。
// - 标记已经检测过的照片。
// - 为检测到的人脸生成face model。
// - 插入识别记录（face photo relations）
// - 查询face的时候只显示大于5个识别记录的face。
// - 可以修改face的封面图和name。
// - 可以针对某张照片重识别（预期在多次比较之后，整体识别准确率应该有所提升）
// - 显示face的时候可以展示所有识别结果。
func TestCreateFaceDetectMarksPhotoAsDetected(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	for i := 0; i < 10; i++ {
		file := &File{
			BucketID:  bucket.ID,
			Directory: "/",
			Path:      "path" + fmt.Sprintf("%d", i),
			Name:      "file" + fmt.Sprintf("%d", i),
		}
		assert.NoError(t, db.CreateFile(file))
		photo := &Photo{
			FileID: &file.ID,
			Time:   time.Now(),
		}
		assert.NoError(t, db.CreatePhoto(photo))
	}

	undetected, total, err := db.ListUndetectedPhotos(0, 0)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if total != 10 {
		t.Errorf("expected 10 undetected photos, got %d", total)
	}
	if len(undetected) != 10 {
		t.Fatalf("expected 10 undetected photos, got %d", len(undetected))
	}
	for i := 0; i < 5; i++ {
		err = db.CreateFaceDetect(undetected[i].ID)
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	}

	undetected, total, err = db.ListUndetectedPhotos(0, 0)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if total != 5 {
		t.Errorf("expected 5 undetected photos, got %d", total)
	}
	if len(undetected) != 5 {
		t.Errorf("expected 5 undetected photos, got %d", len(undetected))
	}
}

func TestSqliteDB_CreateRecognition(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file := &File{
		BucketID:  bucket.ID,
		Directory: "/",
		Name:      "test.jpg",
		Path:      "/test.jpg",
	}
	assert.NoError(t, db.CreateFile(file))
	face := &Face{Name: "test_face"}
	err := db.CreateFace(face)
	assert.Nil(t, err)
	photo := &Photo{
		FileID: &file.ID,
		Time:   time.Now(),
	}
	err = db.CreatePhoto(photo)
	assert.Nil(t, err)
	err = db.CreateRecognition(&Recognition{
		FaceID:  face.ID,
		PhotoID: photo.ID,
	})
	assert.Nil(t, err)
	faces, err := db.ListFaces(0)
	assert.Nil(t, err)
	assert.Equal(t, 1, len(faces))
	err = db.UpdateFace(&Face{
		ID:   face.ID,
		Name: "new_name",
	})
	assert.Nil(t, err)
	faces, err = db.ListFaces(0)
	assert.Nil(t, err)
	assert.Len(t, faces, 1)
	assert.Equal(t, "new_name", faces[0].Name)
	re, err := db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 1)
	err = db.DeleteFace(face.ID)
	assert.Nil(t, err)
	re, err = db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 0)

}

func TestSqliteDB_ReRecognition(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file := &File{
		BucketID:  bucket.ID,
		Directory: "/",
		Name:      "test.jpg",
		Path:      "/test.jpg",
	}
	assert.NoError(t, db.CreateFile(file))
	face := &Face{Name: "test_face"}
	err := db.CreateFace(face)
	assert.Nil(t, err)
	photo := &Photo{
		FileID: &file.ID,
		Time:   time.Now(),
	}
	assert.NoError(t, db.CreatePhoto(photo))
	err = db.CreateFaceDetect(photo.ID)
	assert.Nil(t, err)
	_, total, err := db.ListUndetectedPhotos(0, 0)
	assert.Nil(t, err)
	assert.Equal(t, int64(0), total)
	err = db.CreateRecognition(&Recognition{
		FaceID:  face.ID,
		PhotoID: photo.ID,
	})
	assert.Nil(t, err)
	re, err := db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 1)

	err = db.ReRecognize(photo.ID)
	assert.NoError(t, err)
	_, total, err = db.ListUndetectedPhotos(0, 0)
	assert.Nil(t, err)
	assert.Equal(t, int64(1), total)

	re, err = db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 1, "a pending scan must preserve existing membership")
}

func TestSqliteDB_DeleteRecognition(t *testing.T) {
	os.MkdirAll("testdata", os.ModePerm)
	defer os.RemoveAll("testdata")
	db := initTestDatabase(t)
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file := &File{
		BucketID:  bucket.ID,
		Directory: "/",
		Name:      "test.jpg",
		Path:      "/test.jpg",
	}
	assert.NoError(t, db.CreateFile(file))
	face := &Face{Name: "test_face"}
	err := db.CreateFace(face)
	assert.Nil(t, err)
	photo := &Photo{
		FileID: &file.ID,
		Time:   time.Now(),
	}
	assert.NoError(t, db.CreatePhoto(photo))
	err = db.CreateFaceDetect(photo.ID)
	assert.Nil(t, err)
	_, total, err := db.ListUndetectedPhotos(0, 0)
	assert.Nil(t, err)
	assert.Equal(t, int64(0), total)
	err = db.CreateRecognition(&Recognition{
		FaceID:  face.ID,
		PhotoID: photo.ID,
	})
	assert.Nil(t, err)
	re, err := db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 1)

	err = db.DeleteRecognize(photo.ID)
	_, total, err = db.ListUndetectedPhotos(0, 0)
	assert.Nil(t, err)
	assert.Equal(t, int64(0), total)

	re, err = db.ListRecognize(face.ID)
	assert.Nil(t, err)
	assert.Len(t, re, 0)
}
