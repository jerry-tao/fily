package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
)

type MusicStore struct{ db sqlxDB }

func (s *sqliteDB) Music() *MusicStore { return &MusicStore{s.db} }

type MusicSource struct {
	BucketID int    `db:"bucket_id" json:"bucketId"`
	Path     string `json:"path"`
}

func (s *MusicStore) Sources() ([]MusicSource, error) {
	rows := []MusicSource{}
	err := s.db.Select(&rows, "SELECT bucket_id,path FROM music_sources ORDER BY bucket_id,path")
	return rows, err
}
func (s *MusicStore) Source(src MusicSource, enabled bool) error {
	query := "DELETE FROM music_sources WHERE bucket_id=? AND path=?"
	if enabled {
		query = "INSERT OR IGNORE INTO music_sources(bucket_id,path) VALUES(?,?)"
	}
	_, err := s.db.Exec(query, src.BucketID, src.Path)
	return err
}

// SetBucketSource keeps an existing directory selection intact on repeated PUTs.
func (s *MusicStore) SetBucketSource(id int, enabled bool) error {
	if !enabled {
		_, err := s.db.Exec("DELETE FROM music_sources WHERE bucket_id=?", id)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO music_sources(bucket_id,path)
 SELECT ?, '/' WHERE NOT EXISTS(SELECT 1 FROM music_sources WHERE bucket_id=?)`, id, id)
	return err
}

const inMusicSource = `EXISTS(SELECT 1 FROM music_sources src WHERE src.bucket_id=f.bucket_id AND
 (src.path='/' OR instr(f.path,src.path||'/')=1))`

type IndexedMusic struct {
	BucketID int `db:"bucket_id"`
	Bucket   string
	Tracks   []byte
}

// Only publish scanned records. File-browser probes have version == SourceVersion
// and may still be missing the CUE sheet. Skip stale paths after a rename.
func (s *MusicStore) Indexed(ctx context.Context) ([]IndexedMusic, error) {
	var rows []IndexedMusic
	err := s.db.SelectContext(ctx, &rows, `SELECT f.bucket_id,b.name AS bucket,
 json_extract(CAST(m.metadata AS TEXT),'$.Tracks') AS tracks
 FROM music_index m JOIN files f ON f.id=m.file_id JOIN buckets b ON b.id=f.bucket_id
 WHERE `+inMusicSource+`
 AND m.version <> json_extract(CAST(m.metadata AS TEXT),'$.SourceVersion')
 AND f.path = json_extract(CAST(m.metadata AS TEXT),'$.Tracks[0].path')`)
	return rows, err
}

// Load stamps and companions in bulk. Only changed files need full metadata.
type MusicFile struct {
	File
	Version    string
	Generation string
}

func (s *MusicStore) File(id int) (*MusicFile, error) {
	var row MusicFile
	err := s.db.Get(&row, `SELECT f.*,coalesce(m.generation,'') AS generation FROM files f LEFT JOIN music_index m ON m.file_id=f.id WHERE f.id=?`, id)
	return &row, err
}

func (s *MusicStore) Files(ctx context.Context, bucket int, extensions, dirs []string) ([]MusicFile, error) {
	query := `SELECT f.id,f.bucket_id,f.name,f.path,f.ext, f.size,f.mod_time,
 COALESCE(m.version,'') AS version, COALESCE(m.generation,'') AS generation
 FROM files f LEFT JOIN music_index m ON m.file_id=f.id
 WHERE f.is_dir=0 AND f.bucket_id=? AND (lower(f.ext) IN (?) OR lower(f.name) IN ('cover.jpg','cover.png','folder.jpg','folder.png'))
 AND ` + inMusicSource
	args := []any{bucket, extensions}
	if len(dirs) > 0 {
		query += " AND f.directory IN (?)"
		args = append(args, dirs)
	}
	query, args, err := sqlx.In(query+" ORDER BY f.path", args...)
	if err != nil {
		return nil, err
	}
	var files []MusicFile
	err = s.db.SelectContext(ctx, &files, query, args...)
	return files, err
}

type MusicRecord struct {
	Generation string
	Version    string
	Metadata   []byte
}

type MusicCoverCache struct {
	CacheKey      string `db:"cache_key"`
	SourceVersion string `db:"source_version"`
	MIME          string `db:"mime"`
}

func (s *MusicStore) CoverCache(fileID int) (MusicCoverCache, error) {
	var row MusicCoverCache
	err := s.db.Get(&row, "SELECT cache_key,source_version,mime FROM music_cover_cache WHERE file_id=?", fileID)
	return row, err
}

func (s *MusicStore) SetCoverCache(fileID int, row MusicCoverCache) error {
	_, err := s.db.Exec(`INSERT INTO music_cover_cache(file_id,cache_key,source_version,mime)
 VALUES(?,?,?,?)
 ON CONFLICT(file_id) DO UPDATE SET cache_key=excluded.cache_key,
 source_version=excluded.source_version,mime=excluded.mime`,
		fileID, row.CacheKey, row.SourceVersion, row.MIME)
	return err
}

func (s *MusicStore) ClearCoverCache(fileID int) error {
	_, err := s.db.Exec("DELETE FROM music_cover_cache WHERE file_id=?", fileID)
	return err
}

func (s *MusicStore) Record(id int) (MusicRecord, error) {
	var rec MusicRecord
	err := s.db.QueryRow("SELECT version,metadata,generation FROM music_index WHERE file_id=?", id).Scan(&rec.Version, &rec.Metadata, &rec.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return rec, err
}
func (s *MusicStore) Index(f *File, version string, data []byte) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO music_index(file_id,version,metadata)
 SELECT id,?,? FROM files WHERE id=? AND bucket_id=? AND path=?
 ON CONFLICT(file_id) DO UPDATE SET version=excluded.version,metadata=excluded.metadata`, version, data, f.ID, f.BucketID, f.Path)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil {
		return e
	} else if n > 0 {
		if err := syncMusicTracksTx(tx, f, data); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type MusicCollection struct {
	Revision int             `json:"revision"`
	Contents json.RawMessage `json:"contents"`
	Missing  []int           `json:"missing,omitempty"`
}

func (s *MusicStore) Collection(account int) (MusicCollection, error) {
	var c MusicCollection
	var data []byte
	err := s.db.QueryRow("SELECT revision,contents FROM music_collections WHERE account_id=?", account).Scan(&c.Revision, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return MusicCollection{Contents: json.RawMessage("{}")}, nil
	}
	if err != nil {
		return c, err
	}
	c.Contents = data
	err = s.db.Select(&c.Missing, `SELECT DISTINCT json_extract(s.value,'$.fileId') FROM json_each(?, '$.snapshots') s
 LEFT JOIN files f ON f.id=json_extract(s.value,'$.fileId') WHERE f.id IS NULL`, string(data))
	return c, err
}
func (s *MusicStore) SaveCollection(account int, c MusicCollection) (bool, error) {
	var res sql.Result
	var err error
	if c.Revision == 0 {
		res, err = s.db.Exec("INSERT OR IGNORE INTO music_collections(account_id,revision,contents) VALUES(?,1,?)", account, []byte(c.Contents))
	} else {
		res, err = s.db.Exec("UPDATE music_collections SET revision=revision+1,contents=? WHERE account_id=? AND revision=?", []byte(c.Contents), account, c.Revision)
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// A file-list playback can race a library refresh. Keep the more detailed
// CUE index if the scanner already published this source version.
func (s *MusicStore) IndexProbe(f *File, version string, data []byte) error {
	_, err := s.db.Exec(`INSERT INTO music_index(file_id,version,metadata)
 SELECT id,?,? FROM files WHERE id=? AND path=? AND bucket_id=?
 ON CONFLICT(file_id) DO UPDATE SET version=excluded.version,metadata=excluded.metadata
 WHERE music_index.version<>'' AND json_extract(CAST(music_index.metadata AS TEXT),'$.SourceVersion') <> ?`, version, data, f.ID, f.Path, f.BucketID, version)
	return err
}

// Editable files must be published library tracks inside a currently selected source.
func (s *MusicStore) InLibrary(id int) (bool, error) {
	var ok bool
	err := s.db.Get(&ok, `SELECT EXISTS(SELECT 1 FROM files f JOIN music_index m ON f.id=m.file_id
 WHERE f.id=? AND `+inMusicSource+` AND f.path=json_extract(CAST(m.metadata AS TEXT),'$.Tracks[0].path')
 AND m.version<>json_extract(CAST(m.metadata AS TEXT),'$.SourceVersion'))`, id)
	return ok, err
}

// A real write event can arrive with the old length and timestamp. Keep tracks
// visible but bypass both layers of probe caching until the next successful scan.
func (s *MusicStore) Invalidate(bucket int, paths []string) error {
	if bucket == 0 {
		_, err := s.db.Exec(`UPDATE music_index SET version='',generation=hex(randomblob(16)) WHERE file_id IN (SELECT f.id FROM files f WHERE ` + inMusicSource + `)
 AND version<>json_extract(CAST(metadata AS TEXT),'$.SourceVersion')`)
		return err
	}
	for len(paths) > 0 {
		n := min(len(paths), 500)
		q, args, err := sqlx.In(`UPDATE music_index SET generation=hex(randomblob(16)),
 version=CASE WHEN version=json_extract(CAST(metadata AS TEXT),'$.SourceVersion') THEN version ELSE '' END
 WHERE file_id IN (SELECT id FROM files WHERE bucket_id=? AND path IN (?))`, bucket, paths[:n])
		if err != nil {
			return err
		}
		if _, err = s.db.Exec(q, args...); err != nil {
			return err
		}
		paths = paths[n:]
	}
	return nil
}

// Edited commits an optional NFO upsert, an optional source audio/CUE file update,
// and the updated music_index record in a single transaction.
func (s *MusicStore) Edited(nfoFile, sourceFile, audio *File, stamp string, data []byte) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if nfoFile != nil {
		query, args, err := sq.Insert("files").
			Columns(nfoFile.Columns()...).
			Values(nfoFile.Values()...).
			Suffix(`ON CONFLICT(bucket_id, path) DO UPDATE SET
				name = excluded.name, directory = excluded.directory, is_dir = excluded.is_dir,
				checksum = excluded.checksum, size = excluded.size, mod_time = excluded.mod_time,
				mod = excluded.mod, ext = excluded.ext`).ToSql()
		if err != nil {
			return err
		}
		var id int
		if err = tx.QueryRow(query+" RETURNING id", args...).Scan(&id); err != nil {
			return err
		}
		nfoFile.ID = id
	}
	if sourceFile != nil {
		res, err := tx.Exec(`UPDATE files SET size=?,mod_time=?,mod=?,checksum=?
 WHERE id=? AND bucket_id=? AND path=?`, sourceFile.Size, sourceFile.ModTime, sourceFile.Mod, sourceFile.Checksum, sourceFile.ID, sourceFile.BucketID, sourceFile.Path)
		if err != nil {
			return err
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return sql.ErrNoRows
		}
	}
	res, err := tx.Exec(`UPDATE music_index SET version=?,metadata=?
 WHERE file_id IN (SELECT f.id FROM files f WHERE f.id=? AND f.bucket_id=? AND f.path=? AND `+inMusicSource+`)`,
		stamp, data, audio.ID, audio.BucketID, audio.Path)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return sql.ErrNoRows
	}
	if err := syncMusicTracksTx(tx, audio, data); err != nil {
		return err
	}
	return tx.Commit()
}

// MusicScrapeState persists per-track incremental auto-scrape status and cached candidates.
type MusicScrapeState struct {
	TrackID     string `db:"track_id"`
	Status      string `db:"status"`
	Fingerprint string `db:"fingerprint"`
	Candidates  string `db:"candidates"`
	Error       string `db:"error"`
	Attempts    int    `db:"attempts"`
	RetryAfter  string `db:"retry_after"`
	UpdatedAt   string `db:"updated_at"`
}

func (s *MusicStore) LoadScrapeStates(ctx context.Context) (map[string]MusicScrapeState, error) {
	var rows []MusicScrapeState
	err := s.db.SelectContext(ctx, &rows, `SELECT track_id,status,fingerprint,candidates,error,attempts,retry_after,updated_at FROM music_scrape_state`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]MusicScrapeState, len(rows))
	for _, r := range rows {
		out[r.TrackID] = r
	}
	return out, nil
}

func (s *MusicStore) UpsertScrapeState(ctx context.Context, st MusicScrapeState) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO music_scrape_state(track_id,status,fingerprint,candidates,error,attempts,retry_after,updated_at)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(track_id) DO UPDATE SET status=excluded.status,fingerprint=excluded.fingerprint,
 candidates=excluded.candidates,error=excluded.error,attempts=excluded.attempts,retry_after=excluded.retry_after,updated_at=excluded.updated_at`,
		st.TrackID, st.Status, st.Fingerprint, st.Candidates, st.Error, st.Attempts, st.RetryAfter, st.UpdatedAt)
	return err
}

func (s *MusicStore) ClearRetryableScrapeStates(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM music_scrape_state WHERE status IN ('failed','unmatched','ambiguous')`)
	return err
}

