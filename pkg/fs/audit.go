package fs

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
)

func indexedState(f *db.File) *audit.State {
	if f == nil {
		return nil
	}
	state := &audit.State{FileID: f.ID, IsDir: f.IsDir, Size: f.Size, ModTime: f.ModTime.UTC()}
	if len(f.Checksum) == 8 {
		state.Checksum = hex.EncodeToString(f.Checksum)
	}
	return state
}

// One scan can span rotations and overlap scans of other buckets.
type scanAudit struct {
	event  audit.Event
	counts audit.Counts
}

func beginScan(bucket *db.Bucket, source string) *scanAudit {
	if !audit.Enabled() {
		return nil
	}
	s := &scanAudit{event: audit.Event{
		Actor: audit.Actor{Source: source}, Action: "scan",
		Bucket: bucket.Name, BucketID: bucket.ID,
		ScanID: strconv.FormatInt(time.Now().UnixNano(), 10),
	}}
	start := s.event
	start.Status = "started"
	start.Record(nil)
	return s
}

func (s *scanAudit) finish(err error) {
	if s == nil {
		return
	}
	e := s.event
	e.Counts = &s.counts
	if s.counts.Deferred > 0 && s.counts.Failed == 0 && (err == nil || errors.Is(err, ErrFileChanging)) {
		e.Status = "deferred"
	}
	e.Record(err)
}

func (s *scanAudit) entry(path string, before, after *db.File, err error) {
	if s == nil || (path == "/" && err == nil) {
		return
	}
	e := s.event
	e.Action, e.Path = "scan_entry", path
	switch {
	case errors.Is(err, ErrFileChanging):
		s.counts.Deferred++
		e.Status = "deferred"
		err = ErrFileChanging
	case err != nil:
		s.counts.Failed++
	case after == nil:
		s.counts.Removed++
		e.Change = "removed"
	case before == nil:
		s.counts.Added++
		e.Change = "added"
	case sameIndexedVersion(before, after):
		// A watcher may recheck a hash or an index may fill a missing one
		// without any evidence of a change to the file itself.
		s.counts.Unchanged++
		return
	default:
		s.counts.Modified++
		e.Change = "modified"
	}
	e.Before, e.After = indexedState(before), indexedState(after)
	e.Record(err)
}

func sameIndexedVersion(a, b *db.File) bool {
	return a == b || (a.Mod.Type() == b.Mod.Type() && a.IsDir == b.IsDir &&
		a.ModTime.Equal(b.ModTime) && a.Size == b.Size &&
		(len(a.Checksum) == 0 || len(b.Checksum) == 0 || bytes.Equal(a.Checksum, b.Checksum)))
}
