package synced

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

const objectDir = "fily-v2-objects"

// CheckTargetMode prevents mixing an existing mirror and an encrypted backup in one directory.
func CheckTargetMode(dir string, encrypted bool) error {
	f, err := os.Open(filepath.Join(dir, ".sync", "latest", "index"))
	if errors.Is(err, os.ErrNotExist) {
		if !encrypted {
			return checkNewMirror(dir)
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	var header [len(indexHeader)]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return err
	}
	if (string(header[:]) == indexHeader) != encrypted {
		return ErrTargetModeMismatch
	}
	return nil
}

var ErrTargetModeMismatch = errors.New("existing backup uses a different encryption mode")

func (s *Service) ReadIndex(location string) (*Index, error) {
	return s.readEncryptedIndex(filepath.Join(location, ".sync", "latest", "index"))
}

func (s *Service) readEncryptedIndex(filename string) (*Index, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := s.decryptingReader(f, indexHeader)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(r)
	var index Index
	if err := d.Decode(&index); err != nil {
		return nil, err
	}
	// A successful JSON decode need not have consumed Tink's final segment.
	var extra json.RawMessage
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing index data")
		}
		return nil, err
	}
	return &index, nil
}

func (s *Service) writeIndex(filename string, index *Index) error {
	return s.writeEncrypted(filename, indexHeader, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(index)
	})
}

func validObject(name string) bool {
	id := strings.TrimSuffix(path.Base(name), ".bin")
	_, err := hex.DecodeString(id)
	return err == nil && len(id) == 32 && name == objectDir+"/"+id+".bin"
}

func (s *Service) syncEncrypted(files []FileItem, target Target) error {
	if target.Version < -1 {
		return errors.New("invalid backup retention")
	}
	root := target.Location
	state := filepath.Join(root, ".sync")
	if err := os.MkdirAll(state, 0o755); err != nil {
		return err
	}
	// Index publication and pruning must not race another backup's new objects.
	lock := flock.New(filepath.Join(state, "v2.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()

	last, err := s.ReadIndex(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot read previous backup index: %w", err)
	}
	if err := s.checkPreviousMarker(last); err != nil {
		return err
	}
	latest := filepath.Join(state, "latest")
	history := filepath.Join(state, "v2-history")
	if last == nil {
		// An absent manifest on a previously populated disk is not a new backup.
		for _, dir := range []string{filepath.Join(root, objectDir), history} {
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if len(entries) != 0 {
				return errors.New("backup index missing from populated v2 backup")
			}
		}
	}
	previous := last.byRelativePath(true)
	ready, err := s.filesForTarget(files, last, previous)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, objectDir), 0o755); err != nil {
		return err
	}
	// Before publication, only newly written blobs belong to this attempt.
	var created []string
	published := false
	defer func() {
		if !published {
			for _, name := range created {
				os.Remove(filepath.Join(root, name))
			}
		}
	}()
	next := &Index{MarkerID: s.sourceMarkerID(), Time: time.Now().UTC(), Source: s.config.Location}
	for _, file := range ready {
		old := previous[filepath.ToSlash(file.Rel)]
		item, err := s.backupItem(root, file, old, target.Verify)
		if err != nil {
			return err
		}
		if !item.IsDir && (old == nil || item.Target != old.Target) {
			created = append(created, item.Target)
		}
		next.Items = append(next.Items, item)
	}
	if err := s.checkSource(); err != nil {
		return err
	}
	if last != nil && target.Version != 0 {
		if err := os.MkdirAll(history, 0o755); err != nil {
			return err
		}
		if err := s.writeIndex(filepath.Join(history, strconv.FormatInt(last.Time.UnixNano(), 10)), last); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(latest, 0o755); err != nil {
		return err
	}
	if err := s.checkSource(); err != nil {
		return err
	}
	if err := s.writeIndex(filepath.Join(latest, "index"), next); err != nil {
		return err
	}
	published = true
	if err := s.checkSource(); err != nil {
		return err
	}
	return s.pruneEncrypted(root, history, next, target.Version)
}

func (s *Service) backupItem(root string, file FileItem, old *IndexItem, verify bool) (IndexItem, error) {
	item := IndexItem{
		Path:     filepath.ToSlash(file.Rel),
		Size:     file.Info.Size(),
		IsDir:    file.Info.IsDir(),
		ModTime:  file.Info.ModTime(),
		Checksum: file.Checksum,
	}
	if item.IsDir {
		return item, nil
	}
	if old != nil && old.Checksum == item.Checksum && old.Size == item.Size && validObject(old.Target) {
		info, err := os.Lstat(filepath.Join(root, old.Target))
		if err == nil && info.Mode().IsRegular() {
			// Authenticate legacy objects once. A changed size is sufficient to
			// reject a truncated object without decrypting it.
			valid := !verify && old.matchesTarget(info)
			if !valid && (old.TargetSize == 0 || old.TargetSize == info.Size()) {
				_, checkErr := s.RestoreItem(root, *old, io.Discard)
				valid = checkErr == nil
			}
			if valid {
				item.Target = old.Target
				item.recordTarget(info)
				return item, nil
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return item, err
		}
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return item, err
	}
	item.Target = objectDir + "/" + hex.EncodeToString(id[:]) + ".bin"
	meta := Metadata{Object: item.Target, Path: item.Path, Size: item.Size, Checksum: item.Checksum}
	in, err := file.openSource()
	if err != nil {
		return item, err
	}
	defer in.Close()
	dst := filepath.Join(root, item.Target)
	if err := s.encryptFrom(meta, in, dst, file.checkVersion); err != nil {
		return item, err
	}
	info, err := os.Stat(dst)
	if err != nil {
		_ = os.Remove(dst)
		return item, err
	}
	item.recordTarget(info)
	return item, nil
}

// Only remove managed blobs after all retained manifests have authenticated.
func (s *Service) pruneEncrypted(root, history string, latest *Index, keep int) error {
	used := make(map[string]bool)
	mark := func(index *Index) {
		for _, item := range index.Items {
			used[item.Target] = true
		}
	}
	mark(latest)
	entries, err := os.ReadDir(history)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var times []int64
	for _, e := range entries {
		t, err := strconv.ParseInt(e.Name(), 10, 64)
		if err == nil && !e.IsDir() && strconv.FormatInt(t, 10) == e.Name() {
			times = append(times, t)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] > times[j] })
	for i, t := range times {
		filename := filepath.Join(history, strconv.FormatInt(t, 10))
		if keep >= 0 && i >= keep {
			if err := s.checkSource(); err != nil {
				return err
			}
			if err := os.Remove(filename); err != nil {
				return err
			}
			continue
		}
		index, err := s.readEncryptedIndex(filename)
		if err != nil {
			return err
		}
		mark(index)
	}
	objects, err := os.ReadDir(filepath.Join(root, objectDir))
	if err != nil {
		return err
	}
	for _, e := range objects {
		name := objectDir + "/" + e.Name()
		if validObject(name) && !used[name] && e.Type().IsRegular() {
			if err := s.checkSource(); err != nil {
				return err
			}
			if err := os.Remove(filepath.Join(root, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
