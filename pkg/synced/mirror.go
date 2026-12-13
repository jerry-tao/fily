package synced

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/jerry-tao/fily/pkg/fs"
)

var ErrNonEmptyMirror = errors.New("new mirror requires an empty directory")

// A failed first run may have created the lock but never published an index.
func checkNewMirror(root string) error {
	for _, part := range []string{".sync", "latest", "mirror.lock"} {
		entries, err := os.ReadDir(root)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return nil
		}
		if len(entries) != 1 || entries[0].Name() != part || (part != "mirror.lock" && !entries[0].IsDir()) {
			return fmt.Errorf("%w: %s", ErrNonEmptyMirror, root)
		}
		root = filepath.Join(root, part)
	}
	return nil
}

func mirrorPath(rel string) error {
	top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || rel == "." || strings.EqualFold(top, ".sync") {
		return fmt.Errorf("invalid mirror path %q", rel)
	}
	return nil
}

// The walk and saved manifests list parents before their children. Validate
// existing entries in that order so a replacement symlink is never traversed.
func existingMirror(root string, last *Index) (map[string]os.FileInfo, error) {
	existing := make(map[string]os.FileInfo)
	if last == nil {
		return existing, checkNewMirror(root)
	}
	dirs := map[string]bool{".": true}
	for _, item := range last.Items {
		if err := mirrorPath(item.Target); err != nil {
			return nil, err
		}
		if !dirs[filepath.Dir(item.Target)] {
			return nil, fmt.Errorf("missing mirror parent for %q", item.Target)
		}
		if item.IsDir {
			dirs[item.Target] = true
		}
		path := filepath.Join(root, item.Target)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() != item.IsDir || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, fmt.Errorf("unexpected mirror entry type: %s", path)
		}
		existing[item.Target] = info
	}
	return existing, nil
}

func canReuse(dst string, info os.FileInfo, old, next *IndexItem, verify bool) (bool, error) {
	if info == nil || old == nil || old.IsDir != next.IsDir {
		return false, nil
	}
	if next.IsDir {
		return true, nil
	}
	if old.Checksum != next.Checksum || info.Size() != next.Size {
		return false, nil
	}
	if !verify && old.matchesTarget(info) {
		return true, nil
	}
	sum, err := fs.HashFileVersion(dst, info)
	return hex.EncodeToString(sum) == next.Checksum, err
}

func stageMirrorFile(dst string, file FileItem) error {
	in, err := file.openSource()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = copyChecked(out, in, Metadata{Size: file.Info.Size(), Checksum: file.Checksum})
	if err == nil {
		err = out.Chmod(file.Info.Mode().Perm())
	}
	return errors.Join(err, out.Close(), file.checkVersion())
}

// Keep displaced files on this volume until the new index is committed.
// Undo changes in reverse order, including directory/file type transitions.
type mirrorChange struct {
	undo []func() error
}

func (m *mirrorChange) move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	m.undo = append(m.undo, func() error { return os.Rename(to, from) })
	return nil
}

func (m *mirrorChange) retire(root, archive string, item IndexItem, info os.FileInfo) error {
	dst := filepath.Join(root, item.Target)
	if item.IsDir {
		// Children have already been handled. Never take unrelated files with us.
		children, err := os.ReadDir(dst)
		if err != nil {
			return err
		}
		if len(children) > 0 {
			return nil
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
		m.undo = append(m.undo, func() error { return os.Mkdir(dst, info.Mode().Perm()) })
		return nil
	}
	saved := filepath.Join(archive, item.Target)
	if err := os.MkdirAll(filepath.Dir(saved), 0700); err != nil {
		return err
	}
	return m.move(dst, saved)
}

func (m *mirrorChange) publish(dst, staged string, mode os.FileMode) error {
	if mode.IsDir() {
		if err := os.Mkdir(dst, mode.Perm()); err != nil {
			return err
		}
	} else {
		// Reserve the actual destination spelling. Reject both unmanaged
		// files and two different source paths that alias on this volume.
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		err = f.Close()
		if err == nil {
			err = os.Rename(staged, dst)
		}
		if err != nil {
			return errors.Join(err, os.Remove(dst))
		}
	}
	m.undo = append(m.undo, func() error { return os.Remove(dst) })
	return nil
}

func writePlainIndex(dir string, idx *Index) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return writeAtomically(filepath.Join(dir, "index"), func(w io.Writer) error {
		return json.NewEncoder(w).Encode(idx)
	})
}