func (s *MusicStore) ClearFailedScrapeStates(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM music_scrape_state WHERE status = 'failed'`)
	return err
}

func (s *MusicStore) NextFailedRetryAfter(ctx context.Context, maxAttempts int) (string, error) {
	var next sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT MIN(retry_after) FROM music_scrape_state WHERE status = 'failed' AND attempts < ? AND retry_after <> ''`, maxAttempts).Scan(&next)
	if err != nil {
		return "", err
	}
	return next.String, nil
}

func (s *MusicStore) ScrapeStateCounts(ctx context.Context) (map[string]int, error) {
	var rows []struct {
		Status string `db:"status"`
		Count  int    `db:"cnt"`
	}
	err := s.db.SelectContext(ctx, &rows, `SELECT status, COUNT(*) AS cnt FROM music_scrape_state GROUP BY status`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.Status] = r.Count
	}
	return out, nil
}

func (s *MusicStore) LoadScrapeStatesPage(ctx context.Context, statuses []string, query string, limit, offset int) ([]MusicScrapeState, int, error) {
	if len(statuses) == 0 {
		return nil, 0, nil
	}
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		countSQL, countArgs, err := sqlx.In(`SELECT COUNT(*) FROM music_scrape_state WHERE status IN (?)`, statuses)
		if err != nil {
			return nil, 0, err
		}
		var total int
		if err := s.db.GetContext(ctx, &total, countSQL, countArgs...); err != nil {
			return nil, 0, err
		}
		if total == 0 || limit <= 0 {
			return nil, total, nil
		}
		pageSQL, pageArgs, err := sqlx.In(`SELECT track_id,status,fingerprint,candidates,error,attempts,retry_after,updated_at
 FROM music_scrape_state
 WHERE status IN (?)
 ORDER BY updated_at DESC, track_id
 LIMIT ? OFFSET ?`, statuses, limit, offset)
		if err != nil {
			return nil, 0, err
		}
		var rows []MusicScrapeState
		if err := s.db.SelectContext(ctx, &rows, pageSQL, pageArgs...); err != nil {
			return nil, 0, err
		}
		return rows, total, nil
	}

	like := "%" + q + "%"
	countSQL, countArgs, err := sqlx.In(`SELECT COUNT(*)
 FROM music_scrape_state st
 JOIN files f ON f.id = CAST(st.track_id AS INTEGER)
 JOIN music_index m ON m.file_id = f.id
 WHERE st.status IN (?) AND (lower(f.path) LIKE ? OR lower(CAST(m.metadata AS TEXT)) LIKE ?)`, statuses, like, like)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if err := s.db.GetContext(ctx, &total, countSQL, countArgs...); err != nil {
		return nil, 0, err
	}
	if total == 0 || limit <= 0 {
		return nil, total, nil
	}
	pageSQL, pageArgs, err := sqlx.In(`SELECT st.track_id,st.status,st.fingerprint,st.candidates,st.error,st.attempts,st.retry_after,st.updated_at
 FROM music_scrape_state st
 JOIN files f ON f.id = CAST(st.track_id AS INTEGER)
 JOIN music_index m ON m.file_id = f.id
 WHERE st.status IN (?) AND (lower(f.path) LIKE ? OR lower(CAST(m.metadata AS TEXT)) LIKE ?)
 ORDER BY st.updated_at DESC, st.track_id
 LIMIT ? OFFSET ?`, statuses, like, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	var rows []MusicScrapeState
	if err := s.db.SelectContext(ctx, &rows, pageSQL, pageArgs...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (s *MusicStore) IndexedByFileIDs(ctx context.Context, fileIDs []int) ([]IndexedMusic, error) {
	if len(fileIDs) == 0 {
		return nil, nil
	}
	var out []IndexedMusic
	for len(fileIDs) > 0 {
		n := min(len(fileIDs), 500)
		q, args, err := sqlx.In(`SELECT f.bucket_id,b.name AS bucket,
 json_extract(CAST(m.metadata AS TEXT),'$.Tracks') AS tracks
 FROM music_index m JOIN files f ON f.id=m.file_id JOIN buckets b ON b.id=f.bucket_id
 WHERE f.id IN (?) AND `+inMusicSource+`
 AND m.version <> json_extract(CAST(m.metadata AS TEXT),'$.SourceVersion')
 AND f.path = json_extract(CAST(m.metadata AS TEXT),'$.Tracks[0].path')`, fileIDs[:n])
		if err != nil {
			return nil, err
		}
		var batch []IndexedMusic
		if err := s.db.SelectContext(ctx, &batch, q, args...); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		fileIDs = fileIDs[n:]
	}
	return out, nil
}

func (s *MusicStore) IndexedByDirPrefix(ctx context.Context, bucketID int, dirPrefix string) ([]IndexedMusic, error) {
	like := strings.TrimRight(dirPrefix, "/") + "/%"
	var rows []IndexedMusic
	err := s.db.SelectContext(ctx, &rows, `SELECT f.bucket_id,b.name AS bucket,
 json_extract(CAST(m.metadata AS TEXT),'$.Tracks') AS tracks
 FROM music_index m JOIN files f ON f.id=m.file_id JOIN buckets b ON b.id=f.bucket_id
 WHERE f.bucket_id=? AND f.path LIKE ? AND `+inMusicSource+`
 AND m.version <> json_extract(CAST(m.metadata AS TEXT),'$.SourceVersion')
 AND f.path = json_extract(CAST(m.metadata AS TEXT),'$.Tracks[0].path')`, bucketID, like)
	return rows, err
}

// MusicArtistAlias maps a normalized artist alias key to a canonical artist name.
type MusicArtistAlias struct {
	AliasKey      string `db:"alias_key" json:"aliasKey"`
	AliasName     string `db:"alias_name" json:"aliasName"`
	CanonicalName string `db:"canonical_name" json:"canonicalName"`
	MBID          string `db:"mbid" json:"mbid,omitempty"`
	Source        string `db:"source" json:"source,omitempty"`
	UpdatedAt     string `db:"updated_at" json:"updatedAt,omitempty"`
}

func (s *MusicStore) ListArtistAliases(ctx context.Context) ([]MusicArtistAlias, error) {
	rows := []MusicArtistAlias{}
	err := s.db.SelectContext(ctx, &rows, `SELECT alias_key,alias_name,canonical_name,mbid,source,updated_at
 FROM music_artist_aliases ORDER BY canonical_name, alias_name`)
	return rows, err
}

func (s *MusicStore) CanonicalByMBID(ctx context.Context, mbid string) (string, error) {
	var name string
	err := s.db.GetContext(ctx, &name, `SELECT canonical_name FROM music_artist_aliases WHERE mbid=? LIMIT 1`, mbid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func (s *MusicStore) UpsertArtistAliases(ctx context.Context, aliases []MusicArtistAlias) error {
	if len(aliases) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, a := range aliases {
		if a.AliasKey == "" || a.CanonicalName == "" {
			continue
		}
		// Never overwrite a manual rule with an automatic/musicbrainz rule.
		if a.Source != "manual" {
			_, err = tx.ExecContext(ctx, `INSERT INTO music_artist_aliases(alias_key,alias_name,canonical_name,mbid,source,updated_at)
 VALUES(?,?,?,?,?,?)
 ON CONFLICT(alias_key) DO UPDATE SET
  alias_name=CASE WHEN music_artist_aliases.source='manual' THEN music_artist_aliases.alias_name ELSE excluded.alias_name END,
  canonical_name=CASE WHEN music_artist_aliases.source='manual' THEN music_artist_aliases.canonical_name ELSE excluded.canonical_name END,
  mbid=CASE WHEN music_artist_aliases.mbid<>'' THEN music_artist_aliases.mbid ELSE excluded.mbid END,
  source=CASE WHEN music_artist_aliases.source='manual' THEN music_artist_aliases.source ELSE excluded.source END,
  updated_at=excluded.updated_at`,
				a.AliasKey, a.AliasName, a.CanonicalName, a.MBID, a.Source, a.UpdatedAt)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO music_artist_aliases(alias_key,alias_name,canonical_name,mbid,source,updated_at)
 VALUES(?,?,?,?,?,?)
 ON CONFLICT(alias_key) DO UPDATE SET
  alias_name=excluded.alias_name,
  canonical_name=excluded.canonical_name,
  mbid=CASE WHEN excluded.mbid<>'' THEN excluded.mbid ELSE music_artist_aliases.mbid END,
  source=excluded.source,
  updated_at=excluded.updated_at`,
				a.AliasKey, a.AliasName, a.CanonicalName, a.MBID, a.Source, a.UpdatedAt)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MusicStore) DeleteArtistAlias(ctx context.Context, aliasKey string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM music_artist_aliases WHERE alias_key=?`, aliasKey)
	return err
}

func (s *MusicStore) DeleteArtistCanonical(ctx context.Context, canonicalName string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM music_artist_aliases WHERE canonical_name=?`, canonicalName)
	return err
}

// GetScrapeCache returns a non-expired cached scraper payload by key.
func (s *MusicStore) GetScrapeCache(ctx context.Context, key string, now time.Time) ([]byte, bool, error) {
	var row struct {
		Payload   []byte `db:"payload"`
		ExpiresAt string `db:"expires_at"`
	}
	err := s.db.GetContext(ctx, &row, `SELECT payload, expires_at FROM music_scrape_cache WHERE cache_key=?`, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	exp, err := time.Parse(time.RFC3339, row.ExpiresAt)
	if err != nil || !exp.After(now.UTC()) {
		return nil, false, nil
	}
	return row.Payload, true, nil
}

// PutScrapeCache upserts a cached scraper payload with an expiration timestamp.
func (s *MusicStore) PutScrapeCache(ctx context.Context, key, kind string, payload []byte, expiresAt time.Time) error {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	expStr := expiresAt.UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `INSERT INTO music_scrape_cache(cache_key,kind,payload,expires_at,updated_at)
 VALUES(?,?,?,?,?)
 ON CONFLICT(cache_key) DO UPDATE SET kind=excluded.kind,payload=excluded.payload,expires_at=excluded.expires_at,updated_at=excluded.updated_at`,
		key, kind, payload, expStr, nowStr)
	return err
}

// PruneExpiredScrapeCache removes expired entries from music_scrape_cache.
func (s *MusicStore) PruneExpiredScrapeCache(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM music_scrape_cache WHERE expires_at <= ?`, now.UTC().Format(time.RFC3339))
	return err
}
