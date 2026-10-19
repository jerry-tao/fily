package fs

import (
	"crypto/md5"
	"crypto/sha256"
	"hash/crc32"
	"io"
	"os"

	"github.com/zeebo/blake3"
	"github.com/zeebo/xxh3"
)

// TODO too much entry point
func Hash(hasher string, path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	switch hasher {
	case "md5":
		return MD5(file)
	case "blake3":
		return Blake3(file)
	case "xxh3":
		return XXHash(file)
	case "crc32":
		return CRC32(file)
	case "sha256":
		return SHA256(file)
	default:
		return nil, ErrInvalidPath
	}
}

func MD5(in io.Reader) ([]byte, error) {
	hash := md5.New()
	if _, err := io.Copy(hash, in); err != nil {
		return nil, err
	}

	return hash.Sum(nil), nil
}

func Blake3(in io.Reader) ([]byte, error) {
	hash := blake3.New()
	if _, err := io.Copy(hash, in); err != nil {
		return nil, err
	}

	return hash.Sum(nil), nil
}

// XXHash is fasted on M1 Mac and Windows X86
// It could hit the limit of the disk even PCI-E 4*4 SSD, so no need to concurrent it.
func XXHash(in io.Reader) ([]byte, error) {
	hash := xxh3.New()
	if _, err := io.Copy(hash, in); err != nil {
		return nil, err
	}

	return hash.Sum(nil), nil
}

func CRC32(in io.Reader) ([]byte, error) {
	hash := crc32.NewIEEE()
	if _, err := io.Copy(hash, in); err != nil {
		return nil, err
	}

	return hash.Sum(nil), nil
}

func SHA256(in io.Reader) ([]byte, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, in); err != nil {
		return nil, err
	}

	return hash.Sum(nil), nil
}