func (s *Service) syncPlain(files []FileItem, target Target) (err error) {
	root := target.Location
	state := filepath.Join(root, ".sync")
	latest := filepath.Join(state, "latest")
	if err := CheckTargetMode(root, false); err != nil {
		return err
	}
	if err := os.MkdirAll(latest, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(latest, "mirror.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()
	last, err := s.readPlainIndex(latest)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.checkPreviousMarker(last); err != nil {
		return err
	}
	existing, err := existingMirror(root, last)
	if err != nil {
		return err
	}
	previous := last.byRelativePath(false)
	ready, err := s.filesForTarget(files, last, previous)
	if err != nil {
		return err
	}

	work, err := os.MkdirTemp(state, ".mirror-*")
	if err != nil {
		return err
	}
	var change mirrorChange
	defer func() {
		if err != nil {
			var failed error
			for _, undo := range slices.Backward(change.undo) {
				failed = errors.Join(failed, undo())
			}
			if failed != nil {
				err = errors.Join(err, fmt.Errorf("mirror rollback incomplete, retained %s: %w", work, failed))
				return
			}
		}
		err = errors.Join(err, os.RemoveAll(work))
	}()
	next := Index{Time: time.Now().UTC(), Source: s.config.Location, MarkerID: s.sourceMarkerID()}
	if last != nil && next.Time.UnixMilli() <= last.Time.UnixMilli() {
		next.Time = last.Time.Add(time.Millisecond)
	}
	reuse := make(map[string]bool)
	// Stage and verify all new bytes before displacing any previous file.
	for i, file := range ready {
		rel := file.Rel
		if err := mirrorPath(rel); err != nil {
			return err
		}
		item := IndexItem{Path: file.Path, Target: rel, Size: file.Info.Size(), ModTime: file.Info.ModTime(), IsDir: file.Info.IsDir(), Checksum: file.Checksum}
		info := existing[rel]
		ok, err := canReuse(filepath.Join(root, rel), info, previous[filepath.ToSlash(rel)], &item, target.Verify)
		if err != nil {
			return err
		}
		if ok {
			reuse[rel] = true
			if !item.IsDir {
				item.recordTarget(info)
			}
		} else if !item.IsDir {
			staged := filepath.Join(work, strconv.Itoa(i))
			if err := stageMirrorFile(staged, file); err != nil {
				return err
			}
			info, err = os.Stat(staged)
			if err != nil {
				return err
			}
			item.recordTarget(info)
		}
		next.Items = append(next.Items, item)
	}

	if last != nil {
		saved := filepath.Join(work, "previous")
		for _, item := range slices.Backward(last.Items) {
			if reuse[item.Target] || existing[item.Target] == nil {
				continue
			}
			if err := s.checkSource(); err != nil {
				return err
			}
			if err := change.retire(root, saved, item, existing[item.Target]); err != nil {
				return err
			}
		}
		if target.Version != 0 {
			// Keep historical payload paths stable. Reserve .sync for metadata
			// so a user file called "index" cannot overwrite the manifest.
			if err := writePlainIndex(filepath.Join(saved, ".sync"), last); err != nil {
				return err
			}
			history := filepath.Join(state, strconv.FormatInt(last.Time.UnixMilli(), 10))
			if err := change.move(saved, history); err != nil {
				return err
			}
		}
	}
	for i, file := range ready {
		if reuse[file.Rel] {
			continue
		}
		if err := s.checkSource(); err != nil {
			return err
		}
		if err := change.publish(filepath.Join(root, file.Rel), filepath.Join(work, strconv.Itoa(i)), file.Info.Mode()); err != nil {
			return err
		}
	}
	if err := s.checkSource(); err != nil {
		return err
	}
	if err := writePlainIndex(latest, &next); err != nil {
		return err
	}
	change.undo = nil // A pruning failure must never undo the published generation.
	return s.prunePlain(state, target.Version)
}

// ReadDir sorts timestamp names oldest first. Ignore temporary and unrelated
// directories, including numeric ones with no matching Fily manifest.
func (s *Service) prunePlain(state string, keep int) error {
	if keep < 0 {
		return nil
	}
	entries, err := os.ReadDir(state)
	if err != nil {
		return err
	}
	var history []string
	for _, entry := range entries {
		stamp, err := strconv.ParseInt(entry.Name(), 10, 64)
		if err != nil || !entry.IsDir() || len(entry.Name()) != 13 {
			continue
		}
		dir := filepath.Join(state, entry.Name())
		idx, err := s.readPlainIndex(filepath.Join(dir, ".sync"))
		if errors.Is(err, os.ErrNotExist) {
			idx, err = s.readPlainIndex(dir)
		} // legacy archives
		if err == nil && idx.Time.UnixMilli() == stamp {
			history = append(history, dir)
		}
	}
	for len(history) > keep {
		if err := s.checkSource(); err != nil {
			return err
		}
		if err := os.RemoveAll(history[0]); err != nil {
			return err
		}
		history = history[1:]
	}
	return nil
}
