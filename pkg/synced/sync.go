package synced

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

type EncryptConfig struct {
	Key     string `json:"key"`
	Version int    `json:"version"`
}

type Config struct {
	MarkerID *string       `json:"bucketMarkerId,omitempty"`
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
	Verify       bool   `json:"verify,omitempty"` // Read and verify all existing payloads, even when metadata matches.
	Version      int    `json:"version"`          // -1 means keep all,0 means keep latest, n means keep n
}

type Index struct {
	MarkerID string      `json:"bucketMarkerId,omitempty"`
	Time     time.Time   `json:"time"`
	Source   string      `json:"source"`
	Items    []IndexItem `json:"items"`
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
	TargetSize    int64     `json:"targetSize,omitempty"`
	TargetModTime int64     `json:"targetModTime,omitempty"`
	Target        string    `json:"target"` // Relative mirror path or encrypted object name.
	Path          string    `json:"path"`
	Checksum      string    `json:"checksum"`
	IsDir         bool      `json:"isDir"`
	Size          int64     `json:"size"`
	ModTime       time.Time `json:"modTime"`
}

type FileItem struct {
	indexed  *db.File
	Root     string
	Path     string
	Rel      string
	Info     os.FileInfo
	Checksum string
}

func (file FileItem) openSource() (*os.File, error) {
	if file.Root != "" {
		if !file.Info.Mode().IsRegular() {
			return fs.OpenInBucket(file.Root, file.Rel)
		}
		if _, err := fs.VerifyPathInBucket(file.Root, file.Path); err != nil {
			return nil, err
		}
	}
	if file.Info.Mode().IsRegular() {
		return fs.OpenFileVersion(file.Path, file.Info)
	}
	return os.Open(file.Path)
}

func (file FileItem) checkVersion() error {
	if file.Info.Mode().IsRegular() {
		return fs.CheckFileVersion(file.Path, file.Info)
	}
	return nil
}

