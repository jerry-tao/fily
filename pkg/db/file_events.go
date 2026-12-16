package db

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jerry-tao/fily/pkg/log"
)

const (
	FileEventCreated  = "created"
	FileEventModified = "modified"
	FileEventDeleted  = "deleted"
	FileEventMoved    = "moved"
)

const (
	FileEventSourceWeb        = "web"
	FileEventSourceAPI        = "api"
	FileEventSourceWebDAV     = "webdav"
	FileEventSourceWatch      = "watch"
	FileEventSourceScan       = "scan"
	FileEventSourceMusic      = "music"
	FileEventSourceDuplicates = "duplicates"
	FileEventSourceSystem     = "system"
)

const (
	DefaultFileEventLimit     = 100
	MaxFileEventLimit         = 500
	DefaultFileEventMaxRows   = 100_000
	DefaultFileEventRetention = 30 * 24 * time.Hour
	fileEventPruneEvery       = 500
)

var validFileEventTypes = []string{
	FileEventCreated,
	FileEventModified,
	FileEventDeleted,
	FileEventMoved,
}

var validFileEventSources = []string{
	FileEventSourceWeb,
	FileEventSourceAPI,
	FileEventSourceWebDAV,
	FileEventSourceWatch,
	FileEventSourceScan,
	FileEventSourceMusic,
	FileEventSourceDuplicates,
	FileEventSourceSystem,
}

func ValidFileEventTypes() []string   { return slices.Clone(validFileEventTypes) }
func ValidFileEventSources() []string { return slices.Clone(validFileEventSources) }

type FileEvent struct {
	ID           int64      `json:"id"`
	Time         time.Time  `json:"time"`
	Type         string     `json:"type"`
	Source       string     `json:"source"`
	BucketID     int        `json:"bucketId"`
	Bucket       string     `json:"bucket"`
	Path         string     `json:"path"`
	FromBucketID int        `json:"fromBucketId,omitempty"`
	FromBucket   string     `json:"fromBucket,omitempty"`
	FromPath     string     `json:"fromPath,omitempty"`
	IsDir        bool       `json:"isDir"`
	Size         int64      `json:"size"`
	ModTime      *time.Time `json:"modTime,omitempty"`
	Checksum     string     `json:"checksum,omitempty"`
}

type FileEventQuery struct {
	After     int64
	Latest    bool
	BucketID  int
	Directory string
	Types     []string
	Sources   []string
	Limit     int
}

type FileEventPage struct {
	Events       []FileEvent `json:"events"`
	NextCursor   int64       `json:"nextCursor"`
	LatestCursor int64       `json:"latestCursor"`
	HasMore      bool        `json:"hasMore"`
	Truncated    bool        `json:"truncated"`
}

type fileEventRow struct {
	ID           int64         `db:"id"`
	OccurredAt   int64         `db:"occurred_at"`
	Type         string        `db:"type"`
	Source       string        `db:"source"`
	BucketID     int           `db:"bucket_id"`
	Bucket       string        `db:"bucket"`
	Path         string        `db:"path"`
	FromBucketID int           `db:"from_bucket_id"`
	FromBucket   string        `db:"from_bucket"`
	FromPath     string        `db:"from_path"`
	IsDir        bool          `db:"is_dir"`
	Size         int64         `db:"size"`
	ModTime      sql.NullInt64 `db:"mod_time"`
	Checksum     string        `db:"checksum"`
}

func (r fileEventRow) toEvent() FileEvent {
	ev := FileEvent{
		ID:           r.ID,
		Time:         time.UnixMilli(r.OccurredAt).UTC(),
		Type:         r.Type,
		Source:       r.Source,
		BucketID:     r.BucketID,
		Bucket:       r.Bucket,
		Path:         r.Path,
		FromBucketID: r.FromBucketID,
		FromBucket:   r.FromBucket,
		FromPath:     r.FromPath,
		IsDir:        r.IsDir,
		Size:         r.Size,
		Checksum:     r.Checksum,
	}
	if r.ModTime.Valid {
		t := time.UnixMilli(r.ModTime.Int64).UTC()
		ev.ModTime = &t
	}
	return ev
}

var fileEventWrites atomic.Int64

