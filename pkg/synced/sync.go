package synced

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/zeebo/xxh3"
)

const (
	encryptVersion        = 1
	defaultEncryptVersion = 1
)

type EncryptConfig struct {
	Key     string `json:"key"`
	Version int    `json:"version"`
}

type Config struct {
	Encrypt  EncryptConfig `json:"encrypt"`
	Location string        `json:"location"`
	Target   []Target      `json:"target"`
}

// find by path could be tricky when we keep it but the location is different
type Target struct {
	Location     string `json:"location"`
	Encrypted    bool   `json:"encrypted"`
	Compressed   bool   `json:"compressed"`
	IncreaseOnly bool   `json:"increaseOnly"`
	Version      int    `json:"version"` // -1 means keep all,0 means keep latest, n means keep n
}

var ErrInvalidEncryptConfig = errors.New("invalid encrypt config, key and nonce must be base64 string")

// TODO do we need to check the key and nonce length, if no target is encrypted, we can skip it.
func NewService(config *Config) (*Service, error) {
	if config.Encrypt.Version == 0 {
		config.Encrypt.Version = defaultEncryptVersion
	}
	data, err := base64.StdEncoding.DecodeString(config.Encrypt.Key)
	if err != nil {
		return nil, err
	}
	if len(data) != KeyLength+NonceLength {
		return nil, ErrInvalidEncryptConfig
	}
	key := data[:KeyLength]
	nonce := data[KeyLength:]

	cipherBlock, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != cipherBlock.BlockSize() {
		return nil, ErrInvalidEncryptConfig
	}

	return &Service{
		config: config,
		key:    key,
		b:      cipherBlock,
		nonce:  nonce,
	}, nil
}

type Service struct {
	config *Config
	key    []byte
	nonce  []byte
	b      cipher.Block
}

func (s *Service) newWriter(w io.Writer) io.Writer {
	return &cipher.StreamWriter{
		S: cipher.NewCTR(s.b, s.nonce),
		W: w,
	}
}

func (s *Service) newReader(r io.Reader) io.Reader {
	return &cipher.StreamReader{
		S: cipher.NewCTR(s.b, s.nonce),
		R: r,
	}
}

type Index struct {
	Time   time.Time   `json:"time"`
	Source string      `json:"source"`
	Items  []IndexItem `json:"items"`
}

func (i *Index) IndexPath(path string) (*IndexItem, bool) {
	for _, item := range i.Items {
		if item.Path == path {
			return &item, true
		}
	}

	return nil, false
}

type IndexItem struct {
	Target   string    `json:"target"` // only exists if encrypted
	Path     string    `json:"path"`
	Checksum string    `json:"checksum"`
	IsDir    bool      `json:"isDir"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"modTime"`
}

type FileItem struct {
	Path     string
	Rel      string
	Info     os.FileInfo
	Checksum string
}

func (s *Service) collectFiles() ([]FileItem, error) {
	var indexes []FileItem
	err := filepath.Walk(s.config.Location, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if path == s.config.Location {
			return nil
		}

		if fs.IsHidden(path) {
			if info.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		var checksum []byte
		if !info.IsDir() {
			checksum, err = fs.Hash("xxh3", path)
			if err != nil {
				return err
			}
		}
		rel, err := filepath.Rel(s.config.Location, path)
		if err != nil {
			return err
		}

		indexes = append(indexes, FileItem{
			Path:     path,
			Info:     info,
			Rel:      rel,
			Checksum: hex.EncodeToString(checksum),
		})

		return nil
	})

	return indexes, err
}

type Metadata struct {
	Version  int    `json:"version"`
	Checksum string `json:"checksum"`
	Size     int64  `json:"size"`
	Path     string `json:"path"`
}

func (m *Metadata) String() string {
	return fmt.Sprintf("Version: %d, Checksum: %s, Size: %d, Path: %s", m.Version, m.Checksum, m.Size, m.Path)
}

// TODO test encrypt with version
func (s *Service) processEncryptItem(index FileItem, target Target) (string, error) {
	var err error
	// TODO repeat content will be a problem
	// FIXED we md5 the path to prevent this, check the repeat file not our mission
	checksum := index.Checksum
	meta := Metadata{
		Version:  encryptVersion,
		Checksum: index.Checksum,
		Size:     index.Info.Size(),
		Path:     index.Path,
	}

	pm5 := strconv.FormatUint(xxh3.HashString(index.Path), 10)

	// TODO if same folder same file diff name, it could be a problem.
	_ = os.MkdirAll(filepath.Join(target.Location, pm5), os.ModePerm)
	targetLocation := filepath.Join(target.Location, pm5, checksum+".bin")
	// TODO only take the first two bytes?
	newTarget := filepath.Join(pm5, checksum+".bin")
	err = s.EncryptCopy(meta, index.Path, targetLocation)
	if err != nil {
		return "", err
	}

	return newTarget, nil
}

