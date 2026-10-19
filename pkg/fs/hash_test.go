package fs

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"hash/crc32"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/zeebo/blake3"
	"github.com/zeebo/xxh3"
)

func TestHashReturnsMD5Hash(t *testing.T) {
	data := []byte("test data")
	file := bytes.NewReader(data)
	hash, err := MD5(file)
	assert.NoError(t, err)
	expectedHash := md5.Sum(data)
	assert.Equal(t, expectedHash[:], hash)
}

func TestHashReturnsBlake3Hash(t *testing.T) {
	data := []byte("test data")
	file := bytes.NewReader(data)
	hash, err := Blake3(file)
	assert.NoError(t, err)
	expectedHash := blake3.Sum256(data)
	assert.Equal(t, expectedHash[:], hash)
}

func TestHashReturnsXXHash(t *testing.T) {
	data := []byte("test data")
	file := bytes.NewReader(data)
	hash, err := XXHash(file)
	assert.NoError(t, err)
	expectedHash := xxh3.New()
	_, _ = expectedHash.Write(data)
	assert.Equal(t, expectedHash.Sum(nil), hash)
}

func TestHashReturnsCRC32Hash(t *testing.T) {
	data := []byte("test data")
	file := bytes.NewReader(data)
	hash, err := CRC32(file)
	assert.NoError(t, err)
	expectedHash := crc32.NewIEEE()
	expectedHash.Write(data)
	assert.Equal(t, expectedHash.Sum(nil), hash)
}

func TestHashReturnsSHA256Hash(t *testing.T) {
	data := []byte("test data")
	file := bytes.NewReader(data)
	hash, err := SHA256(file)
	assert.NoError(t, err)
	expectedHash := sha256.Sum256(data)
	assert.Equal(t, expectedHash[:], hash)
}

func TestHashHandlesInvalidPath(t *testing.T) {
	for _, hasher := range []string{"md5", "blake3", "xxh3", "crc32", "sha256"} {
		_, err := Hash(hasher, "invalid/path")
		assert.Error(t, err)
	}
}

func TestHashHandle(t *testing.T) {
	file, _ := os.CreateTemp("", "testfile")
	defer os.Remove(file.Name())
	for _, hasher := range []string{"md5", "blake3", "xxh3", "crc32", "sha256"} {
		_, err := Hash(hasher, file.Name())
		assert.NoError(t, err)
	}
}

func TestHashHandlesInvalidHasher(t *testing.T) {
	file, _ := os.CreateTemp("", "testfile")
	defer os.Remove(file.Name())
	_, err := Hash("invalid", file.Name())
	assert.Error(t, err)
}