func (s *sqliteDB) RecordFileEvents(events ...FileEvent) error {
	if len(events) == 0 {
		return nil
	}
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO file_events (
		occurred_at, type, source, bucket_id, bucket, path,
		from_bucket_id, from_bucket, from_path, is_dir, size, mod_time, checksum
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		if !slices.Contains(validFileEventTypes, ev.Type) || ev.Path == "" {
			return ErrInvalidValue
		}
		source := ev.Source
		if source == "" {
			source = FileEventSourceSystem
		}
		occurred := ev.Time
		if occurred.IsZero() {
			occurred = now
		}
		var modTime any
		if ev.ModTime != nil && !ev.ModTime.IsZero() {
			modTime = ev.ModTime.UTC().UnixMilli()
		}
		isDir := 0
		if ev.IsDir {
			isDir = 1
		}
		if _, err := stmt.Exec(
			occurred.UTC().UnixMilli(),
			ev.Type,
			source,
			ev.BucketID,
			ev.Bucket,
			ev.Path,
			ev.FromBucketID,
			ev.FromBucket,
			ev.FromPath,
			isDir,
			ev.Size,
			modTime,
			ev.Checksum,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	prev := fileEventWrites.Add(int64(len(events))) - int64(len(events))
	if prev/fileEventPruneEvery < (prev+int64(len(events)))/fileEventPruneEvery {
		if _, err := s.PruneFileEvents(DefaultFileEventMaxRows, DefaultFileEventRetention); err != nil {
			log.Error("prune file events: ", err)
		}
	}
	return nil
}

func (s *sqliteDB) PruneFileEvents(maxRows int, maxAge time.Duration) (int64, error) {
	if maxRows < 0 || maxAge < 0 {
		return 0, ErrInvalidValue
	}
	if maxRows == 0 && maxAge == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var cutoff int64
	if maxRows > 0 {
		var countCutoff int64
		err := tx.QueryRow(`SELECT id FROM file_events ORDER BY id DESC LIMIT 1 OFFSET ?`, maxRows).Scan(&countCutoff)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		if countCutoff > cutoff {
			cutoff = countCutoff
		}
	}
	if maxAge > 0 {
		var ageCutoff int64
		threshold := time.Now().UTC().Add(-maxAge).UnixMilli()
		if err := tx.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM file_events WHERE occurred_at < ?`, threshold).Scan(&ageCutoff); err != nil {
			return 0, err
		}
		if ageCutoff > cutoff {
			cutoff = ageCutoff
		}
	}
	if cutoff == 0 {
		return 0, nil
	}
	res, err := tx.Exec(`DELETE FROM file_events WHERE id <= ?`, cutoff)
	if err != nil {
		return 0, err
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE file_event_meta SET pruned_through = MAX(pruned_through, ?) WHERE id = 1`, cutoff); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *sqliteDB) ListFileEvents(ctx context.Context, query FileEventQuery) (FileEventPage, error) {
	page := FileEventPage{Events: []FileEvent{}}
	if query.After < 0 || query.BucketID < 0 {
		return page, ErrInvalidValue
	}
	limit := query.Limit
	if limit == 0 {
		limit = DefaultFileEventLimit
	}
	if limit < 1 || limit > MaxFileEventLimit {
		return page, ErrInvalidValue
	}
	for _, t := range query.Types {
		if !slices.Contains(validFileEventTypes, t) {
			return page, ErrInvalidValue
		}
	}
	for _, src := range query.Sources {
		if !slices.Contains(validFileEventSources, src) {
			return page, ErrInvalidValue
		}
	}
	dir := query.Directory
	if dir != "" && dir != "/" {
		if query.BucketID == 0 || !path.IsAbs(dir) || strings.ContainsRune(dir, 0) {
			return page, ErrInvalidValue
		}
		dir = strings.TrimSuffix(dir, "/")
		if dir == "" || path.Clean(dir) != dir {
			return page, ErrInvalidValue
		}
	}

	// Snapshot the upper bound before reading rows so concurrent inserts get
	// id > latestCursor and are never skipped when nextCursor advances.
	var latestCursor int64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(
		COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'file_events'), 0),
		COALESCE((SELECT pruned_through FROM file_event_meta WHERE id = 1), 0)
	)`).Scan(&latestCursor); err != nil {
		return page, err
	}
	page.LatestCursor = latestCursor

	if query.Latest {
		page.NextCursor = latestCursor
		return page, nil
	}

	if query.After >= latestCursor {
		page.NextCursor = query.After
		return page, nil
	}

	builder := sq.Select(
		"id", "occurred_at", "type", "source",
		"bucket_id", "bucket", "path",
		"from_bucket_id", "from_bucket", "from_path",
		"is_dir", "size", "mod_time", "checksum",
	).From("file_events").
		Where("id > ? AND id <= ?", query.After, latestCursor)

	if query.BucketID != 0 {
		if dir != "" && dir != "/" {
			prefixStart := dir + "/"
			prefixEnd := dir + "0"
			builder = builder.Where(
				`((bucket_id = ? AND (path = ? OR (path >= ? AND path < ?))) OR (from_bucket_id = ? AND (from_path = ? OR (from_path >= ? AND from_path < ?))))`,
				query.BucketID, dir, prefixStart, prefixEnd,
				query.BucketID, dir, prefixStart, prefixEnd,
			)
		} else {
			builder = builder.Where("(bucket_id = ? OR from_bucket_id = ?)", query.BucketID, query.BucketID)
		}
	}
	if len(query.Types) > 0 {
		builder = builder.Where(sq.Eq{"type": query.Types})
	}
	if len(query.Sources) > 0 {
		builder = builder.Where(sq.Eq{"source": query.Sources})
	}
	builder = builder.OrderBy("id ASC").Limit(uint64(limit + 1))

	statement, args, err := builder.ToSql()
	if err != nil {
		return page, err
	}
	var rows []fileEventRow
	if err := s.db.SelectContext(ctx, &rows, statement, args...); err != nil {
		return page, err
	}

	// Read pruned_through after fetching rows so a concurrent prune cannot go unnoticed.
	var prunedThrough int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT pruned_through FROM file_event_meta WHERE id = 1), 0)`).Scan(&prunedThrough); err != nil {
		return page, err
	}
	if query.After < prunedThrough {
		page.Truncated = true
	}

	if len(rows) > limit {
		page.HasMore = true
		rows = rows[:limit]
	}
	page.Events = make([]FileEvent, len(rows))
	for i, row := range rows {
		page.Events[i] = row.toEvent()
	}
	if page.HasMore {
		page.NextCursor = page.Events[len(page.Events)-1].ID
	} else {
		page.NextCursor = latestCursor
	}
	return page, nil
}
