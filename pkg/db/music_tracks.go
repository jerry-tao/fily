package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
)

// MusicTrackRow represents a single denormalized track in the music_tracks table.
type MusicTrackRow struct {
	ID             string  `db:"id"`
	FileID         int     `db:"file_id"`
	BucketID       int     `db:"bucket_id"`
	Bucket         string  `db:"bucket"`
	Path           string  `db:"path"`
	Dir            string  `db:"dir"`
	Title          string  `db:"title"`
	GeneratedTitle bool    `db:"generated_title"`
	Artist         string  `db:"artist"`
	Album          string  `db:"album"`
	AlbumArtist    string  `db:"album_artist"`
	Year           string  `db:"year"`
	Genre          string  `db:"genre"`
	Group          string  `db:"album_group"`
	Disc           int     `db:"disc"`
	Number         int     `db:"track_number"`
	Start          float64 `db:"start_sec"`
	End            float64 `db:"end_sec"`
	Cover          bool    `db:"has_cover"`
}

type indexRecordTracks struct {
	Tracks []struct {
		ID             string  `json:"id"`
		Title          string  `json:"title"`
		GeneratedTitle bool    `json:"generatedTitle"`
		Artist         string  `json:"artist"`
		Album          string  `json:"album"`
		AlbumArtist    string  `json:"albumArtist"`
		Year           string  `json:"year"`
		Genre          string  `json:"genre"`
		Group          string  `json:"group"`
		Disc           int     `json:"disc"`
		Number         int     `json:"number"`
		Start          float64 `json:"start"`
		End            float64 `json:"end"`
		Cover          bool    `json:"cover"`
	} `json:"Tracks"`
}

