package synced

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/tink-crypto/tink-go/v2/streamingaead/subtle"
	"github.com/tink-crypto/tink-go/v2/tink"
	"github.com/zeebo/xxh3"
)

const (
	encryptVersion  = 2
	fileHeader      = "FILY\x02FILE"
	indexHeader     = "FILY\x02INDX"
	keySize         = 32
	segmentSize     = 1 << 20
	maxMetadataSize = 1 << 20
)

var ErrInvalidEncryptConfig = errors.New("invalid backup key: use fily sync key")
var ErrChecksumNotMatch = errors.New("file size or checksum does not match metadata")

func GenerateKey() (string, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// NewBackupCipher uses the Tink AES256-GCM-HKDF 1 MiB streaming format.
func NewBackupCipher(encodedKey string) (tink.StreamingAEAD, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	// Existing 48-byte configuration secrets can serve as HKDF input for new
	// v2 backups. No bytes of the configuration are used as a stream nonce.
	if err != nil || (len(key) != keySize && len(key) != 48) {
		return nil, ErrInvalidEncryptConfig
	}
	return subtle.NewAESGCMHKDF(key, "SHA256", keySize, segmentSize, 0)
}

type Service struct {
	checksums db.FileChecksumStore
	bucketID  int
	markerID  *string
	config    *Config
	cipher    tink.StreamingAEAD
}

func NewService(config *Config) (*Service, error) {
	if config.Encrypt.Version != 0 && config.Encrypt.Version != encryptVersion {
		return nil, fmt.Errorf("unsupported encryption version %d", config.Encrypt.Version)
	}
	if config.Encrypt.Key == "" && len(config.Target) > 0 && !slices.ContainsFunc(config.Target, func(t Target) bool { return t.Encrypted }) {
		return &Service{markerID: config.MarkerID, config: config}, nil
	}
	primitive, err := NewBackupCipher(config.Encrypt.Key)
	if err != nil {
		return nil, err
	}
	return &Service{markerID: config.MarkerID, config: config, cipher: primitive}, nil
}

// writeAtomically publishes only after writing and closing the complete file.
func writeAtomically(dst string, write func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".fily-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = write(tmp)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func (s *Service) writeEncrypted(dst, header string, write func(io.Writer) error) error {
	if s.cipher == nil {
		return ErrInvalidEncryptConfig
	}
	return writeAtomically(dst, func(w io.Writer) error {
		if _, err := io.WriteString(w, header); err != nil {
			return err
		}
		stream, err := s.cipher.NewEncryptingWriter(w, []byte(header))
		if err != nil {
			return err
		}
		if err := write(stream); err != nil {
			return err
		}
		return stream.Close() // emits the authenticated final segment
	})
}

func (s *Service) decryptingReader(r io.Reader, header string) (io.Reader, error) {
	if s.cipher == nil {
		return nil, ErrInvalidEncryptConfig
	}
	prefix := make([]byte, len(header))
	if _, err := io.ReadFull(r, prefix); err != nil {
		return nil, err
	}
	if string(prefix) != header {
		return nil, errors.New("invalid Fily v2 header or object type")
	}
	return s.cipher.NewDecryptingReader(r, []byte(header))
}

// File payloads contain length-prefixed JSON metadata followed by the file bytes.
// Both live inside the same authenticated stream.
func (s *Service) EncryptCopy(meta Metadata, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return s.encryptFrom(meta, in, dst, nil)
}

func (s *Service) encryptFrom(meta Metadata, in io.Reader, dst string, verify func() error) error {
	meta.Version = encryptVersion
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if len(raw) > maxMetadataSize {
		return errors.New("file metadata too large")
	}
	return s.writeEncrypted(dst, fileHeader, func(w io.Writer) error {
		if err := binary.Write(w, binary.BigEndian, uint32(len(raw))); err != nil {
			return err
		}
		if _, err := w.Write(raw); err != nil {
			return err
		}
		err := copyChecked(w, in, meta)
		if verify != nil {
			return errors.Join(err, verify())
		}
		return err
	})
}

func copyChecked(w io.Writer, r io.Reader, meta Metadata) error {
	hash := xxh3.New()
	n, err := io.Copy(io.MultiWriter(w, hash), r)
	if err != nil {
		return err
	}
	if n != meta.Size || hex.EncodeToString(hash.Sum(nil)) != meta.Checksum {
		return ErrChecksumNotMatch
	}
	return nil
}

func (s *Service) DecryptCopy(src, dst string) (*Metadata, string, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, "", err
	}
	defer in.Close()
	meta, err := s.decryptStream(in, func(r io.Reader, meta Metadata) error {
		if dst == "" {
			dst = filepath.Base(meta.Path)
			if !filepath.IsLocal(dst) || dst == "." {
				return errors.New("invalid output filename")
			}
		}
		return writeAtomically(dst, func(w io.Writer) error { return copyChecked(w, r, meta) })
	})
	if err != nil {
		return nil, "", err
	}
	return meta, dst, nil
}

// DecryptTo streams into private staging storage. Discard the output on any
// error, since the final segment and checksum are verified only at EOF.
func (s *Service) DecryptTo(src string, w io.Writer) (*Metadata, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return s.DecryptStream(in, w)
}

// DecryptStream verifies an uploaded object without storing the ciphertext.
// As with DecryptTo, do not publish any bytes before it returns successfully.
func (s *Service) DecryptStream(in io.Reader, w io.Writer) (*Metadata, error) {
	return s.decryptStream(in, func(r io.Reader, meta Metadata) error { return copyChecked(w, r, meta) })
}

func (s *Service) decryptStream(in io.Reader, write func(io.Reader, Metadata) error) (*Metadata, error) {
	r, err := s.decryptingReader(in, fileHeader)
	if err != nil {
		return nil, err
	}
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	if size > maxMetadataSize {
		return nil, errors.New("file metadata too large")
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, err
	}
	var meta Metadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	if meta.Version != encryptVersion || meta.Size < 0 {
		return nil, errors.New("invalid v2 file metadata")
	}
	if err := write(r, meta); err != nil {
		return nil, err
	}
	return &meta, nil
}