func (s *Service) processBackup(index FileItem, last *Index, target Target) error {
	old, ok := last.IndexPath(index.Path)
	// old file not exist, ignore it.
	if !ok {
		return nil
	}
	// no changed file, ignore it.
	if (old.IsDir && index.Info.IsDir()) || (old.Checksum == index.Checksum) {
		return nil
	}
	if target.Version == 0 {
		return os.RemoveAll(filepath.Join(target.Location, old.Target))
	}

	_ = os.MkdirAll(filepath.Join(target.Location, ".sync", "latest", filepath.Dir(old.Target)), os.ModePerm)

	return os.Rename(filepath.Join(target.Location, old.Target), filepath.Join(target.Location, ".sync", "latest", old.Target))
}

func (s *Service) processItem(index FileItem, last *Index, target Target) (*IndexItem, error) {
	var err error
	// TODO but if we process backup first, then it won't be able to recover,consider using tmp folder.

	if err = s.processBackup(index, last, target); err != nil {
		return nil, err
	}
	indexItem := IndexItem{
		Path:     index.Path,
		Checksum: index.Checksum,
		IsDir:    index.Info.IsDir(),
		Size:     index.Info.Size(),
		ModTime:  index.Info.ModTime(),
		Target:   index.Rel,
	}

	if target.Encrypted {
		indexItem.Target, err = s.processEncryptItem(index, target)
		if err != nil {
			return nil, err
		}

		return &indexItem, nil
	}

	lastItem, _ := last.IndexPath(index.Path)

	// if lastItem is dir, the checksum won't match
	if lastItem != nil && lastItem.Checksum == index.Checksum {
		return lastItem, nil
	}
	if index.Info.IsDir() {
		if err = os.MkdirAll(filepath.Join(target.Location, index.Rel), index.Info.Mode()); err != nil {
			return nil, err
		}

		return &indexItem, nil
	}

	if err = fs.CopyFile(index.Path, filepath.Join(target.Location, index.Rel)); err != nil {
		return nil, err
	}

	return &indexItem, nil
}

func (s *Service) Sync() error {
	files, err := s.collectFiles()
	if err != nil {
		return err
	}

	for _, target := range s.config.Target {
		// TODO check the location is exist and not a file
		_ = os.MkdirAll(filepath.Join(target.Location, ".sync"), os.ModePerm)
		latest := Index{
			Time:   time.Now(),
			Source: s.config.Location,
		}
		last, _ := s.readIndex(filepath.Join(target.Location, ".sync", "latest"), target.Encrypted)
		// we create an empty last to prevent a lot of nil check
		if last == nil {
			last = &Index{}
		}

		for _, index := range files {
			// encrypted will ignore the dir
			if target.Encrypted && index.Info.IsDir() {
				continue
			}

			var item *IndexItem
			item, err = s.processItem(index, last, target)
			if err != nil {
				// TODO clean the tmp file
				return err
			}

			latest.Items = append(latest.Items, *item)
		}

		if err = s.postClean(last, latest, target); err != nil {
			// TODO clean the tmp file
			return err
		}
		if err = s.saveIndex(target.Location, latest, target.Encrypted, target.Version); err != nil {
			return err
		}
	}

	return nil
}

// This clean the file exist in last sync but not this time.
func (s *Service) postClean(last *Index, latest Index, target Target) error {
	for _, lastItem := range last.Items {
		// 上一次同步的文件这次是否存在
		_, ok := latest.IndexPath(lastItem.Path)
		if ok {
			continue
		}
		// 不存在，并且version为0，则删除
		if target.Version == 0 {
			_ = os.RemoveAll(filepath.Join(target.Location, lastItem.Target))
		} else {
			// 存在，并且version不为0，则移动到latest
			err := os.Rename(filepath.Join(target.Location, lastItem.Target), filepath.Join(target.Location, ".sync", "latest", lastItem.Target))
			if err != nil {
				log.Errorf("rename %s to %s failed: %v",
					filepath.Join(target.Location, lastItem.Target),
					filepath.Join(target.Location, ".sync", "latest", lastItem.Target),
					err)

				return err
			}
		}
	}

	return nil
}