func syncMusicTracksTx(tx *sql.Tx, f *File, data []byte) error {
	if _, err := tx.Exec(`DELETE FROM music_tracks WHERE file_id=?`, f.ID); err != nil {
		return err
	}
	var rec indexRecordTracks
	if err := json.Unmarshal(data, &rec); err != nil {
		return err
	}
	dir := f.Directory
	if dir == "" {
		dir = path.Dir(f.Path)
	}
	for i, t := range rec.Tracks {
		id := t.ID
		if id == "" {
			if len(rec.Tracks) == 1 {
				id = strconv.Itoa(f.ID)
			} else {
				id = fmt.Sprintf("%d.%d", f.ID, i+1)
			}
		}
		gen := 0
		if t.GeneratedTitle {
			gen = 1
		}
		cov := 0
		if t.Cover {
			cov = 1
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO music_tracks(
 id, file_id, bucket_id, path, dir, title, generated_title,
 artist, album, album_artist, year, genre, album_group,
 disc, track_number, start_sec, end_sec, has_cover
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, f.ID, f.BucketID, f.Path, dir, t.Title, gen,
			t.Artist, t.Album, t.AlbumArtist, t.Year, t.Genre, t.Group,
			t.Disc, t.Number, t.Start, t.End, cov,
		); err != nil {
			return err
		}
	}
	return nil
}

const publishedTrackJoin = ` FROM music_tracks t
 JOIN files f ON f.id = t.file_id AND f.path = t.path
 JOIN buckets b ON b.id = f.bucket_id`

const publishedTrackSelect = `SELECT t.id, t.file_id, t.bucket_id, b.name AS bucket, t.path, t.dir,
 t.title, t.generated_title, t.artist, t.album, t.album_artist,
 t.year, t.genre, t.album_group, t.disc, t.track_number,
 t.start_sec, t.end_sec, t.has_cover`

// PublishedTracks returns all published tracks from the indexed music_tracks table.
func (s *MusicStore) PublishedTracks(ctx context.Context) ([]MusicTrackRow, error) {
	var rows []MusicTrackRow
	err := s.db.SelectContext(ctx, &rows,
		publishedTrackSelect+publishedTrackJoin+
			` WHERE `+inMusicSource+
			` ORDER BY t.album_group, t.disc, t.track_number, t.path`)
	return rows, err
}

// MusicTrackFilter specifies SQL-level filters, sorting, and pagination for music tracks.
type MusicTrackFilter struct {
	Query           string
	ExtraArtistLike []string // resolved alias names matching Query
	Genre           string
	Year            string
	Bucket          string
	Cover           string // "has_cover" | "missing_cover"
	Group           string
	BucketName      string
	DirPrefix       string
	ArtistTerms     []string // match any of these artist/album_artist substrings (for artist detail)
	ReviewOnly      bool
	Sort            string
	Limit           int
	Offset          int
}

func buildTrackWhere(filter MusicTrackFilter) (string, []any) {
	conds := []string{inMusicSource}
	var args []any

	if g := strings.TrimSpace(filter.Genre); g != "" {
		conds = append(conds, `lower(trim(t.genre)) = lower(?)`)
		args = append(args, g)
	}
	if y := strings.TrimSpace(filter.Year); y != "" {
		if y == "unknown" {
			conds = append(conds, `trim(t.year) = ''`)
		} else {
			conds = append(conds, `trim(t.year) = ?`)
			args = append(args, y)
		}
	}
	if b := strings.TrimSpace(filter.Bucket); b != "" {
		conds = append(conds, `b.name = ?`)
		args = append(args, b)
	}
	if filter.Cover == "has_cover" {
		conds = append(conds, `t.has_cover = 1`)
	} else if filter.Cover == "missing_cover" {
		conds = append(conds, `t.has_cover = 0`)
	}
	if filter.Group != "" {
		conds = append(conds, `t.album_group = ?`)
		args = append(args, filter.Group)
	}
	if filter.BucketName != "" {
		conds = append(conds, `b.name = ?`)
		args = append(args, filter.BucketName)
		if filter.DirPrefix != "" && filter.DirPrefix != "/" {
			prefix := strings.TrimRight(filter.DirPrefix, "/")
			if !strings.HasPrefix(prefix, "/") {
				prefix = "/" + prefix
			}
			conds = append(conds, `instr(t.path, ?) = 1`)
			args = append(args, prefix+"/")
		}
	}
	if q := strings.TrimSpace(strings.ToLower(filter.Query)); q != "" {
		like := "%" + q + "%"
		sub := `(lower(t.title) LIKE ? OR lower(t.artist) LIKE ? OR lower(t.album) LIKE ? OR lower(t.album_artist) LIKE ?`
		args = append(args, like, like, like, like)
		for _, alias := range filter.ExtraArtistLike {
			a := strings.TrimSpace(strings.ToLower(alias))
			if a == "" {
				continue
			}
			al := "%" + a + "%"
			sub += ` OR lower(t.artist) LIKE ? OR lower(t.album_artist) LIKE ?`
			args = append(args, al, al)
		}
		sub += `)`
		conds = append(conds, sub)
	}
	if len(filter.ArtistTerms) > 0 {
		parts := make([]string, 0, len(filter.ArtistTerms))
		for _, term := range filter.ArtistTerms {
			t := strings.TrimSpace(strings.ToLower(term))
			if t == "" {
				continue
			}
			like := "%" + t + "%"
			parts = append(parts, `(lower(t.artist) LIKE ? OR lower(t.album_artist) LIKE ?)`)
			args = append(args, like, like)
		}
		if len(parts) > 0 {
			conds = append(conds, "("+strings.Join(parts, " OR ")+")")
		}
	}
	if filter.ReviewOnly {
		conds = append(conds, `t.album_group IN (
 SELECT DISTINCT r.album_group FROM music_tracks r
 WHERE r.album = '' OR (r.artist = '' AND r.album_artist = '')
)`)
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryMusicTracks returns a paginated page of tracks and the total matching count.
func (s *MusicStore) QueryMusicTracks(ctx context.Context, filter MusicTrackFilter) ([]MusicTrackRow, int, error) {
	where, args := buildTrackWhere(filter)

	var total int
	if err := s.db.GetContext(ctx, &total, `SELECT COUNT(*)`+publishedTrackJoin+where, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []MusicTrackRow{}, 0, nil
	}

	var orderBy string
	switch filter.Sort {
	case "title":
		orderBy = `ORDER BY lower(t.title), t.album_group, t.disc, t.track_number, t.path`
	case "artist":
		orderBy = `ORDER BY lower(CASE WHEN t.album_artist <> '' THEN t.album_artist ELSE t.artist END), lower(t.title), t.path`
	case "album":
		orderBy = `ORDER BY lower(t.album), t.disc, t.track_number, lower(t.title), t.path`
	case "year_desc":
		orderBy = `ORDER BY CASE WHEN trim(t.year) = '' THEN 1 ELSE 0 END, trim(t.year) DESC, lower(t.album), t.disc, t.track_number`
	case "duration_desc":
		orderBy = `ORDER BY (t.end_sec - t.start_sec) DESC, lower(t.title)`
	case "path":
		orderBy = `ORDER BY lower(t.path), t.disc, t.track_number`
	case "random":
		orderBy = `ORDER BY RANDOM()`
	default:
		orderBy = `ORDER BY t.album_group, t.disc, t.track_number, t.path`
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 60
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	var rows []MusicTrackRow
	err := s.db.SelectContext(ctx, &rows,
		publishedTrackSelect+publishedTrackJoin+where+" "+orderBy+` LIMIT ? OFFSET ?`,
		queryArgs...)
	if rows == nil {
		rows = []MusicTrackRow{}
	}
	return rows, total, err
}

// MusicTracksByIDs returns published tracks matching the given IDs.
func (s *MusicStore) MusicTracksByIDs(ctx context.Context, ids []string) ([]MusicTrackRow, error) {
	if len(ids) == 0 {
		return []MusicTrackRow{}, nil
	}
	out := make([]MusicTrackRow, 0, len(ids))
	for len(ids) > 0 {
		n := min(len(ids), 500)
		q, args, err := sqlx.In(
			publishedTrackSelect+publishedTrackJoin+
				` WHERE t.id IN (?) AND `+inMusicSource,
			ids[:n],
		)
		if err != nil {
			return nil, err
		}
		var batch []MusicTrackRow
		if err := s.db.SelectContext(ctx, &batch, q, args...); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		ids = ids[n:]
	}
	return out, nil
}

// MusicAlbumRow represents a single album group aggregated directly in SQLite.
type MusicAlbumRow struct {
	Group            string `db:"album_group"`
	Album            string `db:"album"`
	AlbumArtists     string `db:"album_artists"`
	Artist           string `db:"artist"`
	Year             string `db:"year"`
	BucketID         int    `db:"bucket_id"`
	Bucket           string `db:"bucket"`
	SamplePath       string `db:"sample_path"`
	TrackCount       int    `db:"track_count"`
	CoverFileID      int    `db:"cover_file_id"`
	FirstFileID      int    `db:"first_file_id"`
	HasMissingAlbum  bool   `db:"has_missing_album"`
	HasMissingArtist bool   `db:"has_missing_artist"`
}

// QueryMusicAlbums returns a paginated list of albums and total matching album count.
func (s *MusicStore) QueryMusicAlbums(ctx context.Context, filter MusicTrackFilter) ([]MusicAlbumRow, int, error) {
	where, args := buildTrackWhere(filter)

	var total int
	if err := s.db.GetContext(ctx, &total,
		`SELECT COUNT(DISTINCT t.album_group)`+publishedTrackJoin+where,
		args...,
	); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []MusicAlbumRow{}, 0, nil
	}

	var orderBy string
	switch filter.Sort {
	case "title_desc":
		orderBy = `ORDER BY lower(album) DESC, album_group DESC`
	case "artist":
		orderBy = `ORDER BY lower(CASE WHEN album_artists <> '' THEN album_artists ELSE artist END), lower(album), album_group`
	case "year_desc":
		orderBy = `ORDER BY CASE WHEN trim(year) = '' THEN 1 ELSE 0 END, trim(year) DESC, lower(album), album_group`
	case "year_asc":
		orderBy = `ORDER BY CASE WHEN trim(year) = '' THEN 1 ELSE 0 END, trim(year) ASC, lower(album), album_group`
	case "tracks_desc":
		orderBy = `ORDER BY track_count DESC, lower(album), album_group`
	case "path":
		orderBy = `ORDER BY album_group ASC`
	default:
		orderBy = `ORDER BY lower(album) ASC, album_group ASC`
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 60
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	querySQL := `SELECT
 t.album_group,
 COALESCE(MAX(CASE WHEN t.album <> '' THEN t.album END), '') AS album,
 COALESCE(GROUP_CONCAT(DISTINCT CASE WHEN t.album_artist <> '' THEN t.album_artist END), '') AS album_artists,
 COALESCE(MAX(CASE WHEN t.artist <> '' THEN t.artist END), '') AS artist,
 COALESCE(MAX(CASE WHEN trim(t.year) <> '' THEN trim(t.year) END), '') AS year,
 MIN(t.bucket_id) AS bucket_id,
 MIN(b.name) AS bucket,
 MIN(t.path) AS sample_path,
 COUNT(*) AS track_count,
 COALESCE(MIN(CASE WHEN t.has_cover = 1 THEN t.file_id END), 0) AS cover_file_id,
 MIN(t.file_id) AS first_file_id,
 MAX(CASE WHEN t.album = '' THEN 1 ELSE 0 END) AS has_missing_album,
 MAX(CASE WHEN t.artist = '' AND t.album_artist = '' THEN 1 ELSE 0 END) AS has_missing_artist` +
		publishedTrackJoin + where +
		` GROUP BY t.album_group ` + orderBy + ` LIMIT ? OFFSET ?`

	queryArgs := append(append([]any{}, args...), limit, offset)
	var rows []MusicAlbumRow
	err := s.db.SelectContext(ctx, &rows, querySQL, queryArgs...)
	if rows == nil {
		rows = []MusicAlbumRow{}
	}
	return rows, total, err
}

// MusicArtistAggRow is a compact pre-aggregated row for resolving artists with aliases in Go.
type MusicArtistAggRow struct {
	Group       string `db:"album_group"`
	AlbumArtist string `db:"album_artist"`
	Artist      string `db:"artist"`
	BucketID    int    `db:"bucket_id"`
	TrackCount  int    `db:"track_count"`
	CoverFileID int    `db:"cover_file_id"`
	FirstFileID int    `db:"first_file_id"`
}

// QueryMusicArtistAggs returns compact (album_group, album_artist, artist) aggregates.
func (s *MusicStore) QueryMusicArtistAggs(ctx context.Context, filter MusicTrackFilter) ([]MusicArtistAggRow, error) {
	where, args := buildTrackWhere(filter)
	var rows []MusicArtistAggRow
	err := s.db.SelectContext(ctx, &rows, `SELECT
 t.album_group,
 t.album_artist,
 t.artist,
 MIN(t.bucket_id) AS bucket_id,
 COUNT(*) AS track_count,
 COALESCE(MIN(CASE WHEN t.has_cover = 1 THEN t.file_id END), 0) AS cover_file_id,
 MIN(t.file_id) AS first_file_id`+
		publishedTrackJoin+where+
		` GROUP BY t.album_group, t.album_artist, t.artist`, args...)
	if rows == nil {
		rows = []MusicArtistAggRow{}
	}
	return rows, err
}

// MusicFolderRow represents a single directory containing published music tracks.
type MusicFolderRow struct {
	BucketID    int    `db:"bucket_id"`
	Bucket      string `db:"bucket"`
	Dir         string `db:"dir"`
	TrackCount  int    `db:"track_count"`
	CoverFileID int    `db:"cover_file_id"`
	FirstFileID int    `db:"first_file_id"`
}

// QueryMusicFolders returns all directories containing published music tracks.
func (s *MusicStore) QueryMusicFolders(ctx context.Context) ([]MusicFolderRow, error) {
	var rows []MusicFolderRow
	err := s.db.SelectContext(ctx, &rows, `SELECT
 t.bucket_id,
 b.name AS bucket,
 t.dir,
 COUNT(*) AS track_count,
 COALESCE(MIN(CASE WHEN t.has_cover = 1 THEN t.file_id END), 0) AS cover_file_id,
 MIN(t.file_id) AS first_file_id`+
		publishedTrackJoin+
		` WHERE `+inMusicSource+
		` GROUP BY t.bucket_id, b.name, t.dir
 ORDER BY lower(b.name), lower(t.dir)`)
	if rows == nil {
		rows = []MusicFolderRow{}
	}
	return rows, err
}

// MusicFacets holds library totals and distinct filter values.
type MusicFacets struct {
	TotalTracks int
	TotalAlbums int
	Genres      []string
	Years       []string
	Buckets     []string
}

// QueryMusicFacets computes library counts and filter facet options directly in SQLite.
func (s *MusicStore) QueryMusicFacets(ctx context.Context) (MusicFacets, error) {
	out := MusicFacets{
		Genres:  []string{},
		Years:   []string{},
		Buckets: []string{},
	}
	var counts struct {
		TotalTracks int `db:"total_tracks"`
		TotalAlbums int `db:"total_albums"`
	}
	if err := s.db.GetContext(ctx, &counts, `SELECT COUNT(*) AS total_tracks, COUNT(DISTINCT t.album_group) AS total_albums`+
		publishedTrackJoin+` WHERE `+inMusicSource); err != nil {
		return out, err
	}
	out.TotalTracks = counts.TotalTracks
	out.TotalAlbums = counts.TotalAlbums

	if err := s.db.SelectContext(ctx, &out.Genres, `SELECT DISTINCT trim(t.genre) AS v`+
		publishedTrackJoin+` WHERE `+inMusicSource+` AND trim(t.genre) <> '' ORDER BY lower(v)`); err != nil {
		return out, err
	}
	if err := s.db.SelectContext(ctx, &out.Years, `SELECT DISTINCT trim(t.year) AS v`+
		publishedTrackJoin+` WHERE `+inMusicSource+` AND trim(t.year) <> '' ORDER BY v DESC`); err != nil {
		return out, err
	}
	if err := s.db.SelectContext(ctx, &out.Buckets, `SELECT DISTINCT b.name AS v`+
		publishedTrackJoin+` WHERE `+inMusicSource+` ORDER BY lower(v)`); err != nil {
		return out, err
	}
	return out, nil
}