// Check the source independently of the file index: a scheduled or manual
// backup can begin before any watcher has seen the copy, or on an SMB share.
func checkQuietFiles(files []FileItem) error {
	if !slices.ContainsFunc(files, func(f FileItem) bool { return f.Info.Mode().IsRegular() }) {
		return nil
	}
	time.Sleep(fs.FileQuietPeriod)
	for _, file := range files {
		if !file.Info.Mode().IsRegular() {
			continue
		}
		f, err := file.openSource()
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// A symlink's own size and timestamp say nothing about the contents of its target.
func reusableChecksum(info os.FileInfo, size int64, modTime time.Time, checksum string) string {
	if !info.Mode().IsRegular() || size != info.Size() || !modTime.Equal(info.ModTime()) || len(checksum) != 16 {
		return ""
	}
	if _, err := strconv.ParseUint(checksum, 16, 64); err != nil {
		return ""
	}
	return strings.ToLower(checksum)
}

func (s *Service) collectFiles(cached map[string]db.FileChecksum) ([]FileItem, error) {
	var indexes []FileItem
	err := fs.WalkBucketFiles(s.config.Location, ".", s.markerID, func(rel string, info os.FileInfo) error {
		if rel == "." {
			return nil
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			log.Warnf("skipping unsupported backup entry %s (%s)", rel, info.Mode())
			return nil
		}
		path := filepath.Join(s.config.Location, rel)
		var checksum string
		var indexed *db.File
		if f, ok := cached[filepath.ToSlash(rel)]; ok {
			checksum = reusableChecksum(info, f.Size, f.ModTime, f.Checksum)
			if checksum == "" && info.Mode().IsRegular() && info.Size() == f.Size && info.ModTime().Equal(f.ModTime) {
				indexed = &db.File{ID: f.ID, BucketID: s.bucketID, Path: "/" + filepath.ToSlash(rel), Size: f.Size, ModTime: f.ModTime}
			}
		}
		indexes = append(indexes, FileItem{
			indexed:  indexed,
			Root:     s.config.Location,
			Path:     path,
			Info:     info,
			Rel:      rel,
			Checksum: checksum,
		})

		return nil
	})

	return indexes, err
}

// Plain manifests store the relative path in Target; encrypted manifests store it in Path.
func (idx *Index) byRelativePath(encrypted bool) map[string]*IndexItem {
	if idx == nil {
		return nil
	}
	items := make(map[string]*IndexItem, len(idx.Items))
	for i := range idx.Items {
		item := &idx.Items[i]
		key := item.Target
		if encrypted {
			key = item.Path
		}
		items[filepath.ToSlash(key)] = item
	}
	return items
}

// Only hashes obtained from the source (its file index or a live read) are
// shared across targets. A manifest can supply a missing hash for its own target.
func (s *Service) filesForTarget(files []FileItem, last *Index, previous map[string]*IndexItem) ([]FileItem, error) {
	sameSource := last != nil && last.MarkerID == s.sourceMarkerID() &&
		(last.MarkerID != "" || last.Source == s.config.Location)
	ready := slices.Clone(files)
	for i, file := range files {
		if file.Info.IsDir() || file.Checksum != "" {
			continue
		}
		old := previous[filepath.ToSlash(file.Rel)]
		if sameSource && old != nil && !old.IsDir {
			if sum := reusableChecksum(file.Info, old.Size, old.ModTime, old.Checksum); sum != "" {
				ready[i].Checksum = sum
				continue
			}
		}
		hash, err := fs.HashFileVersion(file.Path, file.Info)
		if err != nil {
			return nil, err
		}
		if file.indexed != nil && s.checksums != nil {
			if err := s.checkSource(); err != nil {
				return nil, err
			}
			if err := s.checksums.SaveFileChecksum(file.indexed, hash); err != nil {
				log.Warnf("cannot cache backup checksum for %s: %v", file.Rel, err)
			}
		}
		files[i].Checksum = hex.EncodeToString(hash)
		ready[i].Checksum = files[i].Checksum
	}
	return ready, nil
}

type Metadata struct {
	Object   string `json:"object,omitempty"`
	Version  int    `json:"version"`
	Checksum string `json:"checksum"`
	Size     int64  `json:"size"`
	Path     string `json:"path"`
}

func (m *Metadata) String() string {
	return fmt.Sprintf("Version: %d, Checksum: %s, Size: %d, Path: %s", m.Version, m.Checksum, m.Size, m.Path)
}

func (s *Service) checkSource() error {
	if s.markerID == nil {
		return nil
	}
	return fs.CheckBucketMarker(s.config.Location, *s.markerID)
}

func (s *Service) sourceMarkerID() string {
	if s.markerID == nil {
		return ""
	}
	return *s.markerID
}

// Standalone CLI syncs also honor the identity recorded by a managed bucket.
func (s *Service) checkPreviousMarker(last *Index) error {
	if last != nil && last.MarkerID != "" {
		if s.markerID == nil || *s.markerID != last.MarkerID {
			return fmt.Errorf("%w：备份属于其他存储桶", fs.ErrBucketOffline)
		}
	}
	return s.checkSource()
}

// SyncBucket loads a fresh bucket index for each managed backup, including manual snapshots.
func (s Service) SyncBucket(reader db.FileChecksumStore, bucketID int) error {
	s.checksums, s.bucketID = reader, bucketID
	cached, err := reader.FileChecksums(bucketID)
	if err != nil {
		log.Warnf("cannot read file checksums for bucket %d: %v; using backup index", bucketID, err)
		cached = nil
	}
	return s.sync(cached)
}

func (s Service) Sync() error {
	return s.sync(nil)
}

func (s Service) sync(cached map[string]db.FileChecksum) error {
	// Absolute source names distinguish standalone backups started in different
	// working directories. Do not mutate the config shared by future runs.
	config := *s.config
	if config.Location == "" {
		return errors.New("missing backup source directory")
	}
	source, err := filepath.Abs(config.Location)
	if err != nil {
		return err
	}
	config.Location = source
	if err := validateTargets(source, config.Target); err != nil {
		return err
	}
	s.config = &config
	if s.markerID == nil {
		id, err := fs.ReadBucketMarker(s.config.Location)
		if err == nil {
			s.markerID = &id
		} else if !errors.Is(err, fs.ErrMarkerMissing) {
			return err
		}
	}
	files, err := s.collectFiles(cached)
	if err != nil {
		return err
	}
	if err := checkQuietFiles(files); err != nil {
		return err
	}
	for _, target := range s.config.Target {
		if err := s.checkSource(); err != nil {
			return err
		}
		if target.Encrypted {
			err = s.syncEncrypted(files, target)
		} else {
			err = s.syncPlain(files, target)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) readPlainIndex(location string) (*Index, error) {
	file, err := os.Open(filepath.Join(location, "index"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var index Index
	err = json.NewDecoder(file).Decode(&index)
	return &index, err
}

func (item *IndexItem) recordTarget(info os.FileInfo) {
	item.TargetSize = info.Size()
	item.TargetModTime = info.ModTime().UnixNano()
}

func (item *IndexItem) matchesTarget(info os.FileInfo) bool {
	return item.TargetModTime != 0 && item.TargetSize == info.Size() && item.TargetModTime == info.ModTime().UnixNano()
}