// TODO it's seem broken, rebuild the index?
func (s *Service) saveIndex(location string, index Index, encrypt bool, keepIndex int) error {
	var err error

	var last *Index
	last, err = s.readIndex(filepath.Join(location, ".sync", "latest"), encrypt)

	if err == nil {
		err = os.Rename(
			filepath.Join(location, ".sync", "latest"),
			filepath.Join(location, ".sync", strconv.FormatInt(last.Time.UnixMilli(), 10)))
		if err != nil {
			return err
		}
	}

	// if too many index files, remove the oldest
	var entries []os.DirEntry
	entries, err = os.ReadDir(filepath.Join(location, ".sync"))
	if err != nil {
		return err
	}
	entryLength := len(entries)
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() > entries[j].Name()
	})

	for i := 0; keepIndex != -1 && i < entryLength-keepIndex; i++ {
		os.RemoveAll(filepath.Join(location, ".sync", entries[i].Name()))
	}

	err = os.Mkdir(filepath.Join(location, ".sync", "latest"), os.ModePerm)
	if err != nil {
		return err
	}

	file, err := os.Create(filepath.Join(location, ".sync", "latest", "index"))
	if err != nil {
		return err
	}

	defer file.Close()

	var encoder *json.Encoder

	if encrypt {
		w := s.newWriter(file)
		encoder = json.NewEncoder(w)
	} else {
		encoder = json.NewEncoder(file)
	}

	return encoder.Encode(index)
}

func (s *Service) readIndex(location string, encrypt bool) (*Index, error) {
	file, err := os.Open(filepath.Join(location, "index"))
	if err != nil {
		return nil, err
	}

	defer file.Close()

	var decoder *json.Decoder

	if encrypt {
		r := s.newReader(file)
		decoder = json.NewDecoder(r)
	} else {
		decoder = json.NewDecoder(file)
	}
	index := Index{}
	err = decoder.Decode(&index)

	return &index, err
}

//// Encrypt encrypt the reader and write to writer
// func (s *Service) Encrypt(r io.Reader, w io.Writer) error {
//	stream := cipher.NewCTR(s.b, s.nonce)
//	writer := &cipher.StreamWriter{S: stream, W: w}
//	_, err := io.Copy(writer, r)
//	return err
//}
//
//func (s *Service) Decrypt(r io.Reader, w io.Writer) error {
//	stream := cipher.NewCTR(s.b, s.nonce)
//	reader := &cipher.StreamReader{S: stream, R: r}
//	_, err := io.Copy(w, reader)
//	return err
//}

const (
	headerLength = 4
	KeyLength    = 32
	// TODO why no test check the nonce length error
	NonceLength = 16
)

func (s *Service) EncryptCopy(meta Metadata, src, dst string) error {
	file, err := os.Create(dst)
	if err != nil {
		return err
	}

	defer file.Close()
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	cb, err := aes.NewCipher(s.key)
	if err != nil {
		return err
	}
	buf := bytes.NewBuffer([]byte{})
	stream := cipher.NewCTR(cb, s.nonce)
	writer := &cipher.StreamWriter{S: stream, W: buf}
	n, err := writer.Write(metaRaw)
	if err != nil {
		return err
	}
	length := make([]byte, headerLength)
	binary.BigEndian.PutUint32(length, uint32(n))
	_, err = file.Write(length)
	if err != nil {
		return err
	}
	_, err = file.Write(buf.Bytes())
	if err != nil {
		return err
	}
	writer.W = file
	outFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer outFile.Close()
	_, err = io.Copy(writer, outFile)

	return err
}

var ErrChecksumNotMatch = errors.New("checksum not match")

// DecryptCopy decrypt the src file and write to dst file
// TODO A little tricky, if the checksum not match, we still create file and return error as a warning
// Consider return a result struct rather than error
func (s *Service) DecryptCopy(src, dst string) (*Metadata, string, error) {
	file, err := os.Open(src)
	if err != nil {
		return nil, "", err
	}

	defer file.Close()

	var length uint32
	err = binary.Read(file, binary.BigEndian, &length)
	if err != nil {
		return nil, "", err
	}
	cb, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, "", err
	}
	stream := cipher.NewCTR(cb, s.nonce)
	reader := &cipher.StreamReader{S: stream, R: file}
	buf := make([]byte, length)
	_, err = reader.Read(buf)
	if err != nil {
		return nil, "", err
	}
	meta := Metadata{}
	err = json.Unmarshal(buf, &meta)
	if err != nil {
		return nil, "", err
	}

	if len(dst) == 0 {
		dst = filepath.Base(meta.Path)
	}
	writer, err := os.Create(dst)
	if err != nil {
		return nil, "", err
	}
	_, err = io.Copy(writer, reader)
	if err != nil {
		return nil, "", err
	}

	writer.Close()
	checksum, err := fs.Hash("xxh3", dst)
	if err != nil {
		return nil, "", err
	}
	ts := hex.EncodeToString(checksum)
	if ts != meta.Checksum {
		return &meta, dst, ErrChecksumNotMatch
	}

	return &meta, dst, nil
}

func (s *Service) ReadIndex(location string) (*Index, error) {
	return s.readIndex(filepath.Join(location, ".sync", "latest"), true)
}
